package services

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"testing"
)

// W06 (phần còn lại) — MA TRẬN LỖI provider → hành vi (thử lại / hạ cấp / báo
// lỗi ngay). Mỗi loại lỗi phải có đúng một hành vi, một mã lỗi máy đọc được và
// một hướng dẫn; không loại lỗi nào được rơi vào nhánh mơ hồ.

// allFailureKinds — danh sách ĐẦY ĐỦ các loại lỗi đã khai báo. Test đầy đủ bên
// dưới sẽ đỏ nếu ai thêm loại mới mà quên thêm dòng vào ma trận.
var allFailureKinds = []AIFailureKind{
	FailureAuth,
	FailureBadRequest,
	FailureModelMissing,
	FailureConfig,
	FailureInternal,
	FailureSchemaUnsupported,
	FailureContextOverflow,
	FailureCapability,
	FailureRateLimited,
	FailureServer,
	FailureTimeout,
	FailureNetwork,
	FailureCanceled,
	FailureOutputMalformed,
	FailureOutputInvalid,
	FailureAttemptBudget,
}

func TestFailureMatrix_EveryKindHasRule(t *testing.T) {
	matrix := ProviderFailureMatrix()
	seen := map[AIFailureKind]int{}
	for _, rule := range matrix {
		seen[rule.Kind]++
		if rule.Code == "" {
			t.Errorf("%s: thiếu mã lỗi máy đọc được", rule.Kind)
		}
		if rule.Hint == "" {
			t.Errorf("%s: thiếu hướng dẫn xử lý", rule.Kind)
		}
		switch rule.Action {
		case ActionRetry, ActionDropSchema, ActionRechunk, ActionRepairOnce, ActionFailFast:
		default:
			t.Errorf("%s: hành vi không hợp lệ %q", rule.Kind, rule.Action)
		}
	}
	for _, kind := range allFailureKinds {
		if seen[kind] != 1 {
			t.Errorf("loại lỗi %s xuất hiện %d lần trong ma trận, muốn đúng 1", kind, seen[kind])
		}
		if failureRuleFor(kind).Code == "" {
			t.Errorf("loại lỗi %s không tra được trong ma trận", kind)
		}
	}
	// Loại lỗi không có trong ma trận thì dùng nhánh nội bộ, không im lặng.
	if got := failureRuleFor(AIFailureKind("khong_ton_tai")); got.Kind != FailureInternal {
		t.Errorf("loại lỗi lạ phải rơi về %s, got %s", FailureInternal, got.Kind)
	}
}

// TestClassifyHTTPFailure_StatusBranches — từng nhánh mã HTTP.
func TestClassifyHTTPFailure_StatusBranches(t *testing.T) {
	cases := []struct {
		name        string
		status      int
		body        string
		wantKind    AIFailureKind
		wantAction  AIFailureAction
		wantRetry   bool
		hintKeyword string
	}{
		{"400 cấu hình/payload sai", 400, `{"error":{"message":"invalid request: unknown model"}}`, FailureBadRequest, ActionFailFast, false, "kiểm tra model"},
		{"401 sai key", 401, `{"error":{"message":"Incorrect API key provided"}}`, FailureAuth, ActionFailFast, false, "API key"},
		{"403 thiếu quyền", 403, `{"error":{"message":"permission denied"}}`, FailureAuth, ActionFailFast, false, "quyền"},
		{"404 sai model/endpoint", 404, `{"error":{"message":"model not found"}}`, FailureModelMissing, ActionFailFast, false, "model"},
		{"408 hết thời gian chờ", 408, "request timeout", FailureTimeout, ActionRetry, true, "thời gian"},
		{"409 xung đột", 409, "conflict", FailureBadRequest, ActionFailFast, false, ""},
		{"413 payload quá lớn", 413, "request entity too large", FailureContextOverflow, ActionRechunk, false, "chia nhỏ"},
		{"418 mã lạ: không đoán", 418, "teapot", FailureBadRequest, ActionFailFast, false, ""},
		{"422 không đọc được", 422, `{"detail":"unprocessable entity"}}`, FailureBadRequest, ActionFailFast, false, ""},
		{"425 quá sớm", 425, "too early", FailureTimeout, ActionRetry, true, ""},
		{"429 hạn mức", 429, `{"error":{"message":"rate limit reached"}}`, FailureRateLimited, ActionRetry, true, "Retry-After"},
		{"500 lỗi nội bộ provider", 500, "internal error", FailureServer, ActionRetry, true, "endpoint khác"},
		{"502 bad gateway", 502, "bad gateway", FailureServer, ActionRetry, true, ""},
		{"503 quá tải", 503, "service unavailable", FailureServer, ActionRetry, true, ""},
		{"504 gateway timeout", 504, "gateway timeout", FailureServer, ActionRetry, true, ""},
		{"507 hết dung lượng", 507, "insufficient storage", FailureServer, ActionRetry, true, ""},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := ClassifyHTTPFailure("tóm tắt cuộc họp", "stub (127.0.0.1:1, id=3)", c.status, c.body)
			if got.Kind != c.wantKind {
				t.Errorf("Kind = %s, want %s", got.Kind, c.wantKind)
			}
			if got.Action != c.wantAction {
				t.Errorf("Action = %s, want %s", got.Action, c.wantAction)
			}
			if got.Retryable != c.wantRetry {
				t.Errorf("Retryable = %v, want %v", got.Retryable, c.wantRetry)
			}
			// Nhất quán với AI router (W07): cờ thử lại phải khớp danh sách của router.
			if got.Retryable != isRetriableStatus(c.status) {
				t.Errorf("Retryable=%v nhưng isRetriableStatus(%d)=%v — hai tầng bất đồng",
					got.Retryable, c.status, isRetriableStatus(c.status))
			}
			if got.Action == ActionRetry && !got.Retryable {
				t.Errorf("không được trả ActionRetry khi Retryable=false")
			}
			if c.hintKeyword != "" && !strings.Contains(got.Error(), c.hintKeyword) {
				t.Errorf("lỗi thiếu hướng dẫn %q: %s", c.hintKeyword, got.Error())
			}
			if !strings.Contains(got.Error(), "["+got.Code()+"]") {
				t.Errorf("lỗi thiếu mã máy đọc được: %s", got.Error())
			}
		})
	}
}

// TestClassifyHTTPFailure_SelectiveRetryConsistency — với MỌI mã 400..511, cờ
// thử lại của taxonomy phải bằng đúng quyết định của router.
func TestClassifyHTTPFailure_SelectiveRetryConsistency(t *testing.T) {
	for status := 400; status <= 511; status++ {
		got := ClassifyHTTPFailure("stage", "p", status, "lỗi trung tính không có dấu hiệu đặc biệt")
		if got.Retryable != isRetriableStatus(status) {
			t.Fatalf("HTTP %d: Retryable=%v, isRetriableStatus=%v", status, got.Retryable, isRetriableStatus(status))
		}
		if got.Retryable && got.Action != ActionRetry {
			t.Fatalf("HTTP %d: lỗi tạm thời nhưng hành vi = %s", status, got.Action)
		}
		if !got.Retryable && got.Action == ActionRetry {
			t.Fatalf("HTTP %d: hành vi thử lại trong khi không thử lại được", status)
		}
	}
}

// TestClassifyHTTPFailure_ContextOverflow — nhánh HẠ CẤP chia nhỏ.
func TestClassifyHTTPFailure_ContextOverflow(t *testing.T) {
	bodies := []string{
		`{"error":{"message":"This model's maximum context length is 8192 tokens. However, you requested 9500 tokens"}}`,
		`{"error":{"code":"context_length_exceeded","message":"reduce the length of the messages"}}`,
		`{"error":"prompt is too long: 9000 tokens > 8192 maximum"}`,
		`{"error":"input is too long for this model"}`,
		`{"error":"nội dung quá dài so với ngữ cảnh của model"}`,
	}
	for i, body := range bodies {
		got := ClassifyHTTPFailure("tóm tắt cuộc họp", "p", 400, body)
		if got.Kind != FailureContextOverflow {
			t.Fatalf("body %d: Kind = %s, want %s", i, got.Kind, FailureContextOverflow)
		}
		if got.Action != ActionRechunk {
			t.Fatalf("body %d: Action = %s, want %s", i, got.Action, ActionRechunk)
		}
		if got.Retryable {
			t.Fatalf("body %d: tràn ngữ cảnh không phải lỗi tạm thời", i)
		}
		if !strings.Contains(got.Error(), "chia nhỏ") {
			t.Fatalf("body %d: thiếu hướng dẫn chia nhỏ: %s", i, got.Error())
		}
	}
}

// TestClassifyHTTPFailure_SchemaRejected — nhánh HẠ CẤP bỏ ép schema.
func TestClassifyHTTPFailure_SchemaRejected(t *testing.T) {
	bodies := []string{
		`{"error":{"message":"response_format json_schema is not supported by this model"}}`,
		`{"error":{"message":"Unknown field response_format"}}`,
		`{"error":{"message":"guided decoding is not enabled for this endpoint"}}`,
		`{"error":{"message":"structured output is unavailable"}}`,
	}
	for i, body := range bodies {
		got := ClassifyHTTPFailure("tóm tắt cuộc họp", "p", 400, body)
		if got.Kind != FailureSchemaUnsupported {
			t.Fatalf("body %d: Kind = %s, want %s", i, got.Kind, FailureSchemaUnsupported)
		}
		if got.Action != ActionDropSchema {
			t.Fatalf("body %d: Action = %s, want %s", i, got.Action, ActionDropSchema)
		}
	}

	// Tràn ngữ cảnh được ưu tiên hơn dấu hiệu schema: gửi ít nội dung hơn mới là
	// việc đúng, bỏ schema không giải quyết được.
	mixed := `{"error":{"message":"maximum context length exceeded; response_format also ignored"}}`
	if got := ClassifyHTTPFailure("stage", "p", 400, mixed); got.Kind != FailureContextOverflow {
		t.Fatalf("body trộn: Kind = %s, want %s (tràn ngữ cảnh ưu tiên)", got.Kind, FailureContextOverflow)
	}
}

// TestClassifyTransportFailure_Branches — timeout / mạng / hủy.
func TestClassifyTransportFailure_Branches(t *testing.T) {
	t.Run("Hủy theo yêu cầu: không thử lại", func(t *testing.T) {
		got := ClassifyTransportFailure("stage", "p", fmt.Errorf("gọi provider: %w", context.Canceled))
		if got.Kind != FailureCanceled || got.Action != ActionFailFast || got.Retryable {
			t.Fatalf("got %+v", got)
		}
	})

	t.Run("Quá hạn: thử lại", func(t *testing.T) {
		got := ClassifyTransportFailure("stage", "p", fmt.Errorf("gọi provider: %w", context.DeadlineExceeded))
		if got.Kind != FailureTimeout || got.Action != ActionRetry || !got.Retryable {
			t.Fatalf("got %+v", got)
		}
	})

	t.Run("Bọc trong url.Error vẫn nhận ra", func(t *testing.T) {
		wrapped := &url.Error{Op: "Post", URL: "http://local:8000/v1/chat/completions", Err: context.DeadlineExceeded}
		got := ClassifyTransportFailure("stage", "p", wrapped)
		if got.Kind != FailureTimeout {
			t.Fatalf("Kind = %s, want %s", got.Kind, FailureTimeout)
		}
		if !errors.Is(got, context.DeadlineExceeded) {
			t.Fatal("lỗi gốc phải còn unwrap được")
		}
	})

	t.Run("net timeout", func(t *testing.T) {
		got := ClassifyTransportFailure("stage", "p", &net.DNSError{Err: "i/o timeout", IsTimeout: true})
		if got.Kind != FailureTimeout || got.Action != ActionRetry {
			t.Fatalf("got %+v", got)
		}
	})

	t.Run("Lỗi mạng thường: thử lại, không lộ key", func(t *testing.T) {
		got := ClassifyTransportFailure("stage", "p", errors.New("dial tcp 10.0.0.5:8000: connect: connection refused (Authorization: Bearer sk-live-abcdef123456)"))
		if got.Kind != FailureNetwork {
			t.Fatalf("Kind = %s, want %s", got.Kind, FailureNetwork)
		}
		if got.Retryable != isRetriableTransportError(context.DeadlineExceeded) {
			t.Fatal("cờ thử lại phải khớp isRetriableTransportError của router")
		}
		if strings.Contains(got.Error(), "sk-live-abcdef123456") {
			t.Fatalf("lỗi để lộ credential: %s", got.Error())
		}
	})

	t.Run("err nil", func(t *testing.T) {
		got := ClassifyTransportFailure("stage", "p", nil)
		if got.Kind != FailureInternal || got.Action != ActionFailFast {
			t.Fatalf("got %+v", got)
		}
	})
}

// TestClassifyOutputFailure_Branches — đầu ra của model.
func TestClassifyOutputFailure_Branches(t *testing.T) {
	t.Run("JSON hỏng: một lượt sửa", func(t *testing.T) {
		got := ClassifyOutputFailure("tóm tắt cuộc họp", MalformedOutput("không tìm thấy JSON trong phản hồi của AI", nil))
		if got.Kind != FailureOutputMalformed || got.Action != ActionRepairOnce {
			t.Fatalf("got %+v", got)
		}
		if got.Retryable {
			t.Fatalf("lỗi đầu ra không được coi là lỗi mạng: %+v", got)
		}
		if !strings.Contains(got.Error(), "một lượt sửa") {
			t.Fatalf("thiếu hướng dẫn về lượt sửa: %s", got.Error())
		}
	})

	t.Run("Sai schema: một lượt sửa", func(t *testing.T) {
		got := ClassifyOutputFailure("tóm tắt cuộc họp", InvalidOutputSchema("JSON đúng cú pháp nhưng thiếu nội dung", nil))
		if got.Kind != FailureOutputInvalid || got.Action != ActionRepairOnce {
			t.Fatalf("got %+v", got)
		}
	})

	t.Run("Lỗi không phân loại: mặc định sai schema", func(t *testing.T) {
		got := ClassifyOutputFailure("stage", errors.New("lỗi lạ"))
		if got.Kind != FailureOutputInvalid {
			t.Fatalf("Kind = %s, want %s", got.Kind, FailureOutputInvalid)
		}
	})

	t.Run("err nil vẫn có mô tả", func(t *testing.T) {
		got := ClassifyOutputFailure("stage", nil)
		if got.Detail == "" {
			t.Fatal("thiếu mô tả lỗi đầu ra")
		}
	})
}

// TestClassifyEmptyResponse — provider trả 200 nhưng rỗng.
func TestClassifyEmptyResponse(t *testing.T) {
	got := ClassifyEmptyResponse("tóm tắt cuộc họp", "stub (local, id=1)", errors.New("AI provider trả response rỗng"))
	if got.Kind != FailureOutputMalformed || got.Action != ActionRepairOnce {
		t.Fatalf("got %+v", got)
	}
	if got.StatusCode != 0 {
		t.Fatalf("response rỗng không có mã HTTP: %+v", got)
	}
}

// TestNewFailure_branches — các hàm dựng lỗi cho nhánh cấu hình/năng lực/ngân sách.
func TestNewFailure_branches(t *testing.T) {
	config := NewConfigFailure("tóm tắt", "p")
	if config.Kind != FailureConfig || config.Action != ActionFailFast {
		t.Fatalf("config: %+v", config)
	}

	capability := NewCapabilityFailure("gọi AI có ảnh", string(CapVision), "p")
	if capability.Kind != FailureCapability || capability.Action != ActionFailFast {
		t.Fatalf("capability: %+v", capability)
	}
	if !strings.Contains(capability.Error(), "vision") {
		t.Fatalf("thiếu tên năng lực: %s", capability.Error())
	}

	budget := NewAttemptBudgetFailure("tóm tắt", 4)
	if budget.Kind != FailureAttemptBudget || budget.Action != ActionFailFast {
		t.Fatalf("budget: %+v", budget)
	}
	if !strings.Contains(budget.Error(), "4 lần") {
		t.Fatalf("thiếu số lần đã gọi: %s", budget.Error())
	}

	internal := NewInternalFailure("stage", errors.New("json: unsupported value"))
	if internal.Kind != FailureInternal || !strings.Contains(internal.Error(), "ai_internal_error") {
		t.Fatalf("internal: %s", internal.Error())
	}
}

// TestSanitizeProviderDetail_HidesCredentials — chi tiết lỗi đi vào log/lỗi
// người dùng không được chứa key.
func TestSanitizeProviderDetail_HidesCredentials(t *testing.T) {
	cases := []struct {
		detail  string
		secrets []string
	}{
		{`{"error":"Authorization: Bearer sk-live-abcdef123456 is invalid"}`, []string{"sk-live-abcdef123456", "abcdef123456"}},
		{`{"error":"invalid api_key=klm1234567890"}`, []string{"klm1234567890"}},
		{`{"error":"wrong \"api-key\": \"zzz9988776655\""}`, []string{"zzz9988776655"}},
		{`{"error":"X-API-KEY: topsecretvalue"}`, []string{"topsecretvalue"}},
	}
	for i, c := range cases {
		got := SanitizeProviderDetail(c.detail)
		for _, secret := range c.secrets {
			if strings.Contains(got, secret) {
				t.Fatalf("case %d: còn lộ %q trong %q", i, secret, got)
			}
		}
	}

	long := SanitizeProviderDetail(strings.Repeat("x", 900))
	// limitRunes cắt còn 300 runes rồi thêm dấu "..." (3 ký tự).
	if runes := len([]rune(long)); runes > 303 {
		t.Fatalf("chi tiết lỗi phải bị cắt ngắn: %d runes", runes)
	}
	if SanitizeProviderDetail("ngắn") != "ngắn" {
		t.Fatal("chi tiết ngắn phải giữ nguyên")
	}
}

// TestAIFailure_RetryableRendering — lỗi tạm thời phải nói rõ là có thể thử lại.
func TestAIFailure_RetryableRendering(t *testing.T) {
	retryable := ClassifyHTTPFailure("stage", "p", 503, "service unavailable")
	if !strings.Contains(retryable.Error(), "có thể thử lại") {
		t.Fatalf("thiếu ghi chú thử lại: %s", retryable.Error())
	}
	permanent := ClassifyHTTPFailure("stage", "p", 401, "unauthorized")
	if strings.Contains(permanent.Error(), "có thể thử lại") {
		t.Fatalf("lỗi cấu hình không được gợi ý thử lại: %s", permanent.Error())
	}
	var nilFailure *AIFailure
	if nilFailure.Error() == "" || nilFailure.Code() == "" {
		t.Fatal("AIFailure nil phải trả mã/mô tả an toàn")
	}
}
