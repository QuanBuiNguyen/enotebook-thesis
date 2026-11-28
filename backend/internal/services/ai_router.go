package services

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"cohere-stt-backend/internal/models"
)

// W07 — định tuyến gọi AI theo policy dữ liệu, có fallback và circuit breaker.
//
// Vấn đề (AI-03): mỗi lời gọi AI chỉ đi tới đúng provider mặc định; provider đó
// timeout/lỗi 503/429 là hỏng luôn tác vụ, không có đường dự phòng, không có
// ngân sách thời gian, và không phân biệt lỗi tạm thời với lỗi cấu hình (401,
// sai model) — nên hệ thống hoặc chết lặng hoặc thử lại vô ích.
//
// Ở đây:
//   - Policy dữ liệu: `local_only` chỉ dùng endpoint nội bộ (máy chủ/LLM local),
//     `hybrid` ưu tiên nội bộ rồi mới tới cloud. Đếm request ở mock cloud phải
//     bằng 0 cho mọi ca local-only.
//   - Fallback sang endpoint kế tiếp CHỈ với lỗi có thể phục hồi (timeout,
//     connection error, 408/425/429/5xx). Lỗi cấu hình (400/401/403/404/422)
//     được trả về nguyên trạng để nơi gọi chẩn đoán, KHÔNG xoay key để lách.
//   - Circuit breaker theo endpoint: mở sau N lần lỗi liên tiếp, nửa-mở sau
//     cooldown để thử lại một lần, thành công thì đóng lại.
//   - Ngân sách: số lần thử tối đa và deadline tổng cho cả chuỗi fallback.
//   - `Retry-After` của 429 được tôn trọng nhưng luôn bị chặn bởi deadline.
//   - Hủy theo context: dừng ngay, không thử thêm endpoint.
//   - Việc trùng: cùng một job đang chạy thì lần gọi thứ hai nhận
//     `ErrAIJobInFlight` thay vì gọi thêm lần nữa.
//   - Endpoint thực sự phục vụ được ghi vào header `X-Enote-AI-Provider`.

// RoutePolicy — policy dữ liệu cho việc gọi AI.
type RoutePolicy string

const (
	// PolicyLocalOnly — chỉ dùng endpoint nội bộ; cloud không bao giờ được gọi.
	PolicyLocalOnly RoutePolicy = "local_only"
	// PolicyHybrid — ưu tiên nội bộ, cho phép chuyển sang cloud khi nội bộ lỗi.
	PolicyHybrid RoutePolicy = "hybrid"
)

// HeaderAIServedBy — header gắn vào response để biết endpoint nào đã phục vụ.
const HeaderAIServedBy = "X-Enote-AI-Provider"

// ErrAIJobInFlight — đã có lời gọi cùng job đang chạy.
var ErrAIJobInFlight = errors.New("job AI này đang chạy, không gọi trùng")

// ErrAllAIEndpointsFailed — mọi endpoint đều thất bại trong ngân sách cho phép.
var ErrAllAIEndpointsFailed = errors.New("tất cả endpoint AI đều thất bại")

// ParseRoutePolicy đọc policy từ cấu hình; giá trị lạ rơi về hybrid.
func ParseRoutePolicy(value string) RoutePolicy {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case string(PolicyLocalOnly), "local", "offline", "air-gapped":
		return PolicyLocalOnly
	default:
		return PolicyHybrid
	}
}

// AIRouterConfig — các tham số của đường định tuyến.
type AIRouterConfig struct {
	Policy           RoutePolicy
	MaxAttempts      int
	AttemptTimeout   time.Duration
	TotalDeadline    time.Duration
	BreakerThreshold int
	BreakerCooldown  time.Duration
	MaxRetryAfter    time.Duration
}

// DefaultAIRouterConfig — mặc định an toàn cho một máy có một GPU local.
func DefaultAIRouterConfig() AIRouterConfig {
	return AIRouterConfig{
		Policy:           PolicyHybrid,
		MaxAttempts:      3,
		AttemptTimeout:   120 * time.Second,
		TotalDeadline:    220 * time.Second,
		BreakerThreshold: 3,
		BreakerCooldown:  30 * time.Second,
		MaxRetryAfter:    10 * time.Second,
	}
}

// AIRouterConfigFromEnv đọc cấu hình từ biến môi trường; giá trị sai bị bỏ qua
// và giữ mặc định (cấu hình hỏng không được làm chết khởi động).
func AIRouterConfigFromEnv(get func(string) string) AIRouterConfig {
	cfg := DefaultAIRouterConfig()
	if get == nil {
		return cfg
	}
	if v := strings.TrimSpace(get("AI_DATA_POLICY")); v != "" {
		cfg.Policy = ParseRoutePolicy(v)
	}
	cfg.MaxAttempts = envIntInRange(get, "AI_MAX_ATTEMPTS", cfg.MaxAttempts, 1, 10)
	cfg.BreakerThreshold = envIntInRange(get, "AI_BREAKER_THRESHOLD", cfg.BreakerThreshold, 1, 100)
	if v := envIntInRange(get, "AI_ATTEMPT_TIMEOUT_SECONDS", int(cfg.AttemptTimeout/time.Second), 1, 3600); v > 0 {
		cfg.AttemptTimeout = time.Duration(v) * time.Second
	}
	if v := envIntInRange(get, "AI_CALL_DEADLINE_SECONDS", int(cfg.TotalDeadline/time.Second), 1, 7200); v > 0 {
		cfg.TotalDeadline = time.Duration(v) * time.Second
	}
	if v := envIntInRange(get, "AI_BREAKER_COOLDOWN_SECONDS", int(cfg.BreakerCooldown/time.Second), 1, 3600); v > 0 {
		cfg.BreakerCooldown = time.Duration(v) * time.Second
	}
	if v := envIntInRange(get, "AI_MAX_RETRY_AFTER_SECONDS", int(cfg.MaxRetryAfter/time.Second), 0, 600); v >= 0 {
		cfg.MaxRetryAfter = time.Duration(v) * time.Second
	}
	return cfg
}

func envIntInRange(get func(string) string, key string, fallback, min, max int) int {
	raw := strings.TrimSpace(get(key))
	if raw == "" {
		return fallback
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < min || value > max {
		return fallback
	}
	return value
}

// IsLocalAIEndpoint — endpoint nội bộ (không ra Internet): localhost, dải IP
// riêng, hoặc tên máy nội bộ. Đây là cơ sở để policy local_only chặn cloud.
func IsLocalAIEndpoint(baseURL string) bool {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || parsed.Host == "" {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	switch host {
	case "localhost", "127.0.0.1", "::1", "host.docker.internal", "cohere-asr", "enotebook-backend":
		return true
	}
	if strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
	}
	return false
}

type endpointState struct {
	failures int
	openTill time.Time
	probing  bool
}

type inflightJob struct{}

// AICallRouter — bộ định tuyến gọi AI.
type AICallRouter struct {
	providers *AIProviderService
	client    *http.Client
	cfg       AIRouterConfig

	// LocalCheck — hàm nhận diện endpoint nội bộ (thay được trong test).
	LocalCheck func(string) bool
	// now/sleep — đồng hồ, thay được trong test.
	now   func() time.Time
	sleep func(context.Context, time.Duration) error

	mu       sync.Mutex
	states   map[uint]*endpointState
	inflight map[string]inflightJob
}

// NewAICallRouter tạo router; client nil thì dùng client mặc định.
func NewAICallRouter(providers *AIProviderService, client *http.Client, cfg AIRouterConfig) *AICallRouter {
	if client == nil {
		// Hạn của client PHẢI lớn hơn hạn mỗi lần thử. Nếu nhỏ hơn, lỗi "context canceled" của client
		// cắt lời gọi TRƯỚC hạn thử và bị đọc nhầm thành "nơi gọi huỷ" (đo 05/10/2026: client 60s cắt
		// trước provider chậm ⇒ app báo ai_canceled "không thử lại, không nối model khác" ⇒ mất bản
		// tóm tắt và mất luôn fallback).
		timeout := cfg.AttemptTimeout + 15*time.Second
		if cfg.AttemptTimeout <= 0 {
			timeout = 120 * time.Second
			if cfg.TotalDeadline > 0 {
				timeout = cfg.TotalDeadline + 15*time.Second
			}
		}
		client = &http.Client{Timeout: timeout}
	}
	if cfg.MaxAttempts <= 0 {
		cfg.MaxAttempts = DefaultAIRouterConfig().MaxAttempts
	}
	return &AICallRouter{
		providers:  providers,
		client:     client,
		cfg:        cfg,
		LocalCheck: IsLocalAIEndpoint,
		now:        time.Now,
		sleep:      sleepCtx,
		states:     map[uint]*endpointState{},
		inflight:   map[string]inflightJob{},
	}
}

// Config trả về cấu hình đang dùng (chỉ đọc).
func (r *AICallRouter) Config() AIRouterConfig { return r.cfg }

// Policy trả về policy dữ liệu đang áp dụng.
func (r *AICallRouter) Policy() RoutePolicy { return r.cfg.Policy }

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (r *AICallRouter) isLocal(baseURL string) bool {
	if r.LocalCheck == nil {
		return IsLocalAIEndpoint(baseURL)
	}
	return r.LocalCheck(baseURL)
}

// Do thực hiện request qua đường định tuyến. `req` là request mà nơi gọi đã dựng
// cho provider ưu tiên (URL + model + Authorization); router chỉ đổi đích khi
// provider ưu tiên lỗi có thể phục hồi. jobKey rỗng = không chống trùng.
func (r *AICallRouter) Do(ctx context.Context, req *http.Request, userID uint, jobKey string) (*http.Response, error) {
	if req == nil {
		return nil, errors.New("request rỗng")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	release, err := r.acquireJob(jobKey)
	if err != nil {
		return nil, err
	}
	defer release()

	callCtx := ctx
	if r.cfg.TotalDeadline > 0 {
		var cancel context.CancelFunc
		callCtx, cancel = context.WithTimeout(ctx, r.cfg.TotalDeadline)
		defer cancel()
	}

	candidates, err := r.candidates(userID, req)
	if err != nil {
		return nil, err
	}

	var failures []string
	attempts := 0
	for _, candidate := range candidates {
		if attempts >= r.cfg.MaxAttempts {
			failures = append(failures, "hết ngân sách số lần thử")
			break
		}
		if err := callCtx.Err(); err != nil {
			return nil, err
		}
		probe, allowed := r.beginAttempt(candidate.provider.ID)
		if !allowed {
			failures = append(failures, fmt.Sprintf("%s: breaker đang mở", candidate.label()))
			continue
		}

		attempts++
		resp, retriable, err := r.attempt(callCtx, req, candidate)

		if err == nil && resp != nil && !retriable {
			// Thành công, hoặc lỗi cấu hình cần chẩn đoán: trả về nguyên trạng.
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				r.recordSuccess(candidate.provider.ID)
			} else {
				r.recordNeutral(candidate.provider.ID, probe)
			}
			resp.Header.Set(HeaderAIServedBy, strconv.FormatUint(uint64(candidate.provider.ID), 10))
			return resp, nil
		}

		// Thất bại có thể phục hồi (hoặc lỗi mạng).
		wait := time.Duration(0)
		if resp != nil {
			wait = retryAfter(resp, r.now())
			drain(resp)
		}
		if err != nil {
			if ctxErr := callCtx.Err(); ctxErr != nil {
				r.recordFailure(candidate.provider.ID, probe)
				return nil, ctxErr
			}
			failures = append(failures, fmt.Sprintf("%s: %v", candidate.label(), err))
		} else {
			failures = append(failures, fmt.Sprintf("%s: HTTP %d", candidate.label(), resp.StatusCode))
		}
		r.recordFailure(candidate.provider.ID, probe)

		if wait > 0 {
			if r.cfg.MaxRetryAfter > 0 && wait > r.cfg.MaxRetryAfter {
				wait = r.cfg.MaxRetryAfter
			}
			if deadline, ok := callCtx.Deadline(); ok && r.now().Add(wait).After(deadline) {
				failures = append(failures, "Retry-After vượt deadline, bỏ qua chờ")
				continue
			}
			if err := r.sleep(callCtx, wait); err != nil {
				return nil, err
			}
		}
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return nil, fmt.Errorf("%w: %s", ErrAllAIEndpointsFailed, strings.Join(failures, "; "))
}

// candidates trả về danh sách endpoint theo thứ tự ưu tiên: provider mà nơi gọi
// đã chọn trước, rồi endpoint nội bộ, rồi phần còn lại. Policy local_only loại
// bỏ mọi endpoint không nội bộ.
func (r *AICallRouter) candidates(userID uint, req *http.Request) ([]candidate, error) {
	providers, err := r.providers.GetProviders(userID)
	if err != nil {
		return nil, err
	}
	if len(providers) == 0 {
		return nil, fmt.Errorf("%w: người dùng chưa có provider nào", ErrAllAIEndpointsFailed)
	}

	preferred := req.URL.String()
	var head []candidate
	var local, remote []candidate
	for i := range providers {
		provider := providers[i]
		if !provider.IsEnabled {
			continue
		}
		item := candidate{provider: provider, url: OpenAICompatibleChatURL(provider.BaseURL), local: r.isLocal(provider.BaseURL)}
		switch {
		case item.url == preferred:
			head = append(head, item)
		case item.local:
			local = append(local, item)
		default:
			remote = append(remote, item)
		}
	}

	if r.cfg.Policy == PolicyLocalOnly {
		remote = nil
		if len(head) > 0 && !head[0].local {
			head = nil // provider ưu tiên là cloud: không dùng trong local-only
		}
		if len(head) == 0 && len(local) == 0 {
			return nil, fmt.Errorf("%w: policy local_only nhưng không có endpoint nội bộ nào bật", ErrAllAIEndpointsFailed)
		}
	}

	out := make([]candidate, 0, len(head)+len(local)+len(remote))
	out = append(out, head...)
	out = append(out, local...)
	out = append(out, remote...)
	return out, nil
}

type candidate struct {
	provider models.AIProviderConfig
	url      string
	local    bool
}

func (c candidate) label() string {
	scope := "cloud"
	if c.local {
		scope = "nội bộ"
	}
	return fmt.Sprintf("%s (%s, id=%d)", c.provider.Name, scope, c.provider.ID)
}

// attempt thực hiện một lần gọi tới đúng một endpoint. Trả về (resp, retriable, err).
func (r *AICallRouter) attempt(ctx context.Context, original *http.Request, cand candidate) (*http.Response, bool, error) {
	attemptCtx := ctx
	if r.cfg.AttemptTimeout > 0 {
		var cancel context.CancelFunc
		attemptCtx, cancel = context.WithTimeout(ctx, r.cfg.AttemptTimeout)
		defer cancel()
	}

	req := original.Clone(attemptCtx)
	if cand.url != original.URL.String() {
		parsed, err := url.Parse(cand.url)
		if err != nil {
			return nil, false, fmt.Errorf("URL endpoint không hợp lệ: %w", err)
		}
		req.URL = parsed
		if strings.HasPrefix(original.URL.Path, "/") {
			req.URL.Path = parsed.Path
		}
		if err := retargetBody(req, original, cand.provider.Model); err != nil {
			return nil, false, err
		}
	}
	if key := strings.TrimSpace(cand.provider.APIKey); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}

	resp, err := r.client.Do(req)
	if err != nil {
		// Hết hạn của CHÍNH lần thử này (nơi gọi chưa huỷ) ⇒ đây là lỗi TẠM THỜI: endpoint quá chậm,
		// còn endpoint khác thì phải thử tiếp. Trước đây trường hợp này bị gộp với "nơi gọi huỷ" nên
		// app báo "không thử lại và không nối model khác vào" ⇒ mất cả bản tóm tắt lẫn fallback.
		if attemptCtx.Err() != nil && ctx.Err() == nil {
			return nil, true, fmt.Errorf("hết hạn chờ endpoint sau %s (endpoint quá chậm): %w", r.cfg.AttemptTimeout, err)
		}
		return nil, isRetriableTransportError(err), err
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return resp, false, nil
	}
	if isRetriableStatus(resp.StatusCode) {
		return resp, true, nil
	}
	return resp, false, nil
}

// retargetBody đổi trường "model" trong body JSON sang model của endpoint mới;
// body không phải JSON object thì giữ nguyên.
func retargetBody(req, original *http.Request, model string) error {
	if original.GetBody == nil {
		return nil
	}
	body, err := original.GetBody()
	if err != nil {
		return err
	}
	raw, err := io.ReadAll(body)
	_ = body.Close()
	if err != nil {
		return err
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		req.Body = io.NopCloser(bytes.NewReader(raw))
		req.ContentLength = int64(len(raw))
		req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(raw)), nil }
		return nil
	}
	if model != "" {
		payload["model"] = model
	}
	updated, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req.Body = io.NopCloser(bytes.NewReader(updated))
	req.ContentLength = int64(len(updated))
	req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(updated)), nil }
	return nil
}

func isRetriableStatus(code int) bool {
	switch code {
	case http.StatusRequestTimeout, http.StatusTooEarly, http.StatusTooManyRequests,
		http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable,
		http.StatusGatewayTimeout, http.StatusInsufficientStorage:
		return true
	}
	return false
}

func isRetriableTransportError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) {
		return false
	}
	return true
}

// retryAfter đọc header Retry-After (giây hoặc HTTP date).
func retryAfter(resp *http.Response, now time.Time) time.Duration {
	raw := strings.TrimSpace(resp.Header.Get("Retry-After"))
	if raw == "" {
		return 0
	}
	if seconds, err := strconv.Atoi(raw); err == nil {
		if seconds <= 0 {
			return 0
		}
		return time.Duration(seconds) * time.Second
	}
	if when, err := http.ParseTime(raw); err == nil {
		if d := when.Sub(now); d > 0 {
			return d
		}
	}
	return 0
}

func drain(resp *http.Response) {
	if resp == nil || resp.Body == nil {
		return
	}
	_, _ = io.CopyN(io.Discard, resp.Body, 64*1024)
	_ = resp.Body.Close()
}

func (r *AICallRouter) beginAttempt(id uint) (bool, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	state := r.states[id]
	if state == nil {
		state = &endpointState{}
		r.states[id] = state
	}
	now := r.now()
	if state.openTill.IsZero() || now.After(state.openTill) {
		if !state.openTill.IsZero() {
			// Hết cooldown: cho phép đúng một lần thử (nửa-mở).
			if state.probing {
				return false, false
			}
			state.probing = true
		}
		return true, true
	}
	return false, false
}

func (r *AICallRouter) recordSuccess(id uint) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.states[id] = &endpointState{}
}

func (r *AICallRouter) recordNeutral(id uint, probe bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if state := r.states[id]; state != nil {
		state.probing = false
		state.failures = 0
	}
}

func (r *AICallRouter) recordFailure(id uint, probe bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	state := r.states[id]
	if state == nil {
		state = &endpointState{}
		r.states[id] = state
	}
	state.probing = false
	state.failures++
	if state.failures >= r.cfg.BreakerThreshold {
		state.openTill = r.now().Add(r.cfg.BreakerCooldown)
		state.failures = 0
	}
	_ = probe
}

func (r *AICallRouter) acquireJob(jobKey string) (func(), error) {
	if strings.TrimSpace(jobKey) == "" {
		return func() {}, nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.inflight[jobKey]; exists {
		return nil, fmt.Errorf("%w: %s", ErrAIJobInFlight, jobKey)
	}
	r.inflight[jobKey] = inflightJob{}
	return func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		delete(r.inflight, jobKey)
	}, nil
}

// ServedBy đọc endpoint đã phục vụ từ response (0 nếu không rõ).
func ServedBy(resp *http.Response) uint {
	if resp == nil {
		return 0
	}
	raw := resp.Header.Get(HeaderAIServedBy)
	if raw == "" {
		return 0
	}
	id, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		return 0
	}
	return uint(id)
}
