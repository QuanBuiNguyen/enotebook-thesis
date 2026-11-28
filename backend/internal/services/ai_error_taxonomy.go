package services

import (
	"context"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strings"
)

// W06 (phần còn lại) — ma trận lỗi (error taxonomy) của AI provider.
//
// Mọi lỗi đến từ provider hoặc từ đầu ra của model phải được phân loại thành
// MỘT loại đã biết, kèm ĐÚNG MỘT hành vi (thử lại / hạ cấp / báo lỗi ngay), mã
// lỗi máy đọc được và hướng dẫn cho người vận hành. Không nhánh nào được rơi
// vào trạng thái "đoán rồi thử lại vô ích".
//
// Phân chia trách nhiệm với AI router (W07):
//   - AI router giữ NGÂN SÁCH số lần thử và fallback endpoint cho lỗi có thể
//     phục hồi (429, 5xx, timeout, lỗi mạng);
//   - tầng dịch vụ (file này) phân loại lỗi CUỐI CÙNG, quyết định HẠ CẤP (bỏ ép
//     schema, chia nhỏ nội dung, hoặc một lượt sửa output) hay DỪNG ngay.
//   - tầng dịch vụ KHÔNG tự lặp HTTP cho lỗi tạm thời: nếu lặp ở đây thì mỗi lời
//     gọi AI sẽ nhân đôi ngân sách của router. Cờ Retryable chỉ báo cho nơi gọi
//     biết đây là lỗi tạm thời.

type AIFailureKind string

const (
	// Lỗi cấu hình / quyền: dừng ngay, chẩn đoán cho người vận hành.
	FailureAuth         AIFailureKind = "provider_auth"
	FailureBadRequest   AIFailureKind = "provider_bad_request"
	FailureModelMissing AIFailureKind = "model_not_found"
	FailureConfig       AIFailureKind = "provider_config"
	FailureInternal     AIFailureKind = "internal_error"
	// Lỗi ĐẦU VÀO không dùng được (cuộc họp chưa có bản ghi, nội dung rỗng...):
	// người dùng tự sửa được, và phải được nói rõ là sửa được — không phải lỗi hệ thống.
	FailureInput AIFailureKind = "input_unusable"

	// Lỗi có thể hạ cấp có kiểm soát.
	FailureSchemaUnsupported AIFailureKind = "schema_unsupported"
	FailureContextOverflow   AIFailureKind = "context_overflow"
	FailureCapability        AIFailureKind = "capability_unsupported"

	// Lỗi tạm thời: ngân sách thử lại do AI router quyết định.
	FailureRateLimited AIFailureKind = "rate_limited"
	FailureServer      AIFailureKind = "provider_server"
	FailureTimeout     AIFailureKind = "timeout"
	FailureNetwork     AIFailureKind = "network"
	FailureCanceled    AIFailureKind = "canceled"

	// Lỗi đầu ra của model: đúng MỘT lượt sửa rồi mới báo lỗi.
	FailureOutputMalformed AIFailureKind = "output_malformed"
	FailureOutputInvalid   AIFailureKind = "output_schema_invalid"

	// Chốt an toàn: hết số lần gọi cho phép (schema + sửa output).
	FailureAttemptBudget AIFailureKind = "attempt_budget_exhausted"
)

// AIFailureAction — hành vi duy nhất được phép cho một loại lỗi.
type AIFailureAction string

const (
	// ActionRetry — lỗi tạm thời; thử lại theo ngân sách của AI router.
	ActionRetry AIFailureAction = "retry"
	// ActionDropSchema — provider từ chối ép schema; bỏ ép và gọi lại ĐÚNG MỘT lần.
	ActionDropSchema AIFailureAction = "drop_schema"
	// ActionRechunk — nội dung vượt context; hạ cấp sang chia nhỏ (map-reduce).
	ActionRechunk AIFailureAction = "rechunk"
	// ActionRepairOnce — đầu ra sai; gửi kèm lỗi và cho ĐÚNG MỘT lượt sửa.
	ActionRepairOnce AIFailureAction = "repair_once"
	// ActionFailFast — báo lỗi ngay, không thử lại.
	ActionFailFast AIFailureAction = "fail_fast"
)

// failureRule — một dòng của ma trận lỗi.
type failureRule struct {
	Kind   AIFailureKind
	Action AIFailureAction
	Code   string
	Hint   string
}

// providerFailureMatrix — bảng ánh xạ loại lỗi → hành vi. Mọi loại lỗi mới
// phải được thêm vào đây; test TestFailureMatrix_EveryKindHasRule kiểm tra tính
// đầy đủ để không có nhánh nào rơi vào mặc định mơ hồ.
var providerFailureMatrix = []failureRule{
	{Kind: FailureAuth, Action: ActionFailFast, Code: "ai_provider_auth",
		Hint: "kiểm tra API key và quyền của provider; KHÔNG xoay key hay đổi endpoint để lách hạn mức"},
	{Kind: FailureBadRequest, Action: ActionFailFast, Code: "ai_provider_bad_request",
		Hint: "provider từ chối yêu cầu; kiểm tra model, Base URL và cấu hình provider rồi chạy lại nút kiểm tra kết nối"},
	{Kind: FailureModelMissing, Action: ActionFailFast, Code: "ai_model_not_found",
		Hint: "kiểm tra tên model và Base URL (endpoint phải là OpenAI-compatible /chat/completions)"},
	{Kind: FailureConfig, Action: ActionFailFast, Code: "ai_provider_config",
		Hint: "chưa cấu hình AI provider: cần Base URL, API key và model hợp lệ"},
	{Kind: FailureInternal, Action: ActionFailFast, Code: "ai_internal_error",
		Hint: "lỗi nội bộ khi dựng yêu cầu AI; xem log backend theo correlation ID"},
	{Kind: FailureInput, Action: ActionFailFast, Code: "ai_input_missing",
		Hint: "cuộc họp chưa có nội dung để xử lý; hãy ghi âm, nhập bản ghi hoặc chọn đoạn khác rồi chạy lại"},

	{Kind: FailureSchemaUnsupported, Action: ActionDropSchema, Code: "ai_schema_unsupported",
		Hint: "provider không nhận ép schema; hệ thống bỏ ép schema rồi gọi lại đúng một lần ở mức thấp hơn và vẫn tự kiểm tra JSON"},
	{Kind: FailureContextOverflow, Action: ActionRechunk, Code: "ai_context_overflow",
		Hint: "nội dung vượt context của provider; hạ cấp sang chia nhỏ nội dung (tóm tắt từng phần/map-reduce) hoặc tăng context_tokens của provider"},
	{Kind: FailureCapability, Action: ActionFailFast, Code: "ai_capability_unsupported",
		Hint: "provider chưa khai báo năng lực này; khai báo capability đã xác minh hoặc chọn provider khác"},

	{Kind: FailureRateLimited, Action: ActionRetry, Code: "ai_rate_limited",
		Hint: "provider giới hạn tần suất; chờ theo Retry-After rồi thử lại trong ngân sách của router"},
	{Kind: FailureServer, Action: ActionRetry, Code: "ai_provider_server_error",
		Hint: "lỗi phía provider; router sẽ thử endpoint khác trong ngân sách cho phép"},
	{Kind: FailureTimeout, Action: ActionRetry, Code: "ai_provider_timeout",
		Hint: "provider quá thời gian; kiểm tra máy chủ model (hoặc tăng timeout mỗi lần thử)"},
	{Kind: FailureNetwork, Action: ActionRetry, Code: "ai_provider_network",
		Hint: "không kết nối được endpoint; kiểm tra mạng, DNS và địa chỉ dịch vụ model"},
	{Kind: FailureCanceled, Action: ActionFailFast, Code: "ai_canceled",
		Hint: "lời gọi đã bị hủy theo yêu cầu; không thử lại và không nối model khác vào"},

	{Kind: FailureOutputMalformed, Action: ActionRepairOnce, Code: "ai_output_malformed",
		Hint: "model trả về không phải JSON hợp lệ; lỗi đã được gửi kèm trong một lượt sửa, hết lượt thì báo lỗi cho người dùng"},
	{Kind: FailureOutputInvalid, Action: ActionRepairOnce, Code: "ai_output_schema_invalid",
		Hint: "JSON đúng cú pháp nhưng sai schema hoặc thiếu nội dung; lỗi đã được gửi kèm trong một lượt sửa"},

	{Kind: FailureAttemptBudget, Action: ActionFailFast, Code: "ai_attempt_budget",
		Hint: "vòng gọi đã dùng hết số lần cho phép (ép schema + một lượt sửa); dừng thay vì lặp vô hạn"},
}

// failureRules — tra cứu theo loại lỗi.
var failureRules = func() map[AIFailureKind]failureRule {
	rules := make(map[AIFailureKind]failureRule, len(providerFailureMatrix))
	for _, rule := range providerFailureMatrix {
		rules[rule.Kind] = rule
	}
	return rules
}()

// ProviderFailureMatrix — bảng ma trận lỗi để kiểm tra/tài liệu hóa.
func ProviderFailureMatrix() []failureRule {
	return append([]failureRule(nil), providerFailureMatrix...)
}

func failureRuleFor(kind AIFailureKind) failureRule {
	if rule, ok := failureRules[kind]; ok {
		return rule
	}
	return failureRules[FailureInternal]
}

// AIFailure implements error — lỗi AI đã phân loại, có mã máy đọc được.
type AIFailure struct {
	Kind       AIFailureKind
	Action     AIFailureAction
	Stage      string
	StatusCode int
	Retryable  bool
	Provider   string
	Detail     string
	Cause      error
}

// Code — mã lỗi máy đọc được (để handler trả về cho UI và log correlation).
func (f *AIFailure) Code() string {
	if f == nil {
		return failureRules[FailureInternal].Code
	}
	return failureRuleFor(f.Kind).Code
}

// Hint — hướng dẫn xử lý cho người dùng/vận hành.
func (f *AIFailure) Hint() string {
	if f == nil {
		return ""
	}
	return failureRuleFor(f.Kind).Hint
}

// Error — thông điệp đã làm sạch: KHÔNG chứa API key và không chứa nội dung
// transcript (Detail đã bị làm sạch và cắt ngắn trước khi tới đây).
func (f *AIFailure) Error() string {
	if f == nil {
		return "lỗi AI không xác định"
	}
	parts := []string{fmt.Sprintf("[%s]", f.Code())}
	if strings.TrimSpace(f.Stage) != "" {
		parts = append(parts, f.Stage)
	}
	if f.StatusCode > 0 {
		parts = append(parts, fmt.Sprintf("HTTP %d", f.StatusCode))
	}
	if strings.TrimSpace(f.Provider) != "" {
		parts = append(parts, "provider: "+f.Provider)
	}
	if strings.TrimSpace(f.Detail) != "" {
		parts = append(parts, f.Detail)
	}
	if hint := f.Hint(); hint != "" {
		parts = append(parts, "→ "+hint)
	}
	if f.Retryable {
		parts = append(parts, "(lỗi tạm thời: có thể thử lại trong ngân sách cho phép)")
	}
	return strings.Join(parts, " ")
}

func (f *AIFailure) Unwrap() error { return f.Cause }

// newFailure dựng AIFailure và tự sửa hành vi cho nhất quán: một loại lỗi chỉ
// có một hành vi, nhưng nếu cờ Retryable không bật thì không bao giờ trả
// ActionRetry (tránh "thử lại" trong khi ngân sách không cho phép).
func newFailure(kind AIFailureKind, stage, provider string, status int, retryable bool, detail string, cause error) *AIFailure {
	rule := failureRuleFor(kind)
	action := rule.Action
	if action == ActionRetry && !retryable {
		action = ActionFailFast
	}
	return &AIFailure{
		Kind:       kind,
		Action:     action,
		Stage:      stage,
		StatusCode: status,
		Retryable:  retryable,
		Provider:   provider,
		Detail:     SanitizeProviderDetail(detail),
		Cause:      cause,
	}
}

// NewInputFailure — lỗi đầu vào không dùng được, ở một bước AI cụ thể.
//
// Vì sao cần loại riêng: đây là lỗi NGƯỜI DÙNG tự sửa được (ghi âm/nhập bản ghi), khác hẳn
// lỗi hệ thống. Gộp nó vào "lỗi nội bộ" khiến người dùng đi tìm lỗi hệ thống không có.
func NewInputFailure(stage, detail string) *AIFailure {
	return newFailure(FailureInput, stage, "", 0, false, detail, nil)
}

// ── Làm sạch chi tiết lỗi ────────────────────────────────────────────────────
var providerSecretPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)bearer\s+[A-Za-z0-9._\-]{4,}`),
	regexp.MustCompile(`(?i)\bsk-[A-Za-z0-9._\-]{4,}`),
	// Cho phép dấu \" và khoảng trắng quanh tên trường/khoảng trắng để bắt được cả
	// chi tiết JSON đã bị escape trong body lỗi.
	regexp.MustCompile(`(?i)(api[_-]?key|authorization|x-api-key)[\\"\s]*[:=][\\"\s]*[^"\\,\s}]{4,}`),
}

// SanitizeProviderDetail — cắt ngắn và che credential trước khi đưa chi tiết
// của provider vào lỗi/log (W05: log không được chứa key).
func SanitizeProviderDetail(detail string) string {
	cleaned := detail
	for _, pattern := range providerSecretPatterns {
		cleaned = pattern.ReplaceAllString(cleaned, "[đã ẩn]")
	}
	return limitRunes(strings.TrimSpace(cleaned), 300)
}

// ── Phân loại theo mã HTTP ───────────────────────────────────────────────────

// dấu hiệu nội dung vượt context (provider trả trong body lỗi).
var contextOverflowSignals = []string{
	"context length", "context_length_exceeded", "maximum context", "max context",
	"too many tokens", "maximum number of tokens", "prompt is too long", "input is too long",
	"exceeds the maximum", "payload too large", "request entity too large", "reduce the length",
	"quá dài", "qua dai", "vượt quá ngữ cảnh", "vuot qua ngu canh",
}

// dấu hiệu provider không nhận ép schema (chỉ dùng cho 400/413/422).
var schemaRejectedSignals = []string{
	"response_format", "json_schema", "json schema", "structured output", "structured_output",
	"guided decoding", "guided_json", "guided decoding backend", "json mode",
}

func containsAnySignal(lowered string, signals []string) bool {
	for _, signal := range signals {
		if strings.Contains(lowered, signal) {
			return true
		}
	}
	return false
}

// httpFailureKind — mã HTTP → loại lỗi cơ bản (trước khi xét dấu hiệu trong body).
func httpFailureKind(status int) AIFailureKind {
	switch {
	case status == 401 || status == 403:
		return FailureAuth
	case status == 404:
		return FailureModelMissing
	case status == 408 || status == 425:
		return FailureTimeout
	case status == 429:
		return FailureRateLimited
	case status >= 500:
		return FailureServer
	default:
		// 400/413/422 và mọi mã lạ khác: coi là yêu cầu bị từ chối → dừng và báo
		// rõ, không đoán.
		return FailureBadRequest
	}
}

// ClassifyHTTPFailure — phân loại lỗi HTTP của provider kèm hành vi tương ứng.
//
// Cờ Retryable lấy TRỰC TIẾP từ isRetriableStatus của AI router để hai tầng
// không bao giờ bất đồng về việc "lỗi này thử lại được hay không".
func ClassifyHTTPFailure(stage, provider string, status int, body string) *AIFailure {
	kind := httpFailureKind(status)
	lowered := strings.ToLower(body)

	if status == 400 || status == 413 || status == 422 {
		switch {
		case containsAnySignal(lowered, contextOverflowSignals):
			kind = FailureContextOverflow
		case containsAnySignal(lowered, schemaRejectedSignals):
			kind = FailureSchemaUnsupported
		case status == 413:
			// 413 mà body không nêu dấu hiệu nào: vẫn là nội dung quá lớn → chia nhỏ.
			kind = FailureContextOverflow
		}
	}

	return newFailure(kind, stage, provider, status, isRetriableStatus(status), string(body), nil)
}

// ClassifyTransportFailure — phân loại lỗi không có mã HTTP (timeout, mạng, hủy).
func ClassifyTransportFailure(stage, provider string, err error) *AIFailure {
	if err == nil {
		return newFailure(FailureInternal, stage, provider, 0, false, "lỗi không xác định khi gọi provider", nil)
	}
	// HẾT HẠN phải được nhận TRƯỚC "bị huỷ": lỗi hết hạn của http.Client mang cả dấu hiệu huỷ
	// ("context canceled"/"request canceled"), nên xét huỷ trước sẽ biến endpoint chậm thành
	// "bị huỷ theo yêu cầu; không thử lại và không nối model khác vào" ⇒ mất bản tóm tắt và mất
	// luôn fallback (đo 05/10/2026 với provider tunnel id=13).
	var netErr net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()) ||
		strings.Contains(strings.ToLower(err.Error()), "timeout") {
		return newFailure(FailureTimeout, stage, provider, 0, true, err.Error(), err)
	}
	if errors.Is(err, context.Canceled) {
		return newFailure(FailureCanceled, stage, provider, 0, false, err.Error(), err)
	}
	return newFailure(FailureNetwork, stage, provider, 0, isRetriableTransportError(err), err.Error(), err)
}

// ── Phân loại theo nội dung đầu ra của model ─────────────────────────────────

// outputProblem — lỗi kiểm tra đầu ra, giữ nguyên loại để phân loại chính xác.
type outputProblem struct {
	malformed bool
	msg       string
	cause     error
}

func (e *outputProblem) Error() string { return e.msg }
func (e *outputProblem) Unwrap() error { return e.cause }

// MalformedOutput — model trả về không có JSON hoặc JSON hỏng cú pháp.
func MalformedOutput(detail string, cause error) error {
	return &outputProblem{malformed: true, msg: detail, cause: cause}
}

// InvalidOutputSchema — JSON đúng cú pháp nhưng sai schema/thiếu nội dung.
func InvalidOutputSchema(detail string, cause error) error {
	return &outputProblem{malformed: false, msg: detail, cause: cause}
}

// ClassifyOutputFailure — phân loại lỗi đầu ra sau khi đã dùng hết lượt sửa.
func ClassifyOutputFailure(stage string, err error) *AIFailure {
	kind := FailureOutputInvalid
	if err != nil {
		var problem *outputProblem
		if errors.As(err, &problem) && problem.malformed {
			kind = FailureOutputMalformed
		}
	}
	detail := "đầu ra của model không đúng schema"
	if err != nil {
		detail = err.Error()
	}
	return newFailure(kind, stage, "", 0, false, detail, err)
}

// ClassifyEmptyResponse — provider trả HTTP 200 nhưng không có nội dung đọc được.
func ClassifyEmptyResponse(stage, provider string, err error) *AIFailure {
	detail := "provider trả về nội dung rỗng"
	if err != nil {
		detail = err.Error()
	}
	return newFailure(FailureOutputMalformed, stage, provider, 0, false, detail, err)
}

// ── Dựng lỗi cho các nhánh cấu hình / năng lực / ngân sách ───────────────────

// NewConfigFailure — chưa cấu hình provider hoặc cấu hình không dùng được.
func NewConfigFailure(stage, provider string) *AIFailure {
	return newFailure(FailureConfig, stage, provider, 0, false, "provider chưa được cấu hình đầy đủ", nil)
}

// NewCapabilityFailure — yêu cầu một năng lực provider chưa khai báo.
func NewCapabilityFailure(stage, capability, provider string) *AIFailure {
	return newFailure(FailureCapability, stage, provider, 0, false,
		fmt.Sprintf("provider không khai báo năng lực %q (không mặc định coi là có)", capability), nil)
}

// NewInternalFailure — lỗi dựng yêu cầu phía ta (payload/URL không hợp lệ).
func NewInternalFailure(stage string, err error) *AIFailure {
	detail := "lỗi nội bộ"
	if err != nil {
		detail = err.Error()
	}
	return newFailure(FailureInternal, stage, "", 0, false, detail, err)
}

// NewAttemptBudgetFailure — chốt an toàn: vòng gọi đã hết số lần cho phép.
func NewAttemptBudgetFailure(stage string, calls int) *AIFailure {
	return newFailure(FailureAttemptBudget, stage, "", 0, false,
		fmt.Sprintf("đã gọi %d lần mà đầu ra vẫn không hợp lệ", calls), nil)
}
