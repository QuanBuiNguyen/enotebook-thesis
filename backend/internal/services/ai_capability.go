package services

import (
	"bytes"
	"cohere-stt-backend/internal/models"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// W06 (phần còn lại) — KHAI BÁO NĂNG LỰC provider, SCHEMA đầu ra và ĐÚNG MỘT
// lượt tự sửa output.
//
// Nguyên tắc:
//   - Năng lực của provider chỉ được COI LÀ CÓ khi đã được khai báo tường minh
//     (và theo kế hoạch W06 là phải được xác minh bằng nút kiểm tra kết nối).
//     Không suy ra năng lực từ tên model; model local là text-only nên đường gửi
//     ảnh KHÔNG mặc định được hỗ trợ.
//   - Nơi provider không hỗ trợ thì phải HẠ CẤP CÓ KIỂM SOÁT và ghi lại lý do
//     (không âm thầm gửi trường lạ khiến provider trả 400, cũng không âm thầm bỏ
//     yêu cầu của người dùng).
//   - Yêu cầu đầu ra: có schema thì gửi schema; sau khi gọi LUÔN tự kiểm tra lại
//     ở phía ta. Sai thì cho ĐÚNG MỘT lượt sửa (gửi kèm lỗi); quá một lượt thì
//     trả lỗi rõ ràng. Không lặp vô hạn.

// AICapability — một năng lực có thể có của provider.
type AICapability string

const (
	// CapJSONSchema — ép đầu ra theo JSON Schema (response_format json_schema).
	CapJSONSchema AICapability = "json_schema"
	// CapJSONMode — ép đầu ra là JSON hợp lệ nhưng không ràng buộc schema.
	CapJSONMode AICapability = "json_object"
	// CapStreaming — trả kết quả theo kiểu streaming.
	CapStreaming AICapability = "streaming"
	// CapVision — nhận ảnh (modality). Model local text-only không có năng lực này.
	CapVision AICapability = "vision"
)

// OutputMode — mức ép cấu trúc đầu ra thực sự dùng cho một lời gọi.
type OutputMode string

const (
	// OutputModeJSONSchema — gửi kèm JSON Schema, provider tự ép.
	OutputModeJSONSchema OutputMode = "json_schema"
	// OutputModeJSONObject — chỉ ép "là JSON hợp lệ".
	OutputModeJSONObject OutputMode = "json_object"
	// OutputModePromptJSON — không ép được ở provider: prompt + tự kiểm tra JSON.
	OutputModePromptJSON OutputMode = "prompt_json"
)

const (
	// maxOutputRepairs — ĐÚNG MỘT lượt sửa đầu ra, kể cả khi model còn sai.
	maxOutputRepairs = 1
	// maxSchemaDowngrades — số bậc hạ cấp tối đa khi provider từ chối ép schema
	// (json_schema → json_object → prompt_json).
	maxSchemaDowngrades = 2
	// maxStructuredCalls — chốt an toàn tuyệt đối cho một lời gọi có kiểm tra
	// đầu ra: 1 lần đầu + 2 bậc hạ cấp + 1 lượt sửa. Vượt con số này là lỗi logic,
	// không được phép lặp tiếp.
	maxStructuredCalls = 4
)

// CapabilityRequest — năng lực mà nơi gọi CẦN cho lời gọi này.
type CapabilityRequest struct {
	Structured bool
	Streaming  bool
	Vision     bool
}

// ProviderCapabilities — năng lực hiệu lực của một provider cho một lời gọi.
type ProviderCapabilities struct {
	ProviderID    uint
	Model         string
	ContextTokens int
	JSONSchema    bool
	JSONMode      bool
	Streaming     bool
	Vision        bool
	// Local — endpoint nội bộ (loopback/dải IP riêng/…), theo nhận diện của W07.
	Local bool
	// Declared — có khai báo tường minh (không phải giá trị mặc định).
	Declared bool
}

// Downgrade — một lần hạ cấp có kiểm soát, kèm lý do để hiển thị/ghi log.
type Downgrade struct {
	Capability AICapability
	Reason     string
}

// CapabilityDecision — kết quả giải năng lực cho một lời gọi.
type CapabilityDecision struct {
	Capabilities ProviderCapabilities
	OutputMode   OutputMode
	Downgrades   []Downgrade
}

// providerConfigured — cấu hình tối thiểu để gọi được provider.
func providerConfigured(provider *models.AIProviderConfig) bool {
	if provider == nil {
		return false
	}
	return strings.TrimSpace(provider.BaseURL) != "" &&
		strings.TrimSpace(provider.APIKey) != "" &&
		strings.TrimSpace(provider.APIKey) != "ogw_live_your_key_here" &&
		strings.TrimSpace(provider.Model) != ""
}

// ProviderContextTokens — context của provider; chưa khai báo thì lấy mặc định
// của dự án (khớp cấu hình vLLM local).
func ProviderContextTokens(provider *models.AIProviderConfig) int {
	if provider == nil || provider.ContextTokens <= 0 {
		return defaultContextTokens
	}
	return provider.ContextTokens
}

// DeclaredCapabilities — đọc KHAI BÁO của provider trong DB. Mọi giá trị đều
// mặc định false = "chưa được xác minh", nên hệ thống tự hạ cấp thay vì tin.
func DeclaredCapabilities(provider *models.AIProviderConfig) ProviderCapabilities {
	caps := ProviderCapabilities{ContextTokens: defaultContextTokens}
	if provider == nil {
		return caps
	}
	caps.ProviderID = provider.ID
	caps.Model = strings.TrimSpace(provider.Model)
	caps.ContextTokens = ProviderContextTokens(provider)
	caps.JSONSchema = provider.SupportsJSONSchema
	caps.JSONMode = provider.SupportsJSONObject
	caps.Streaming = provider.SupportsStreaming
	caps.Vision = provider.SupportsVision
	caps.Local = IsLocalAIEndpoint(provider.BaseURL)
	caps.Declared = provider.ContextTokens > 0 || caps.JSONSchema || caps.JSONMode || caps.Streaming || caps.Vision
	return caps
}

// ResolveCapabilities — năng lực hiệu lực cho một lời gọi kèm danh sách hạ cấp.
// Mỗi năng lực được yêu cầu mà provider không khai báo đều sinh MỘT mục Downgrade.
func ResolveCapabilities(provider *models.AIProviderConfig, want CapabilityRequest) CapabilityDecision {
	caps := DeclaredCapabilities(provider)
	decision := CapabilityDecision{Capabilities: caps, OutputMode: OutputModePromptJSON}

	if want.Structured {
		switch {
		case caps.JSONSchema:
			decision.OutputMode = OutputModeJSONSchema
		case caps.JSONMode:
			decision.OutputMode = OutputModeJSONObject
			decision.Downgrades = append(decision.Downgrades, Downgrade{
				Capability: CapJSONSchema,
				Reason:     "provider không khai báo JSON schema; dùng json_object và tự kiểm tra schema ở phía ta",
			})
		default:
			decision.Downgrades = append(decision.Downgrades, Downgrade{
				Capability: CapJSONSchema,
				Reason:     "provider không khai báo structured output; dùng prompt + tự kiểm tra JSON kèm tối đa một lượt sửa",
			})
		}
	}
	if want.Streaming && !caps.Streaming {
		decision.Downgrades = append(decision.Downgrades, Downgrade{
			Capability: CapStreaming,
			Reason:     "provider không khai báo streaming; dùng request/response để không nối model khác vào giữa câu",
		})
	}
	if want.Vision && !caps.Vision {
		decision.Downgrades = append(decision.Downgrades, Downgrade{
			Capability: CapVision,
			Reason:     "provider không khai báo nhận ảnh (model local là text-only); đường gửi ảnh bị từ chối thay vì bỏ ảnh âm thầm",
		})
	}
	return decision
}

// EnsureVisionSupported — chặn đường gửi ảnh khi provider chưa khai báo năng lực
// nhận ảnh. Bỏ ảnh rồi gọi model text-only sẽ cho kết quả "âm thầm sai", còn gửi
// ảnh tới provider không hỗ trợ chỉ tạo 400 khó hiểu — cả hai đều không chấp nhận.
func EnsureVisionSupported(provider *models.AIProviderConfig) error {
	decision := ResolveCapabilities(provider, CapabilityRequest{Vision: true})
	if decision.Capabilities.Vision {
		return nil
	}
	return NewCapabilityFailure("gọi AI có ảnh", string(CapVision), providerLabel(provider))
}

// EnsureStreamingSupported — chặn dùng streaming khi provider chưa khai báo.
func EnsureStreamingSupported(provider *models.AIProviderConfig) error {
	decision := ResolveCapabilities(provider, CapabilityRequest{Streaming: true})
	if decision.Capabilities.Streaming {
		return nil
	}
	return NewCapabilityFailure("gọi AI dạng streaming", string(CapStreaming), providerLabel(provider))
}

// providerLabel — nhãn provider an toàn để đưa vào log/lỗi: tên + host + id,
// KHÔNG bao giờ chứa API key.
func providerLabel(provider *models.AIProviderConfig) string {
	if provider == nil {
		return "provider không xác định"
	}
	name := strings.TrimSpace(provider.Name)
	if name == "" {
		name = "provider"
	}
	return fmt.Sprintf("%s (%s, id=%d)", name, hostOnly(provider.BaseURL), provider.ID)
}

func hostOnly(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "không rõ địa chỉ"
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" {
		return "địa chỉ không hợp lệ"
	}
	return parsed.Host
}

// ── Schema đầu ra ───────────────────────────────────────────────────────────

// OutputSchema — schema đầu ra gửi cho provider (JSON nguyên văn).
type OutputSchema struct {
	Name   string
	Strict bool
	JSON   string
}

// meetingSummarySchemaJSON — schema của biên bản AI. Cố định kiểu: mảng CHUỖI
// cho key_points/decisions/action_items; object chỉ nằm trong citations.
const meetingSummarySchemaJSON = `{"type":"object","properties":{` +
	`"overview":{"type":"string"},` +
	`"key_points":{"type":"array","items":{"type":"string"}},` +
	`"decisions":{"type":"array","items":{"type":"string"}},` +
	`"action_items":{"type":"array","items":{"type":"string"}},` +
	`"citations":{"type":"array","items":{"type":"object","properties":{` +
	`"claim":{"type":"string"},"segment_index":{"type":"integer"},"quote":{"type":"string"}},` +
	`"required":["claim","segment_index","quote"],"additionalProperties":false}}},` +
	`"required":["overview","key_points","decisions","action_items","citations"],` +
	`"additionalProperties":false}`

// MeetingSummarySchema — schema của biên bản cuộc họp (W06/W08).
func MeetingSummarySchema() OutputSchema {
	return OutputSchema{Name: "meeting_summary", Strict: true, JSON: meetingSummarySchemaJSON}
}

// chunkCorrectionsSchemaJSON — schema đầu ra của bước sửa lỗi ASR (một chunk).
// Chỉ nhận index + nội dung đã sửa; model KHÔNG echo lại dòng gốc.
const chunkCorrectionsSchemaJSON = `{"type":"object","properties":{` +
	`"corrections":{"type":"array","items":{"type":"object","properties":{` +
	`"index":{"type":"integer"},"corrected":{"type":"string"}},` +
	`"required":["index","corrected"],"additionalProperties":false}},` +
	`"confidence":{"type":"string","enum":["high","medium","low"]}},` +
	`"required":["corrections"],"additionalProperties":false}`

// ChunkCorrectionsSchema — schema của bước sửa lỗi ASR, dùng chung đường có kiểm
// tra đầu ra với phần tóm tắt (schema → kiểm tra → đúng MỘT lượt sửa).
func ChunkCorrectionsSchema() OutputSchema {
	return OutputSchema{Name: "asr_chunk_corrections", Strict: true, JSON: chunkCorrectionsSchemaJSON}
}

// responseFormatFor — trường response_format theo mức ép đang dùng.
// Trả nil khi không ép được ở provider: lúc đó KHÔNG gửi trường này (gửi trường
// lạ cho provider không hỗ trợ chỉ tạo 400).
func responseFormatFor(mode OutputMode, schema OutputSchema) json.RawMessage {
	switch mode {
	case OutputModeJSONSchema:
		payload := struct {
			Type       string `json:"type"`
			JSONSchema struct {
				Name   string          `json:"name"`
				Strict bool            `json:"strict"`
				Schema json.RawMessage `json:"schema"`
			} `json:"json_schema"`
		}{Type: "json_schema"}
		payload.JSONSchema.Name = schema.Name
		payload.JSONSchema.Strict = schema.Strict
		payload.JSONSchema.Schema = json.RawMessage(schema.JSON)
		raw, err := json.Marshal(payload)
		if err != nil || !json.Valid(payload.JSONSchema.Schema) {
			// Schema hỏng thì bỏ ép, không gửi rác cho provider.
			return nil
		}
		return raw
	case OutputModeJSONObject:
		return json.RawMessage(`{"type":"json_object"}`)
	default:
		return nil
	}
}

// downgradeMode — bậc thấp hơn kế tiếp khi provider từ chối ép schema.
func downgradeMode(mode OutputMode) OutputMode {
	switch mode {
	case OutputModeJSONSchema:
		return OutputModeJSONObject
	default:
		return OutputModePromptJSON
	}
}

// ── Lời gọi có schema + một lượt sửa ────────────────────────────────────────

// StructuredRequest — một lời gọi cần đầu ra JSON hợp lệ theo schema.
type StructuredRequest struct {
	Stage        string
	SystemPrompt string
	UserPrompt   string
	Schema       OutputSchema
	// Validate kiểm tra nội dung model trả về. Lỗi trả về (nên dùng
	// MalformedOutput/InvalidOutputSchema) sẽ được GỬI KÈM trong lượt sửa.
	Validate func(content string) error
}

// StructuredResult — kết quả kèm dấu vết để ghi lại/đối chiếu.
type StructuredResult struct {
	Content    string
	Mode       OutputMode
	Attempts   int
	Repairs    int
	Downgrades []Downgrade
	ProviderID uint
}

// chatStructuredRequest — payload gửi provider, có chỗ cho response_format.
type chatStructuredRequest struct {
	Model          string          `json:"model"`
	Messages       []chatMessage   `json:"messages"`
	Stream         bool            `json:"stream"`
	ResponseFormat json.RawMessage `json:"response_format,omitempty"`
	MaxTokens      int             `json:"max_tokens,omitempty"`
}

// providerByID — tra provider theo id trong danh sách CỦA USER. Dùng cho nhãn lỗi khi router đã
// chuyển endpoint: nhãn phải nêu endpoint thật đã trả lời, không phải endpoint yêu cầu ban đầu.
func (s *AIService) providerByID(userID, id uint) *models.AIProviderConfig {
	if s == nil || s.providers == nil || id == 0 {
		return nil
	}
	list, err := s.providers.GetProviders(userID)
	if err != nil {
		return nil
	}
	for i := range list {
		if list[i].ID == id {
			return &list[i]
		}
	}
	return nil
}

// Ngân sách đầu ra cho JSON có cấu trúc.
//
// VÌ SAO PHẢI GỬI TƯỜNG MINH: không gửi `max_tokens` thì provider tự chọn trần, và trần đó
// không liên quan gì tới độ dài JSON cần cho một cuộc họp thật. Đo 2026-10-05 trên provider nội
// bộ (vLLM): prompt 2.453 token, trả lời bị cắt đúng ở 2.048 token với `finish_reason=length`
// ⇒ object JSON đứt giữa dòng, không bao giờ đóng ngoặc, và app báo "không tìm thấy JSON trong
// phản hồi của AI" — một thông báo chỉ sai đường (model trả JSON, chỉ là chưa viết xong).
//
// Trần 3.072 token là giới hạn theo THỜI GIAN chứ không phải theo ngữ cảnh: tầng gọi có deadline
// 60–70 giây, máy chủ sinh ~73 token/giây ⇒ khoảng 4.000 token là kịch trần, chọn 3.072 để còn
// chỗ cho phần xử lý prompt. Provider khai báo ngữ cảnh nhỏ hơn thì tôn trọng ngữ cảnh.
const structuredOutputTokenBudget = 3072

// phần ngữ cảnh chừa cho prompt khi provider CÓ khai báo context_tokens.
const structuredPromptReserve = 2048

func structuredOutputBudget(provider *models.AIProviderConfig) int {
	if provider != nil && provider.ContextTokens > 0 {
		if con := provider.ContextTokens - structuredPromptReserve; con > 0 && con < structuredOutputTokenBudget {
			return con
		}
	}
	return structuredOutputTokenBudget
}

// CallStructuredJSON — gọi provider để lấy JSON đúng schema:
//
//  1. Giải năng lực: có json_schema thì gửi schema; không thì hạ cấp (và ghi lại).
//  2. Gọi MỘT lần, tự kiểm tra đầu ra ở phía ta.
//  3. Đầu ra sai ⇒ gửi kèm lỗi và cho ĐÚNG MỘT lượt sửa; vẫn sai ⇒ trả AIFailure rõ ràng.
//  4. Provider từ chối ép schema (400/422) ⇒ bỏ ép schema, gọi lại đúng một lần
//     ở bậc thấp hơn (tối đa 2 bậc).
//  5. Không bao giờ quá maxStructuredCalls lần gọi HTTP.
func (s *AIService) CallStructuredJSON(ctx context.Context, provider *models.AIProviderConfig, userID uint, req StructuredRequest) (*StructuredResult, error) {
	if s == nil {
		return nil, NewConfigFailure(req.Stage, providerLabel(provider))
	}
	// Nơi gọi đã tự chọn provider (đã lọc bật/tắt ở tầng trên), nên ở đây chỉ cần
	// cấu hình tối thiểu — để mọi lỗi trả về đều là lỗi có mã, không phải panic.
	if !providerConfigured(provider) {
		return nil, NewConfigFailure(req.Stage, providerLabel(provider))
	}
	if req.Validate == nil {
		return nil, NewInternalFailure(req.Stage, errors.New("thiếu hàm kiểm tra đầu ra (Validate)"))
	}

	label := providerLabel(provider)
	decision := ResolveCapabilities(provider, CapabilityRequest{Structured: true})
	mode := decision.OutputMode
	result := &StructuredResult{
		Mode:       mode,
		Downgrades: append([]Downgrade(nil), decision.Downgrades...),
	}

	messages := []chatMessage{
		{Role: "system", Content: req.SystemPrompt},
		{Role: "user", Content: req.UserPrompt},
	}

	repairsLeft := maxOutputRepairs
	downgradesLeft := maxSchemaDowngrades
	var lastOutputErr error

	for call := 0; call < maxStructuredCalls; call++ {
		content, providerID, failure := s.structuredAttempt(ctx, provider, userID, mode, req.Schema, messages, req.Stage, label)
		result.Attempts++
		if providerID != 0 {
			result.ProviderID = providerID
		}

		if failure != nil {
			switch failure.Action {
			case ActionDropSchema:
				if downgradesLeft > 0 && mode != OutputModePromptJSON {
					next := downgradeMode(mode)
					result.Downgrades = append(result.Downgrades, Downgrade{
						Capability: CapJSONSchema,
						Reason: fmt.Sprintf("provider từ chối ép schema (%s); hạ cấp xuống %s rồi gọi lại đúng một lần",
							failure.Code(), next),
					})
					mode = next
					result.Mode = next
					downgradesLeft--
					continue
				}
				return nil, failure
			case ActionRepairOnce:
				lastOutputErr = failure
				if repairsLeft > 0 {
					repairsLeft--
					result.Repairs++
					messages = appendRepairMessages(messages, content, failure)
					continue
				}
				return nil, exhaustedRepair(failure)
			default:
				// Hạ cấp chia nhỏ và ngân sách thử lại do nơi gọi/router quyết định;
				// tầng này không tự lặp HTTP.
				return nil, failure
			}
		}

		if err := req.Validate(content); err != nil {
			lastOutputErr = err
			if repairsLeft > 0 {
				repairsLeft--
				result.Repairs++
				messages = appendRepairMessages(messages, content, err)
				continue
			}
			return nil, exhaustedRepair(ClassifyOutputFailure(req.Stage, err))
		}

		result.Content = content
		return result, nil
	}

	if lastOutputErr != nil {
		return nil, exhaustedRepair(ClassifyOutputFailure(req.Stage, lastOutputErr))
	}
	return nil, NewAttemptBudgetFailure(req.Stage, result.Attempts)
}

// exhaustedRepair — hết lượt sửa: hành vi không còn là "sửa" nữa mà là DỪNG và
// báo lỗi rõ ràng (kèm số lượt đã dùng), để nơi gọi không thử sửa thêm.
func exhaustedRepair(failure *AIFailure) *AIFailure {
	failure.Action = ActionFailFast
	failure.Retryable = false
	failure.Detail = fmt.Sprintf("%s (đã dùng hết %d lượt sửa đầu ra)", failure.Detail, maxOutputRepairs)
	return failure
}

// appendRepairMessages — lượt sửa: gửi lại chính đầu ra sai (nếu có) kèm LỖI để
// model tự sửa, và nhắc chỉ trả về JSON.
func appendRepairMessages(messages []chatMessage, previous string, problem error) []chatMessage {
	if strings.TrimSpace(previous) != "" {
		messages = append(messages, chatMessage{Role: "assistant", Content: limitRunes(previous, 4000)})
	}
	return append(messages, chatMessage{Role: "user", Content: repairPrompt(problem)})
}

func repairPrompt(problem error) string {
	detail := "đầu ra không đúng schema đã nêu"
	if problem != nil {
		detail = limitRunes(problem.Error(), 300)
	}
	return fmt.Sprintf("Phản hồi trước KHÔNG hợp lệ: %s\nHãy trả lại CHỈ một object JSON hợp lệ theo đúng schema đã nêu, không thêm chữ nào khác.", detail)
}

// structuredAttempt — đúng MỘT lần gọi HTTP. Trả (nội dung, provider phục vụ, lỗi đã phân loại).
func (s *AIService) structuredAttempt(
	ctx context.Context,
	provider *models.AIProviderConfig,
	userID uint,
	mode OutputMode,
	schema OutputSchema,
	messages []chatMessage,
	stage, label string,
) (string, uint, *AIFailure) {
	payload := chatStructuredRequest{
		Model:          provider.Model,
		Messages:       messages,
		ResponseFormat: responseFormatFor(mode, schema),
		MaxTokens:      structuredOutputBudget(provider),
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", 0, NewInternalFailure(stage, err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, OpenAICompatibleChatURL(provider.BaseURL), bytes.NewReader(body))
	if err != nil {
		return "", 0, NewInternalFailure(stage, err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(provider.APIKey))

	if s.client == nil {
		s.client = &http.Client{Timeout: 60 * time.Second}
	}
	resp, err := s.doCall(ctx, req, userID)
	if err != nil {
		return "", 0, ClassifyTransportFailure(stage, label, err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return "", 0, ClassifyTransportFailure(stage, label, err)
	}
	providerID := ServedBy(resp)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// Nhãn lỗi phải nói ĐÚNG endpoint nào đã trả lời. Router có thể đã chuyển sang endpoint dự
		// phòng (LLM nội bộ chết ⇒ gọi sang tunnel/đám mây); giữ nhãn theo provider YÊU CẦU BAN ĐẦU
		// sẽ dẫn người vận hành đi kiểm sai nhà cung cấp — đo 05/10/2026: banner ghi "Local Qwen3.5
		// 9B (vLLM)" trong khi thân lỗi là trang 403 của tunnel dự phòng, và cả lượt chẩn đoán đi
		// nhầm hướng vì đúng cái nhãn đó.
		if providerID != 0 && providerID != provider.ID {
			if that := s.providerByID(userID, providerID); that != nil {
				label = fmt.Sprintf("%s → endpoint TRẢ LỜI thật: %s", label, providerLabel(that))
			} else {
				label = fmt.Sprintf("%s → endpoint TRẢ LỜI thật: provider id=%d", label, providerID)
			}
		}
		return "", providerID, ClassifyHTTPFailure(stage, label, resp.StatusCode, string(raw))
	}

	content, finishReason, parseErr := parseChatCompletion(raw)
	if parseErr != nil {
		return "", providerID, ClassifyEmptyResponse(stage, label, parseErr)
	}
	content = strings.TrimSpace(content)
	// Đầu ra bị CẮT vì hết ngân sách token: JSON đứt giữa dòng, không bao giờ đóng ngoặc. Phải
	// báo đúng nguyên nhân (và để lượt sửa yêu cầu trả NGẮN HƠN) — nếu không, nơi gọi chỉ thấy
	// "không tìm thấy JSON" và đi tìm sai chỗ (prompt, model) trong khi lỗi nằm ở ngân sách.
	if strings.EqualFold(finishReason, "length") {
		return content, providerID, ClassifyOutputFailure(stage, MalformedOutput(fmt.Sprintf(
			"đầu ra bị CẮT vì hết ngân sách token (finish_reason=length, ngân sách %d token) — trả JSON NGẮN HƠN: ít mục hơn, câu ngắn hơn, giữ đúng schema",
			payload.MaxTokens), nil))
	}
	return content, providerID, nil
}
