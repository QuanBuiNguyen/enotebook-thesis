package services

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"cohere-stt-backend/internal/models"
)

// W07 — định tuyến gọi AI: timeout→success, 429 + Retry-After, breaker nửa-mở,
// tất cả endpoint chết, hủy, job trùng, và policy local_only không bao giờ gọi
// cloud (đếm request phải bằng 0).

type mockEndpoint struct {
	server  *httptest.Server
	calls   atomic.Int64
	lastReq atomic.Value // string: body nhận được
	handler atomic.Value // func(http.ResponseWriter, *http.Request)
}

func newMockEndpoint(t *testing.T, handler func(w http.ResponseWriter, r *http.Request)) *mockEndpoint {
	t.Helper()
	m := &mockEndpoint{}
	m.handler.Store(handler)
	m.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.calls.Add(1)
		body, _ := io.ReadAll(r.Body)
		m.lastReq.Store(string(body))
		current, _ := m.handler.Load().(func(http.ResponseWriter, *http.Request))
		if current == nil {
			reply(w, http.StatusInternalServerError, "")
			return
		}
		current(w, r)
	}))
	t.Cleanup(m.server.Close)
	return m
}

// setHandler đổi hành vi của mock nhưng vẫn đếm request (khác với việc gán lại
// server.Config.Handler — làm vậy sẽ mất luôn bộ đếm).
func (m *mockEndpoint) setHandler(handler func(w http.ResponseWriter, r *http.Request)) {
	m.handler.Store(handler)
}

func (m *mockEndpoint) chatURL() string { return OpenAICompatibleChatURL(m.server.URL) }

func reply(w http.ResponseWriter, status int, content string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if status >= 400 {
		fmt.Fprintf(w, `{"error":{"message":"loi %d"}}`, status)
		return
	}
	fmt.Fprintf(w, `{"choices":[{"message":{"content":%q}}]}`, content)
}

// setupRouter tạo DB + 2 provider (nội bộ và cloud) trỏ tới 2 mock server.
func setupRouter(t *testing.T, cfg AIRouterConfig) (*AICallRouter, *mockEndpoint, *mockEndpoint, uint) {
	t.Helper()
	db := setupMeetingTestDB(t)
	if err := db.AutoMigrate(&models.AIProviderConfig{}); err != nil {
		t.Fatalf("migrate provider config: %v", err)
	}
	providers := NewAIProviderService(db, "", "", "")

	local := newMockEndpoint(t, func(w http.ResponseWriter, r *http.Request) { reply(w, 200, "local ok") })
	cloud := newMockEndpoint(t, func(w http.ResponseWriter, r *http.Request) { reply(w, 200, "cloud ok") })

	user := &models.User{Username: fmt.Sprintf("w07-%s-%d", t.Name(), time.Now().UnixNano()), FullName: "W07", Password: "x", OrgID: 1, Role: "member", SessionVersion: 1}
	if err := db.Create(user).Error; err != nil {
		t.Fatalf("tạo user: %v", err)
	}
	for _, spec := range []struct {
		name, base string
		def        bool
	}{
		{"LLM nội bộ", local.server.URL, true},
		{"Cloud", cloud.server.URL, false},
	} {
		if _, err := providers.CreateProvider(user.ID, &AIProviderInput{
			Name: spec.name, BaseURL: spec.base, APIKey: "key-" + spec.name, Model: "model-" + spec.name, IsDefault: spec.def, IsEnabled: true,
		}); err != nil {
			t.Fatalf("tạo provider %s: %v", spec.name, err)
		}
	}

	router := NewAICallRouter(providers, &http.Client{Timeout: 5 * time.Second}, cfg)
	// Mock server luôn chạy trên 127.0.0.1: coi endpoint có cổng của local là nội bộ,
	// còn lại là cloud — nhờ đó test đếm được request ra cloud.
	localPort := local.server.Listener.Addr().String()
	router.LocalCheck = func(baseURL string) bool { return strings.Contains(baseURL, localPort) }
	return router, local, cloud, user.ID
}

func chatRequest(t *testing.T, endpointURL string) *http.Request {
	t.Helper()
	payload := map[string]any{"model": "model-LLM nội bộ", "messages": []map[string]string{{"role": "user", "content": "xin chào"}}}
	body, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, endpointURL, bytes.NewReader(body))
	if err != nil {
		t.Fatalf("dựng request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer key-LLM nội bộ")
	return req
}

func TestRouter_TimeoutThenSuccess(t *testing.T) {
	cfg := DefaultAIRouterConfig()
	cfg.AttemptTimeout = 150 * time.Millisecond
	router, local, cloud, userID := setupRouter(t, cfg)
	local.setHandler(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(600 * time.Millisecond)
		reply(w, 200, "local qua muon")
	})

	resp, err := router.Do(context.Background(), chatRequest(t, local.chatURL()), userID, "")
	if err != nil {
		t.Fatalf("phải fallback sang cloud thành công: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if got := ServedBy(resp); got == 0 {
		t.Fatal("phải ghi lại endpoint đã phục vụ")
	}
	if cloud.calls.Load() != 1 {
		t.Errorf("cloud phải được gọi đúng 1 lần, nhận %d", cloud.calls.Load())
	}
	if local.calls.Load() != 1 {
		t.Errorf("endpoint nội bộ phải được thử một lần, nhận %d", local.calls.Load())
	}
	// Body gửi sang cloud phải mang model của cloud, không phải model của local.
	if body, _ := cloud.lastReq.Load().(string); !strings.Contains(body, "model-Cloud") {
		t.Errorf("phải đổi model theo endpoint mới, body: %s", body)
	}
}

func TestRouter_RetryAfterWaitedThenFallback(t *testing.T) {
	cfg := DefaultAIRouterConfig()
	cfg.AttemptTimeout = 2 * time.Second
	router, local, cloud, userID := setupRouter(t, cfg)
	local.setHandler(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "1")
		reply(w, http.StatusTooManyRequests, "")
	})

	start := time.Now()
	resp, err := router.Do(context.Background(), chatRequest(t, local.chatURL()), userID, "")
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("phải chuyển sang endpoint khác: %v", err)
	}
	defer resp.Body.Close()
	if elapsed < 900*time.Millisecond {
		t.Errorf("phải tôn trọng Retry-After (~1s), chỉ chờ %v", elapsed)
	}
	if cloud.calls.Load() != 1 {
		t.Errorf("cloud phải được gọi 1 lần, nhận %d", cloud.calls.Load())
	}
}

func TestRouter_BreakerOpensThenHalfOpenRecovers(t *testing.T) {
	cfg := DefaultAIRouterConfig()
	cfg.MaxAttempts = 1
	cfg.BreakerThreshold = 2
	cfg.BreakerCooldown = 5 * time.Second
	router, local, cloud, userID := setupRouter(t, cfg)

	failing := atomic.Bool{}
	failing.Store(true)
	local.setHandler(func(w http.ResponseWriter, r *http.Request) {
		if failing.Load() {
			reply(w, http.StatusServiceUnavailable, "")
			return
		}
		reply(w, 200, "local da hoi")
	})

	// Đồng hồ giả để không phải chờ thật.
	base := time.Now()
	var offset atomic.Int64
	router.now = func() time.Time { return base.Add(time.Duration(offset.Load())) }

	// MaxAttempts=1: hai lần gọi đầu đều thử endpoint nội bộ và đều lỗi ⇒ breaker mở.
	for i := 0; i < 2; i++ {
		if _, err := router.Do(context.Background(), chatRequest(t, local.chatURL()), userID, ""); err == nil {
			t.Fatalf("lần %d phải lỗi", i+1)
		}
	}
	if local.calls.Load() != 2 {
		t.Fatalf("endpoint nội bộ phải nhận 2 lần gọi, nhận %d", local.calls.Load())
	}

	// Breaker đang mở: endpoint nội bộ không được đánh thức; lời gọi đi đường dự phòng.
	resp3, err := router.Do(context.Background(), chatRequest(t, local.chatURL()), userID, "")
	if err != nil {
		t.Fatalf("breaker mở thì phải chuyển sang endpoint dự phòng: %v", err)
	}
	resp3.Body.Close()
	if local.calls.Load() != 2 {
		t.Errorf("breaker mở mà vẫn gọi endpoint nội bộ (%d lần)", local.calls.Load())
	}
	if cloud.calls.Load() != 1 {
		t.Errorf("phải fallback sang cloud khi breaker mở, nhận %d", cloud.calls.Load())
	}

	// Hết cooldown: nửa-mở, một lần thử được đi qua và thành công ⇒ breaker đóng lại.
	offset.Store(int64(6 * time.Second))
	failing.Store(false)
	resp, err := router.Do(context.Background(), chatRequest(t, local.chatURL()), userID, "")
	if err != nil {
		t.Fatalf("nửa-mở phải thử lại được: %v", err)
	}
	resp.Body.Close()
	if local.calls.Load() != 3 {
		t.Errorf("nửa-mở phải gọi đúng một lần, tổng %d", local.calls.Load())
	}
	if _, err := router.Do(context.Background(), chatRequest(t, local.chatURL()), userID, ""); err != nil {
		t.Errorf("sau khi thành công breaker phải đóng: %v", err)
	}
	if local.calls.Load() != 4 {
		t.Errorf("sau khi đóng, lời gọi phải quay lại endpoint nội bộ, tổng %d", local.calls.Load())
	}
	if cloud.calls.Load() != 1 {
		t.Errorf("cloud chỉ được gọi đúng một lần (lúc breaker mở), nhận %d", cloud.calls.Load())
	}
}

func TestRouter_AllEndpointsDown(t *testing.T) {
	cfg := DefaultAIRouterConfig()
	router, local, cloud, userID := setupRouter(t, cfg)
	local.setHandler(func(w http.ResponseWriter, r *http.Request) { reply(w, http.StatusBadGateway, "") })
	cloud.setHandler(func(w http.ResponseWriter, r *http.Request) { reply(w, http.StatusServiceUnavailable, "") })

	_, err := router.Do(context.Background(), chatRequest(t, local.chatURL()), userID, "")
	if err == nil {
		t.Fatal("mọi endpoint chết thì phải trả lỗi")
	}
	if !errors.Is(err, ErrAllAIEndpointsFailed) {
		t.Fatalf("lỗi phải bọc ErrAllAIEndpointsFailed: %v", err)
	}
	if !strings.Contains(err.Error(), "LLM nội bộ") || !strings.Contains(err.Error(), "Cloud") {
		t.Errorf("lỗi phải nêu cả hai endpoint: %v", err)
	}
}

func TestRouter_ContextCancelStopsFallback(t *testing.T) {
	cfg := DefaultAIRouterConfig()
	cfg.AttemptTimeout = 3 * time.Second
	router, local, cloud, userID := setupRouter(t, cfg)
	local.setHandler(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(400 * time.Millisecond)
		reply(w, 200, "muon")
	})

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	_, err := router.Do(ctx, chatRequest(t, local.chatURL()), userID, "")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("phải trả lỗi hết hạn: %v", err)
	}
	if cloud.calls.Load() != 0 {
		t.Errorf("bị hủy thì không được thử endpoint khác (%d)", cloud.calls.Load())
	}
}

func TestRouter_DuplicateJobRejected(t *testing.T) {
	cfg := DefaultAIRouterConfig()
	cfg.AttemptTimeout = 3 * time.Second
	router, local, _, userID := setupRouter(t, cfg)
	release := make(chan struct{})
	local.setHandler(func(w http.ResponseWriter, r *http.Request) {
		<-release
		reply(w, 200, "xong")
	})

	var wg sync.WaitGroup
	results := make([]error, 2)
	wg.Add(2)
	for i := 0; i < 2; i++ {
		go func(idx int) {
			defer wg.Done()
			resp, err := router.Do(context.Background(), chatRequest(t, local.chatURL()), userID, "meeting-1-summary")
			if err == nil {
				resp.Body.Close()
			}
			results[idx] = err
		}(i)
	}
	time.Sleep(150 * time.Millisecond)
	close(release)
	wg.Wait()

	inFlight := 0
	for _, err := range results {
		if errors.Is(err, ErrAIJobInFlight) {
			inFlight++
		} else if err != nil {
			t.Fatalf("lỗi ngoài dự kiến: %v", err)
		}
	}
	if inFlight != 1 {
		t.Fatalf("đúng một lời gọi phải bị từ chối vì trùng job, nhận %d", inFlight)
	}
	if local.calls.Load() != 1 {
		t.Errorf("chỉ được gọi endpoint một lần, nhận %d", local.calls.Load())
	}
}

func TestRouter_ConfigErrorIsNotRetried(t *testing.T) {
	cfg := DefaultAIRouterConfig()
	router, local, cloud, userID := setupRouter(t, cfg)
	local.setHandler(func(w http.ResponseWriter, r *http.Request) { reply(w, http.StatusUnauthorized, "") })

	resp, err := router.Do(context.Background(), chatRequest(t, local.chatURL()), userID, "")
	if err != nil {
		t.Fatalf("lỗi cấu hình phải trả về response để chẩn đoán: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("phải giữ nguyên 401, nhận %d", resp.StatusCode)
	}
	if cloud.calls.Load() != 0 {
		t.Errorf("401 không được fallback/xoay key sang endpoint khác (%d)", cloud.calls.Load())
	}
}

func TestRouter_LocalOnlyNeverCallsCloud(t *testing.T) {
	cfg := DefaultAIRouterConfig()
	cfg.Policy = PolicyLocalOnly
	cfg.MaxAttempts = 3
	router, local, cloud, userID := setupRouter(t, cfg)
	local.setHandler(func(w http.ResponseWriter, r *http.Request) { reply(w, http.StatusServiceUnavailable, "") })

	_, err := router.Do(context.Background(), chatRequest(t, local.chatURL()), userID, "")
	if err == nil {
		t.Fatal("local-only mà endpoint nội bộ lỗi thì phải trả lỗi")
	}
	if cloud.calls.Load() != 0 {
		t.Errorf("policy local_only: số request tới cloud phải bằng 0, nhận %d", cloud.calls.Load())
	}
	// Người dùng chọn cloud làm provider ưu tiên cũng không được vượt policy.
	_, err = router.Do(context.Background(), chatRequest(t, cloud.chatURL()), userID, "")
	if err == nil {
		t.Fatal("local-only phải từ chối cả khi provider ưu tiên là cloud")
	}
	if cloud.calls.Load() != 0 {
		t.Errorf("policy local_only: cloud phải vẫn bằng 0, nhận %d", cloud.calls.Load())
	}
}

func TestRouter_NoEndpointForPolicy(t *testing.T) {
	cfg := DefaultAIRouterConfig()
	cfg.Policy = PolicyLocalOnly
	db := setupMeetingTestDB(t)
	db.AutoMigrate(&models.AIProviderConfig{})
	providers := NewAIProviderService(db, "", "", "")
	user := &models.User{Username: fmt.Sprintf("w07-only-cloud-%d", time.Now().UnixNano()), FullName: "W07", Password: "x", OrgID: 1, Role: "member", SessionVersion: 1}
	db.Create(user)
	cloudMock := newMockEndpoint(t, func(w http.ResponseWriter, r *http.Request) { reply(w, 200, "cloud") })
	if _, err := providers.CreateProvider(user.ID, &AIProviderInput{Name: "Cloud", BaseURL: cloudMock.server.URL, APIKey: "k", Model: "m", IsDefault: true, IsEnabled: true}); err != nil {
		t.Fatalf("tạo provider: %v", err)
	}
	router := NewAICallRouter(providers, nil, cfg)
	router.LocalCheck = func(string) bool { return false }

	_, err := router.Do(context.Background(), chatRequest(t, cloudMock.chatURL()), user.ID, "")
	if !errors.Is(err, ErrAllAIEndpointsFailed) {
		t.Fatalf("phải báo không có endpoint nội bộ: %v", err)
	}
	if cloudMock.calls.Load() != 0 {
		t.Errorf("cloud phải nhận 0 request, nhận %d", cloudMock.calls.Load())
	}
}

func TestRoutePolicyAndLocalDetection(t *testing.T) {
	if ParseRoutePolicy("LOCAL_ONLY") != PolicyLocalOnly || ParseRoutePolicy("offline") != PolicyLocalOnly {
		t.Error("policy local_only phải nhận nhiều cách viết")
	}
	if ParseRoutePolicy("") != PolicyHybrid || ParseRoutePolicy("la-lung") != PolicyHybrid {
		t.Error("policy lạ phải rơi về hybrid")
	}
	local := []string{"http://127.0.0.1:8000/v1", "http://localhost:8000/v1", "http://192.168.200.35:8000/v1", "http://10.0.0.5/v1", "http://host.docker.internal:8000/v1"}
	for _, u := range local {
		if !IsLocalAIEndpoint(u) {
			t.Errorf("%s phải được coi là nội bộ", u)
		}
	}
	for _, u := range []string{"https://api.openai.com/v1", "https://generativelanguage.googleapis.com/v1beta", "https://8.8.8.8/v1"} {
		if IsLocalAIEndpoint(u) {
			t.Errorf("%s không được coi là nội bộ", u)
		}
	}
}

func TestAIRouterConfigFromEnv(t *testing.T) {
	env := map[string]string{"AI_DATA_POLICY": "local_only", "AI_MAX_ATTEMPTS": "5", "AI_ATTEMPT_TIMEOUT_SECONDS": "12", "AI_BREAKER_THRESHOLD": "abc", "AI_BREAKER_COOLDOWN_SECONDS": "0"}
	cfg := AIRouterConfigFromEnv(func(k string) string { return env[k] })
	if cfg.Policy != PolicyLocalOnly || cfg.MaxAttempts != 5 || cfg.AttemptTimeout != 12*time.Second {
		t.Fatalf("cấu hình đọc sai: %+v", cfg)
	}
	if cfg.BreakerThreshold != DefaultAIRouterConfig().BreakerThreshold {
		t.Errorf("giá trị sai phải giữ mặc định, nhận %d", cfg.BreakerThreshold)
	}
	if cfg.BreakerCooldown != DefaultAIRouterConfig().BreakerCooldown {
		t.Errorf("giá trị ngoài khoảng phải giữ mặc định, nhận %v", cfg.BreakerCooldown)
	}
}
