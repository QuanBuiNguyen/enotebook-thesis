package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"cohere-stt-backend/internal/models"
)

// W06 (phần còn lại) — khai báo NĂNG LỰC provider, gửi schema và ĐÚNG MỘT lượt
// sửa output. Mọi test ở đây đếm SỐ REQUEST THẬT tới mock server, nên chứng minh
// được: hợp lệ ngay ⇒ 1 lần gọi; sai một lần ⇒ đúng 2 lần gọi (có gửi kèm lỗi);
// sai tiếp ⇒ dừng ở 2 lần, không lặp vô hạn.

// stubAIProvider — mock endpoint OpenAI-compatible có đếm request.
type stubAIProvider struct {
	mu      sync.Mutex
	rawBody []string
	handler func(call int, w http.ResponseWriter, body string)
	srv     *httptest.Server
}

func newStubAIProvider(t *testing.T, handler func(call int, w http.ResponseWriter, body string)) *stubAIProvider {
	t.Helper()
	stub := &stubAIProvider{handler: handler}
	stub.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		stub.mu.Lock()
		call := len(stub.rawBody)
		stub.rawBody = append(stub.rawBody, string(body))
		stub.mu.Unlock()
		stub.handler(call, w, string(body))
	}))
	t.Cleanup(stub.srv.Close)
	return stub
}

func (s *stubAIProvider) calls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.rawBody)
}

func (s *stubAIProvider) body(i int) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i >= len(s.rawBody) {
		return ""
	}
	return s.rawBody[i]
}

// providerFor — provider trỏ tới mock; mặc định KHÔNG khai báo năng lực nào.
func providerFor(stub *stubAIProvider) *models.AIProviderConfig {
	return &models.AIProviderConfig{
		ID:        7,
		UserID:    1,
		Name:      "stub",
		BaseURL:   stub.srv.URL,
		APIKey:    "test-key",
		Model:     "stub-model",
		IsDefault: true,
		IsEnabled: true,
	}
}

func aiServiceFor(stub *stubAIProvider) *AIService {
	return &AIService{client: stub.srv.Client()}
}

func replyChatJSON(w http.ResponseWriter, content string) {
	w.Header().Set("Content-Type", "application/json")
	payload := map[string]any{
		"choices": []map[string]any{{"message": map[string]string{"role": "assistant", "content": content}}},
	}
	_ = json.NewEncoder(w).Encode(payload)
}

func replyChatError(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

// requireOverview — validator mẫu cho test: đòi đúng một trường JSON.
func requireOverview() func(string) error {
	return func(content string) error {
		if !strings.Contains(content, `"overview"`) {
			return InvalidOutputSchema("thiếu trường overview bắt buộc", nil)
		}
		return nil
	}
}

// requireJSONSummary — validator đầy đủ: phải CÓ JSON (malformed nếu không) và
// phải có trường bắt buộc (schema invalid nếu thiếu).
func requireJSONSummary() func(string) error {
	return func(content string) error {
		if _, ok := extractJSONObject(content); !ok {
			return MalformedOutput("không tìm thấy JSON trong phản hồi của AI", nil)
		}
		return requireOverview()(content)
	}
}

func validSummaryContent() string {
	return `{"overview":"Họp về kế hoạch","key_points":["điểm 1"],"decisions":[],"action_items":[],"citations":[]}`
}

// TestResolveCapabilities_KhaiBaoVaHaCap — năng lực chỉ được coi là có khi được
// khai báo; thiếu khai báo thì phải hạ cấp và GHI LẠI LÝ DO.
func TestResolveCapabilities_KhaiBaoVaHaCap(t *testing.T) {
	t.Run("chưa khai báo gì: prompt + tự kiểm tra JSON, có ghi lý do", func(t *testing.T) {
		provider := &models.AIProviderConfig{ID: 1, BaseURL: "http://127.0.0.1:8000/v1", Model: "enotebook-local"}
		decision := ResolveCapabilities(provider, CapabilityRequest{Structured: true})
		if decision.OutputMode != OutputModePromptJSON {
			t.Fatalf("OutputMode = %s, want %s", decision.OutputMode, OutputModePromptJSON)
		}
		if len(decision.Downgrades) != 1 || decision.Downgrades[0].Capability != CapJSONSchema {
			t.Fatalf("phải ghi lại đúng một lần hạ cấp structured: %+v", decision.Downgrades)
		}
		if !strings.Contains(decision.Downgrades[0].Reason, "không khai báo") {
			t.Fatalf("lý do hạ cấp không rõ: %q", decision.Downgrades[0].Reason)
		}
		if decision.Capabilities.Declared {
			t.Fatal("provider chưa khai báo gì thì Declared phải là false")
		}
		if !decision.Capabilities.Local {
			t.Fatal("127.0.0.1 phải được nhận diện là endpoint nội bộ")
		}
	})

	t.Run("khai báo json_schema: dùng schema, không hạ cấp", func(t *testing.T) {
		provider := &models.AIProviderConfig{ID: 2, BaseURL: "https://api.example.com/v1", Model: "m", SupportsJSONSchema: true}
		decision := ResolveCapabilities(provider, CapabilityRequest{Structured: true})
		if decision.OutputMode != OutputModeJSONSchema {
			t.Fatalf("OutputMode = %s, want %s", decision.OutputMode, OutputModeJSONSchema)
		}
		if len(decision.Downgrades) != 0 {
			t.Fatalf("không được hạ cấp: %+v", decision.Downgrades)
		}
		if !decision.Capabilities.Declared {
			t.Fatal("có khai báo thì Declared phải là true")
		}
	})

	t.Run("chỉ khai báo json_object: hạ một bậc, vẫn là structured", func(t *testing.T) {
		provider := &models.AIProviderConfig{ID: 3, BaseURL: "https://api.example.com/v1", Model: "m", SupportsJSONObject: true}
		decision := ResolveCapabilities(provider, CapabilityRequest{Structured: true})
		if decision.OutputMode != OutputModeJSONObject {
			t.Fatalf("OutputMode = %s, want %s", decision.OutputMode, OutputModeJSONObject)
		}
		if len(decision.Downgrades) != 1 {
			t.Fatalf("want 1 downgrade, got %+v", decision.Downgrades)
		}
	})

	t.Run("streaming và ảnh đều phải khai báo", func(t *testing.T) {
		provider := &models.AIProviderConfig{ID: 4, BaseURL: "http://127.0.0.1:8000/v1", Model: "enotebook-local"}
		decision := ResolveCapabilities(provider, CapabilityRequest{Streaming: true, Vision: true})
		if decision.Capabilities.Vision || decision.Capabilities.Streaming {
			t.Fatalf("không được tự nhận vision/streaming: %+v", decision.Capabilities)
		}
		if len(decision.Downgrades) != 2 {
			t.Fatalf("want 2 downgrade, got %+v", decision.Downgrades)
		}
	})

	t.Run("context: khai báo thì dùng, chưa khai báo thì mặc định 8192", func(t *testing.T) {
		declared := &models.AIProviderConfig{ContextTokens: 32768}
		if got := ProviderContextTokens(declared); got != 32768 {
			t.Fatalf("ContextTokens = %d, want 32768", got)
		}
		if got := ProviderContextTokens(&models.AIProviderConfig{}); got != defaultContextTokens {
			t.Fatalf("ContextTokens mặc định = %d, want %d", got, defaultContextTokens)
		}
		if got := ProviderContextTokens(nil); got != defaultContextTokens {
			t.Fatalf("provider nil: ContextTokens = %d, want %d", got, defaultContextTokens)
		}
	})
}

// TestEnsureVisionSupported_ChanDuongGuiAnh — model local text-only: đường gửi
// ảnh bị chặn tường minh, không bỏ ảnh rồi gọi "âm thầm".
func TestEnsureVisionSupported_ChanDuongGuiAnh(t *testing.T) {
	stub := newStubAIProvider(t, func(call int, w http.ResponseWriter, body string) {
		replyChatJSON(w, "không bao giờ được gọi")
	})
	provider := providerFor(stub)

	err := EnsureVisionSupported(provider)
	var failure *AIFailure
	if !errors.As(err, &failure) {
		t.Fatalf("want *AIFailure, got %v", err)
	}
	if failure.Kind != FailureCapability || failure.Action != ActionFailFast {
		t.Fatalf("got kind=%s action=%s", failure.Kind, failure.Action)
	}
	if !strings.Contains(err.Error(), "vision") {
		t.Fatalf("lỗi phải nêu rõ năng lực thiếu: %v", err)
	}

	err = EnsureStreamingSupported(provider)
	if !errors.As(err, &failure) || failure.Kind != FailureCapability {
		t.Fatalf("streaming chưa khai báo phải bị chặn: %v", err)
	}

	// Khai báo đã xác minh thì cho qua.
	provider.SupportsVision = true
	provider.SupportsStreaming = true
	if err := EnsureVisionSupported(provider); err != nil {
		t.Fatalf("đã khai báo vision thì không được lỗi: %v", err)
	}
	if err := EnsureStreamingSupported(provider); err != nil {
		t.Fatalf("đã khai báo streaming thì không được lỗi: %v", err)
	}
}

// TestMeetingSummarySchema_HopLeVaGuiNguyenVan — schema hợp lệ JSON và được gửi
// nguyên văn trong response_format khi provider khai báo hỗ trợ.
func TestMeetingSummarySchema_HopLeVaGuiNguyenVan(t *testing.T) {
	schema := MeetingSummarySchema()
	if !json.Valid([]byte(schema.JSON)) {
		t.Fatal("schema biên bản phải là JSON hợp lệ")
	}
	var parsed struct {
		Required []string `json:"required"`
	}
	if err := json.Unmarshal([]byte(schema.JSON), &parsed); err != nil {
		t.Fatalf("unmarshal schema: %v", err)
	}
	wantRequired := []string{"overview", "key_points", "decisions", "action_items", "citations"}
	for _, key := range wantRequired {
		if !strings.Contains(schema.JSON, `"`+key+`"`) {
			t.Fatalf("schema thiếu trường %q", key)
		}
	}

	raw := responseFormatFor(OutputModeJSONSchema, schema)
	if raw == nil {
		t.Fatal("mode json_schema phải tạo response_format")
	}
	var payload struct {
		Type       string `json:"type"`
		JSONSchema struct {
			Name   string          `json:"name"`
			Strict bool            `json:"strict"`
			Schema json.RawMessage `json:"schema"`
		} `json:"json_schema"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("unmarshal response_format: %v", err)
	}
	if payload.Type != "json_schema" || payload.JSONSchema.Name != "meeting_summary" || !payload.JSONSchema.Strict {
		t.Fatalf("response_format sai: %s", raw)
	}
	if !json.Valid(payload.JSONSchema.Schema) || string(payload.JSONSchema.Schema) != schema.JSON {
		t.Fatal("schema phải được gửi nguyên văn")
	}

	if got := string(responseFormatFor(OutputModeJSONObject, schema)); got != `{"type":"json_object"}` {
		t.Fatalf("mode json_object = %s", got)
	}
	if got := responseFormatFor(OutputModePromptJSON, schema); got != nil {
		t.Fatalf("mode prompt phải KHÔNG gửi response_format, got %s", got)
	}
}

// TestCallStructuredJSON_KhongGoiLaiKhiLanDauHopLe — hợp lệ ngay ⇒ đúng 1 request.
func TestCallStructuredJSON_KhongGoiLaiKhiLanDauHopLe(t *testing.T) {
	stub := newStubAIProvider(t, func(call int, w http.ResponseWriter, body string) {
		replyChatJSON(w, validSummaryContent())
	})
	result, err := aiServiceFor(stub).CallStructuredJSON(context.Background(), providerFor(stub), 1, StructuredRequest{
		Stage:        "tóm tắt cuộc họp",
		SystemPrompt: "system",
		UserPrompt:   "user",
		Schema:       MeetingSummarySchema(),
		Validate:     requireOverview(),
	})
	if err != nil {
		t.Fatalf("CallStructuredJSON: %v", err)
	}
	if stub.calls() != 1 {
		t.Fatalf("số request = %d, want 1 (không gọi lại khi lần đầu đã hợp lệ)", stub.calls())
	}
	if result.Attempts != 1 || result.Repairs != 0 {
		t.Fatalf("Attempts=%d Repairs=%d, want 1/0", result.Attempts, result.Repairs)
	}
	if result.Mode != OutputModePromptJSON {
		t.Fatalf("Mode = %s, want %s (provider chưa khai báo schema)", result.Mode, OutputModePromptJSON)
	}
	if !strings.Contains(result.Content, `"overview"`) {
		t.Fatalf("nội dung trả về sai: %q", result.Content)
	}
}

// TestCallStructuredJSON_DungMotLuotSua — sai lần đầu ⇒ đúng 2 lần gọi, lần hai
// có GỬI KÈM LỖI.
func TestCallStructuredJSON_DungMotLuotSua(t *testing.T) {
	stub := newStubAIProvider(t, func(call int, w http.ResponseWriter, body string) {
		if call == 0 {
			replyChatJSON(w, "Xin lỗi, tôi không thể tóm tắt cuộc họp này.") // không có JSON
			return
		}
		replyChatJSON(w, validSummaryContent())
	})

	result, err := aiServiceFor(stub).CallStructuredJSON(context.Background(), providerFor(stub), 1, StructuredRequest{
		Stage:        "tóm tắt cuộc họp",
		SystemPrompt: "system",
		UserPrompt:   "user",
		Schema:       MeetingSummarySchema(),
		Validate:     requireOverview(),
	})
	if err != nil {
		t.Fatalf("CallStructuredJSON: %v", err)
	}
	if stub.calls() != 2 {
		t.Fatalf("số request = %d, want 2 (một lượt sửa)", stub.calls())
	}
	if result.Attempts != 2 || result.Repairs != 1 {
		t.Fatalf("Attempts=%d Repairs=%d, want 2/1", result.Attempts, result.Repairs)
	}

	repairBody := stub.body(1)
	if !strings.Contains(repairBody, "KHÔNG hợp lệ") {
		t.Fatalf("lượt sửa phải nói rõ đầu ra không hợp lệ: %s", repairBody)
	}
	if !strings.Contains(repairBody, "thiếu trường overview bắt buộc") {
		t.Fatalf("lượt sửa phải gửi kèm nội dung lỗi: %s", repairBody)
	}
	var payload struct {
		Messages []chatMessage `json:"messages"`
	}
	if err := json.Unmarshal([]byte(repairBody), &payload); err != nil {
		t.Fatalf("đọc body lượt sửa: %v", err)
	}
	if len(payload.Messages) != 4 {
		t.Fatalf("lượt sửa cần 4 message (system, user, assistant, user kèm lỗi), got %d", len(payload.Messages))
	}
	if payload.Messages[2].Role != "assistant" || !strings.Contains(payload.Messages[2].Content, "không thể tóm tắt") {
		t.Fatalf("lượt sửa phải gửi lại đầu ra sai: %+v", payload.Messages[2])
	}
}

// TestCallStructuredJSON_DungSauMotLuotSua — sai cả lượt sửa ⇒ dừng ở 2 lần gọi
// và báo lỗi rõ ràng, KHÔNG lặp vô hạn.
func TestCallStructuredJSON_DungSauMotLuotSua(t *testing.T) {
	stub := newStubAIProvider(t, func(call int, w http.ResponseWriter, body string) {
		replyChatJSON(w, "vẫn không phải JSON")
	})

	_, err := aiServiceFor(stub).CallStructuredJSON(context.Background(), providerFor(stub), 1, StructuredRequest{
		Stage:        "tóm tắt cuộc họp",
		SystemPrompt: "system",
		UserPrompt:   "user",
		Schema:       MeetingSummarySchema(),
		Validate:     requireJSONSummary(),
	})
	if err == nil {
		t.Fatal("phải trả lỗi sau khi hết lượt sửa")
	}
	if stub.calls() != 2 {
		t.Fatalf("số request = %d, want 2 (không lặp vô hạn)", stub.calls())
	}
	var failure *AIFailure
	if !errors.As(err, &failure) {
		t.Fatalf("want *AIFailure, got %v", err)
	}
	if failure.Kind != FailureOutputMalformed {
		t.Fatalf("Kind = %s, want %s", failure.Kind, FailureOutputMalformed)
	}
	if failure.Action != ActionFailFast {
		t.Fatalf("Action = %s, want %s sau khi hết lượt sửa", failure.Action, ActionFailFast)
	}
	if !strings.Contains(err.Error(), "lượt sửa") {
		t.Fatalf("lỗi phải nói rõ đã dùng hết lượt sửa: %v", err)
	}
	if !strings.Contains(err.Error(), "[ai_output_malformed]") {
		t.Fatalf("lỗi phải có mã máy đọc được: %v", err)
	}
}

// TestCallStructuredJSON_SaiSchemaVanDuocSuaMotLuot — JSON đúng cú pháp nhưng
// thiếu nội dung ⇒ vẫn chỉ một lượt sửa.
func TestCallStructuredJSON_SaiSchemaVanDuocSuaMotLuot(t *testing.T) {
	stub := newStubAIProvider(t, func(call int, w http.ResponseWriter, body string) {
		if call == 0 {
			replyChatJSON(w, `{"key_points":["chỉ có mảng này"]}`)
			return
		}
		replyChatJSON(w, `{"overview":"đã sửa","key_points":[],"decisions":[],"action_items":[],"citations":[]}`)
	})

	result, err := aiServiceFor(stub).CallStructuredJSON(context.Background(), providerFor(stub), 1, StructuredRequest{
		Stage:        "tóm tắt cuộc họp",
		SystemPrompt: "system",
		UserPrompt:   "user",
		Schema:       MeetingSummarySchema(),
		Validate:     requireOverview(),
	})
	if err != nil {
		t.Fatalf("CallStructuredJSON: %v", err)
	}
	if stub.calls() != 2 {
		t.Fatalf("số request = %d, want 2", stub.calls())
	}
	if !strings.Contains(stub.body(1), "thiếu trường overview bắt buộc") {
		t.Fatalf("lượt sửa phải kèm lỗi schema: %s", stub.body(1))
	}
	if !strings.Contains(result.Content, "đã sửa") {
		t.Fatalf("Content = %q", result.Content)
	}
}

// TestCallStructuredJSON_KhongGuiTruongLa — provider chưa khai báo: KHÔNG được
// gửi response_format (gửi trường lạ chỉ tạo 400 khó hiểu).
func TestCallStructuredJSON_KhongGuiTruongLa(t *testing.T) {
	stub := newStubAIProvider(t, func(call int, w http.ResponseWriter, body string) {
		replyChatJSON(w, validSummaryContent())
	})
	if _, err := aiServiceFor(stub).CallStructuredJSON(context.Background(), providerFor(stub), 1, StructuredRequest{
		Stage:        "tóm tắt cuộc họp",
		SystemPrompt: "system",
		UserPrompt:   "user",
		Schema:       MeetingSummarySchema(),
		Validate:     requireOverview(),
	}); err != nil {
		t.Fatalf("CallStructuredJSON: %v", err)
	}
	if stub.calls() != 1 {
		t.Fatalf("số request = %d, want 1", stub.calls())
	}
	if strings.Contains(stub.body(0), "response_format") {
		t.Fatalf("provider chưa khai báo thì không được gửi response_format: %s", stub.body(0))
	}

	// Có khai báo thì gửi kèm schema và giữ đúng nội dung.
	declared := providerFor(stub)
	declared.SupportsJSONSchema = true
	result, err := aiServiceFor(stub).CallStructuredJSON(context.Background(), declared, 1, StructuredRequest{
		Stage:        "tóm tắt cuộc họp",
		SystemPrompt: "system",
		UserPrompt:   "user",
		Schema:       MeetingSummarySchema(),
		Validate:     requireOverview(),
	})
	if err != nil {
		t.Fatalf("CallStructuredJSON (khai báo schema): %v", err)
	}
	body := stub.body(1)
	if !strings.Contains(body, `"response_format":{"type":"json_schema"`) || !strings.Contains(body, `"strict":true`) {
		t.Fatalf("thiếu response_format json_schema: %s", body)
	}
	if !strings.Contains(body, `"segment_index"`) {
		t.Fatalf("schema phải được gửi nguyên văn: %s", body)
	}
	if result.Mode != OutputModeJSONSchema {
		t.Fatalf("Mode = %s, want %s", result.Mode, OutputModeJSONSchema)
	}
}

// TestCallStructuredJSON_HaCapBoSchemaKhiProviderTuChoi — 400 "không hỗ trợ
// response_format" ⇒ bỏ ép schema, gọi lại ĐÚNG MỘT lần ở bậc thấp hơn, vẫn tự
// kiểm tra JSON.
func TestCallStructuredJSON_HaCapBoSchemaKhiProviderTuChoi(t *testing.T) {
	stub := newStubAIProvider(t, func(call int, w http.ResponseWriter, body string) {
		if call == 0 {
			replyChatError(w, 400, `{"error":{"message":"response_format json_schema is not supported by this model"}}`)
			return
		}
		replyChatJSON(w, validSummaryContent())
	})

	provider := providerFor(stub)
	provider.SupportsJSONSchema = true

	result, err := aiServiceFor(stub).CallStructuredJSON(context.Background(), provider, 1, StructuredRequest{
		Stage:        "tóm tắt cuộc họp",
		SystemPrompt: "system",
		UserPrompt:   "user",
		Schema:       MeetingSummarySchema(),
		Validate:     requireOverview(),
	})
	if err != nil {
		t.Fatalf("CallStructuredJSON: %v", err)
	}
	if stub.calls() != 2 {
		t.Fatalf("số request = %d, want 2 (một lần hạ cấp)", stub.calls())
	}
	if !strings.Contains(stub.body(0), `"type":"json_schema"`) {
		t.Fatalf("lần đầu phải thử ép schema: %s", stub.body(0))
	}
	if strings.Contains(stub.body(1), "json_schema") {
		t.Fatalf("lần hai phải bỏ ép JSON schema: %s", stub.body(1))
	}
	if !strings.Contains(stub.body(1), `"response_format":{"type":"json_object"}`) {
		t.Fatalf("lần hai phải hạ xuống json_object: %s", stub.body(1))
	}
	if result.Mode != OutputModeJSONObject {
		t.Fatalf("Mode = %s, want %s", result.Mode, OutputModeJSONObject)
	}
	if len(result.Downgrades) != 1 {
		t.Fatalf("phải ghi lại lần hạ cấp: %+v", result.Downgrades)
	}
	if !strings.Contains(result.Downgrades[0].Reason, "hạ cấp") {
		t.Fatalf("lý do hạ cấp không rõ: %q", result.Downgrades[0].Reason)
	}
}

// TestCallStructuredJSON_KhongThuLaiVoIch — hai nhánh không được lặp HTTP:
// tràn ngữ cảnh (người gọi hạ cấp chia nhỏ) và lỗi 5xx (router giữ ngân sách thử lại).
func TestCallStructuredJSON_KhongThuLaiVoIch(t *testing.T) {
	t.Run("tràn ngữ cảnh: báo cho nơi gọi chia nhỏ", func(t *testing.T) {
		stub := newStubAIProvider(t, func(call int, w http.ResponseWriter, body string) {
			replyChatError(w, 400, `{"error":{"message":"This model's maximum context length is 8192 tokens"}}`)
		})
		_, err := aiServiceFor(stub).CallStructuredJSON(context.Background(), providerFor(stub), 1, StructuredRequest{
			Stage: "tóm tắt cuộc họp", SystemPrompt: "s", UserPrompt: "u",
			Schema: MeetingSummarySchema(), Validate: requireOverview(),
		})
		var failure *AIFailure
		if !errors.As(err, &failure) || failure.Action != ActionRechunk {
			t.Fatalf("want ActionRechunk, got %v", err)
		}
		if stub.calls() != 1 {
			t.Fatalf("số request = %d, want 1 (không thử lại vô ích)", stub.calls())
		}
	})

	t.Run("503: lỗi tạm thời nhưng router giữ ngân sách thử lại", func(t *testing.T) {
		stub := newStubAIProvider(t, func(call int, w http.ResponseWriter, body string) {
			replyChatError(w, 503, "service unavailable")
		})
		_, err := aiServiceFor(stub).CallStructuredJSON(context.Background(), providerFor(stub), 1, StructuredRequest{
			Stage: "tóm tắt cuộc họp", SystemPrompt: "s", UserPrompt: "u",
			Schema: MeetingSummarySchema(), Validate: requireOverview(),
		})
		var failure *AIFailure
		if !errors.As(err, &failure) {
			t.Fatalf("want *AIFailure, got %v", err)
		}
		if !failure.Retryable || failure.Action != ActionRetry {
			t.Fatalf("want retryable + ActionRetry, got %+v", failure)
		}
		if stub.calls() != 1 {
			t.Fatalf("số request = %d, want 1 (không nhân đôi ngân sách của router)", stub.calls())
		}
	})
}

// TestCallStructuredJSON_401DungNgayVaKhongLoKey — lỗi cấu hình: dừng ở lần gọi
// đầu, không sửa output, không lộ key trong thông điệp lỗi.
func TestCallStructuredJSON_401DungNgayVaKhongLoKey(t *testing.T) {
	stub := newStubAIProvider(t, func(call int, w http.ResponseWriter, body string) {
		replyChatError(w, 401, `{"error":{"message":"Incorrect API key provided: api_key=leaked-secret-9876"}}`)
	})
	provider := providerFor(stub)

	_, err := aiServiceFor(stub).CallStructuredJSON(context.Background(), provider, 1, StructuredRequest{
		Stage: "tóm tắt cuộc họp", SystemPrompt: "s", UserPrompt: "u",
		Schema: MeetingSummarySchema(), Validate: requireOverview(),
	})
	var failure *AIFailure
	if !errors.As(err, &failure) {
		t.Fatalf("want *AIFailure, got %v", err)
	}
	if failure.Kind != FailureAuth || failure.Action != ActionFailFast || failure.Retryable {
		t.Fatalf("want auth/fail_fast/không thử lại, got %+v", failure)
	}
	if stub.calls() != 1 {
		t.Fatalf("số request = %d, want 1 (không xoay key, không thử lại)", stub.calls())
	}
	text := err.Error()
	if strings.Contains(text, "leaked-secret-9876") {
		t.Fatalf("lỗi để lộ key: %s", text)
	}
	if strings.Contains(text, provider.APIKey) {
		t.Fatalf("lỗi để lộ API key của provider: %s", text)
	}
	if !strings.Contains(text, "API key") {
		t.Fatalf("lỗi phải hướng dẫn kiểm tra key: %s", text)
	}
}

// TestCallStructuredJSON_ProviderChuaCauHinh — không có request nào được gửi khi
// provider thiếu cấu hình.
func TestCallStructuredJSON_ProviderChuaCauHinh(t *testing.T) {
	stub := newStubAIProvider(t, func(call int, w http.ResponseWriter, body string) {
		replyChatJSON(w, validSummaryContent())
	})
	provider := providerFor(stub)
	provider.APIKey = ""

	_, err := aiServiceFor(stub).CallStructuredJSON(context.Background(), provider, 1, StructuredRequest{
		Stage: "tóm tắt cuộc họp", SystemPrompt: "s", UserPrompt: "u",
		Schema: MeetingSummarySchema(), Validate: requireOverview(),
	})
	var failure *AIFailure
	if !errors.As(err, &failure) || failure.Kind != FailureConfig {
		t.Fatalf("want FailureConfig, got %v", err)
	}
	if stub.calls() != 0 {
		t.Fatalf("số request = %d, want 0", stub.calls())
	}

	if _, err := aiServiceFor(stub).CallStructuredJSON(context.Background(), provider, 1, StructuredRequest{
		Stage: "tóm tắt cuộc họp", SystemPrompt: "s", UserPrompt: "u", Schema: MeetingSummarySchema(),
	}); err == nil {
		t.Fatal("thiếu Validate phải bị từ chối")
	}
}

// TestSummarizeMeeting_HaCapChiaNhoKhiTranNguCanh — đầu-cuối: provider báo tràn
// ngữ cảnh cho cả transcript ⇒ tự hạ cấp sang tóm tắt từng phần rồi gộp, thay vì
// trả lỗi cho người dùng.
func TestSummarizeMeeting_HaCapChiaNhoKhiTranNguCanh(t *testing.T) {
	const (
		firstMarker = "MỞ ĐẦU cuộc họp về kế hoạch quý"
		lastMarker  = "KẾT THÚC cuộc họp và thống nhất hành động"
	)

	// Câu có TỪ DÀI để ước lượng token theo ký tự là trội (giống văn bản thật),
	// nhờ vậy transcript vừa một request trước khi bị provider từ chối.
	lines := []string{firstMarker + " và phân bổ ngân sách."}
	for i := 1; i < 130; i++ {
		lines = append(lines, fmt.Sprintf("phương án triển khai nghiệm thu giai đoạn tiếp theo (%d).", i))
	}
	lines = append(lines, lastMarker+" tiếp theo.")
	transcript := strings.Join(lines, "\n")

	stub := newStubAIProvider(t, func(call int, w http.ResponseWriter, body string) {
		if strings.Contains(body, firstMarker) && strings.Contains(body, lastMarker) {
			// Yêu cầu một phát cho cả transcript: model thật báo tràn context.
			replyChatError(w, 400, `{"error":{"message":"This model's maximum context length is 8192 tokens. However, you requested 12000 tokens"}}`)
			return
		}
		// Từng PHẦN: mỗi phần trả JSON có cấu trúc riêng; hợp nhất do phía Go làm (tất định).
		replyChatRaw(w, `{"overview":"Phần này bàn về tiến độ và nhân sự.","key_points":["tiến độ được rà soát"],"decisions":[],"action_items":[],"citations":[]}`, "stop")
	})

	// Provider thật trong DB (summarizeMeetingWith lấy provider mặc định của user).
	db := setupAIServiceTestDB(t)
	providers := NewAIProviderService(db, "", "", "")
	if err := providers.db.Create(&models.AIProviderConfig{
		UserID: 1, Name: "stub", BaseURL: stub.srv.URL, APIKey: "test-key",
		Model: "stub-model", IsDefault: true, IsEnabled: true,
	}).Error; err != nil {
		t.Fatalf("tạo provider: %v", err)
	}
	ai := NewAIService(providers)
	ai.client = stub.srv.Client()

	var logBuf strings.Builder
	previousWriter := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(previousWriter)

	summary, err := ai.SummarizeMeeting(context.Background(), 1, "Họp tuần", transcript)
	if err != nil {
		t.Fatalf("SummarizeMeeting: %v (log: %s)", err, logBuf.String())
	}
	if summary == nil || strings.TrimSpace(summary.Overview) == "" {
		t.Fatalf("tràn ngữ cảnh KHÔNG được làm mất biên bản (phải chia phần rồi tóm tắt), nhận %+v", summary)
	}
	if len(summary.KeyPoints) == 0 {
		t.Fatalf("biên bản phải có điểm chính từ các phần, nhận %+v", summary)
	}

	if stub.calls() < 2 {
		t.Fatalf("số request = %d, want >= 2 (một phát ⇒ tràn ngữ cảnh ⇒ chia phần)", stub.calls())
	}
	// KHÔNG lần nào gửi cả transcript: biết chắc vượt trần đầu ra thì chia phần NGAY, thay vì gửi
	// một phát rồi hỏng (đo 2026-10-05: gửi cả transcript ⇒ JSON bị cắt ⇒ mất cả biên bản).
	fullRequests := 0
	for i := 0; i < stub.calls(); i++ {
		body := stub.body(i)
		if strings.Contains(body, firstMarker) && strings.Contains(body, lastMarker) {
			fullRequests++
		}
	}
	if fullRequests != 0 {
		t.Fatalf("số request chứa CẢ transcript = %d, want 0 (phải chia phần ngay từ đầu)", fullRequests)
	}
	if strings.Contains(logBuf.String(), "Hạ cấp tóm tắt sang từng phần") {
		t.Fatalf("không đi đường hạ cấp khi đã biết transcript quá dài: %s", logBuf.String())
	}
}

// Nhánh hạ cấp còn lại: transcript NGẮN vẫn có thể bị provider từ chối vì tràn ngữ cảnh (provider
// khai báo ngữ cảnh nhỏ, hoặc ước lượng của ta lạc hậu so với ngữ cảnh thật). Khi đó phải chia
// phần rồi VẪN ra biên bản — không trả lỗi cho người dùng.
func TestSummarizeMeeting_HaCapChiaNhoKhiProviderBaoTranNguCanh(t *testing.T) {
	const dau = "MỞ ĐẦU cuộc họp ngắn"
	transcript := dau + " và chốt kế hoạch tuần.\nDòng hai của bản ghi.\nDòng ba của bản ghi."

	stub := newStubAIProvider(t, func(call int, w http.ResponseWriter, body string) {
		if call == 0 {
			// Phát đầu (cả transcript): model thật báo tràn ngữ cảnh.
			replyChatError(w, 400, `{"error":{"message":"This model's maximum context length is 8192 tokens. However, you requested 12000 tokens"}}`)
			return
		}
		replyChatRaw(w, `{"overview":"Nội dung đã tóm tắt.","key_points":["chốt kế hoạch tuần"],"decisions":[],"action_items":[],"citations":[]}`, "stop")
	})

	db := setupAIServiceTestDB(t)
	providers := NewAIProviderService(db, "", "", "")
	if err := providers.db.Create(&models.AIProviderConfig{
		UserID: 1, Name: "stub", BaseURL: stub.srv.URL, APIKey: "khoa-gia",
		Model: "stub-model", IsDefault: true, IsEnabled: true,
	}).Error; err != nil {
		t.Fatalf("tạo provider: %v", err)
	}
	ai := NewAIService(providers)
	ai.client = stub.srv.Client()

	var logBuf strings.Builder
	previousWriter := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(previousWriter)

	summary, err := ai.SummarizeMeeting(context.Background(), 1, "Họp ngắn", transcript)
	if err != nil {
		t.Fatalf("tràn ngữ cảnh không được làm mất biên bản: %v (log: %s)", err, logBuf.String())
	}
	if summary == nil || strings.TrimSpace(summary.Overview) == "" {
		t.Fatalf("summary = %+v", summary)
	}
	if !strings.Contains(logBuf.String(), "Hạ cấp tóm tắt sang từng phần") {
		t.Fatalf("phải ghi log hạ cấp để người vận hành tra được: %s", logBuf.String())
	}
	if stub.calls() < 2 {
		t.Fatalf("số request = %d, want >= 2 (một phát ⇒ tràn ⇒ chia phần)", stub.calls())
	}
}
