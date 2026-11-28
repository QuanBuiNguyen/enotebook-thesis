package services

import (
	"bytes"
	"cohere-stt-backend/internal/models"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

type AIService struct {
	providers *AIProviderService
	client    *http.Client
	templates *SummaryTemplateService
	// router — đường định tuyến có fallback/breaker/deadline (W07). Nil = gọi thẳng client.
	router *AICallRouter
	// served — provider đã phục vụ lần gọi gần nhất của mỗi người dùng, để biên
	// bản ghi lại đúng endpoint thực sự chạy (W07).
	servedMu sync.Mutex
	served   map[uint]uint
}

func (s *AIService) SetTemplateService(t *SummaryTemplateService) {
	s.templates = t
}

func (s *AIService) ListTemplates(userID uint) []models.SummaryTemplate {
	if s == nil || s.templates == nil {
		return nil
	}
	list, err := s.templates.GetForUser(userID)
	if err != nil {
		return nil
	}
	return list
}

func (s *AIService) templateFor(userID, templateID uint) *models.SummaryTemplate {
	if s == nil || s.templates == nil {
		return nil
	}
	if templateID == 0 {
		tpl, err := s.templates.GetDefault(userID)
		if err != nil {
			return nil
		}
		return tpl
	}
	tpl, err := s.templates.Get(templateID, userID)
	if err != nil {
		return nil
	}
	return tpl
}

func withTemplatePrompt(systemPrompt string, tpl *models.SummaryTemplate) string {
	if tpl == nil {
		return systemPrompt
	}
	p := limitRunes(strings.TrimSpace(tpl.Prompt), 2000)
	if p == "" {
		return systemPrompt
	}
	return "Mẫu biên bản của user (TUÂN THỦ CẤU TRÚC NÀY, trung thực với transcript, không bịa):\n\n" +
		p + "\n\nQuy tắc chung:\n" + systemPrompt
}

type MeetingAISummary struct {
	Overview    string            `json:"overview"`
	KeyPoints   []string          `json:"key_points"`
	Decisions   []string          `json:"decisions"`
	ActionItems []string          `json:"action_items"`
	Citations   []SummaryCitation `json:"citations,omitempty"`
	// ProviderID — endpoint AI đã thực sự sinh ra biên bản (W07). Không xuất ra JSON.
	ProviderID uint `json:"-"`
}

type SummaryCitation struct {
	Claim        string `json:"claim"`
	SegmentIndex int    `json:"segment_index"`
	Quote        string `json:"quote"`
	// Verified — câu trích dẫn đã được đối chiếu với nội dung transcript (W08).
	Verified bool `json:"verified"`
	// Corrected — chỉ số đoạn đã bị sửa lại cho khớp nội dung thật.
	Corrected bool `json:"corrected,omitempty"`
	// MatchScore — tỉ lệ tương đồng (0..1) khi câu trích chỉ GẦN khớp với bản ghi, nghi do nhận dạng
	// sai. Chỉ đặt khi Verified = false; 0 nghĩa là không đo được (dữ liệu cũ hoặc không có bản ghi
	// để so). Có điểm này để người đọc phân biệt "lệch một chữ" với "bịa ra".
	MatchScore float64 `json:"match_score,omitempty"`
	// Start/End/Speaker — mốc thời gian của đoạn chứa trích dẫn, để UI nhảy tới
	// đúng đoạn/audio.
	Start   float64 `json:"start,omitempty"`
	End     float64 `json:"end,omitempty"`
	Speaker string  `json:"speaker,omitempty"`
}

type chatCompletionRequest struct {
	Model    string        `json:"model"`
	Messages []chatMessage `json:"messages"`
	Stream   bool          `json:"stream"`
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatCompletionPart struct {
	Type     string        `json:"type"`
	Text     string        `json:"text,omitempty"`
	ImageURL *chatImageURL `json:"image_url,omitempty"`
}

type chatImageURL struct {
	URL string `json:"url"`
}

type chatMultimodalMessage struct {
	Role    string               `json:"role"`
	Content []chatCompletionPart `json:"content"`
}

type chatCompletionMultimodalRequest struct {
	Model    string                  `json:"model"`
	Messages []chatMultimodalMessage `json:"messages"`
	Stream   bool                    `json:"stream"`
}

type chatCompletionResponse struct {
	Choices []struct {
		Message chatMessage `json:"message"`
	} `json:"choices"`
}

// SetCallRouter nối bộ định tuyến gọi AI (W07). Không nối thì mọi lời gọi đi
// thẳng tới provider như trước.
func (s *AIService) SetCallRouter(router *AICallRouter) { s.router = router }

// doCall thực hiện request AI qua đường định tuyến: policy dữ liệu, fallback
// sang endpoint khác khi lỗi tạm thời, circuit breaker và deadline tổng.
func (s *AIService) doCall(ctx context.Context, req *http.Request, userID uint) (*http.Response, error) {
	if s.router == nil {
		return s.client.Do(req)
	}
	resp, err := s.router.Do(ctx, req, userID, "")
	if err == nil {
		s.recordServed(userID, ServedBy(resp))
	}
	return resp, err
}

// ServedProviderFor trả về provider đã phục vụ lần gọi gần nhất của người dùng
// (0 nếu chưa gọi qua router).
func (s *AIService) ServedProviderFor(userID uint) uint {
	s.servedMu.Lock()
	defer s.servedMu.Unlock()
	return s.served[userID]
}

func (s *AIService) recordServed(userID, providerID uint) {
	if providerID == 0 {
		return
	}
	s.servedMu.Lock()
	defer s.servedMu.Unlock()
	if s.served == nil {
		s.served = map[uint]uint{}
	}
	s.served[userID] = providerID
}

func NewAIService(providers *AIProviderService) *AIService {
	return &AIService{
		providers: providers,
		client: &http.Client{
			Timeout: 60 * time.Second,
		},
	}
}

func (s *AIService) IsConfigured(userID uint) bool {
	if s == nil || s.providers == nil {
		return false
	}
	provider, err := s.providers.GetDefaultProvider(userID)
	return err == nil && isUsableAIProvider(provider)
}

func (s *AIService) ModelName(userID uint) string {
	if s == nil || s.providers == nil {
		return "unknown"
	}
	provider, err := s.providers.GetDefaultProvider(userID)
	if err != nil || strings.TrimSpace(provider.Model) == "" {
		return "unknown"
	}
	return provider.Model
}

func (s *AIService) ChatWithContext(ctx context.Context, userID uint, systemPrompt, userPrompt string) (string, error) {
	if s == nil || s.providers == nil {
		return "", errors.New("dịch vụ AI chưa được khởi tạo")
	}
	provider, err := s.providers.GetDefaultProvider(userID)
	if err != nil || !isUsableAIProvider(provider) {
		return "", NewConfigFailure("trò chuyện với AI", "")
	}
	body, err := json.Marshal(chatCompletionRequest{
		Model: provider.Model,
		Messages: []chatMessage{
			{Role: "system", Content: systemPrompt},
			{Role: "user", Content: userPrompt},
		},
	})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, OpenAICompatibleChatURL(provider.BaseURL), bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+provider.APIKey)

	if s.client == nil {
		s.client = &http.Client{Timeout: 60 * time.Second}
	}
	resp, err := s.doCall(ctx, req, userID)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("AI provider HTTP %d: %s", resp.StatusCode, limitRunes(string(respBody), 300))
	}
	var parsed chatCompletionResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return "", err
	}
	if len(parsed.Choices) == 0 || strings.TrimSpace(parsed.Choices[0].Message.Content) == "" {
		return "", errors.New("AI provider trả về response rỗng")
	}
	return strings.TrimSpace(parsed.Choices[0].Message.Content), nil
}

const (
	// defaultContextTokens — dùng khi provider chưa khai báo context (khớp cấu
	// hình vLLM local của dự án).
	defaultContextTokens = 8192
	// promptOverheadTokens — chỗ dành cho system prompt + template + khung JSON.
	promptOverheadTokens = 1500
	// reservedOutputTokens — chỗ dành cho phần tóm tắt model trả về.
	reservedOutputTokens = 1500
	// chunkTokensCap — trần cho transcript gửi trong một request.
	chunkTokensCap = 6000
	// minChunkTokens — sàn để một chunk còn đủ ngữ cảnh.
	minChunkTokens = 1024
	// runesPerTokenFloor — ước lượng BẢO THỦ cho tiếng Việt: cứ 2 ký tự tính
	// một token. Không dùng số ký tự (12.000 runes) làm số token như trước.
	runesPerTokenFloor = 2
)

// EstimateTokens — ước lượng bảo thủ số token của một đoạn text.
//
// Lấy giá trị LỚN HƠN giữa hai cách đếm (theo từ và theo ký tự) để không đánh
// giá thấp: tokenizer thật tách từ tiếng Việt thành nhiều token con, còn chuỗi
// dài không khoảng trắng lại bị tách theo ký tự.
func EstimateTokens(text string) int {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return 0
	}
	words := len(strings.Fields(trimmed))
	punct := 0
	for _, r := range trimmed {
		if unicode.IsPunct(r) || unicode.IsSymbol(r) {
			punct++
		}
	}
	byWords := words*2 + punct
	runes := utf8.RuneCountInString(trimmed)
	byRunes := (runes + runesPerTokenFloor - 1) / runesPerTokenFloor
	if byWords > byRunes {
		return byWords + 8
	}
	return byRunes + 8
}

// TokenBudgetError — vượt ngân sách token, kèm hướng dẫn xử lý thay vì âm thầm
// cắt bớt nội dung (finding AI-03).
type TokenBudgetError struct {
	Stage     string
	Estimated int
	Budget    int
}

func (e *TokenBudgetError) Error() string {
	return fmt.Sprintf("vượt ngân sách token khi %s: ước lượng %d token > %d token cho phép; "+
		"hãy tăng context của provider hoặc chia nhỏ nội dung", e.Stage, e.Estimated, e.Budget)
}

// EnsureTokenBudget trả lỗi hướng dẫn khi text vượt ngân sách.
func EnsureTokenBudget(stage, text string, budget int) error {
	estimated := EstimateTokens(text)
	if estimated > budget {
		return &TokenBudgetError{Stage: stage, Estimated: estimated, Budget: budget}
	}
	return nil
}

// transcriptBudgetTokens — ngân sách token cho phần transcript của MỘT request,
// suy ra từ context của provider sau khi trừ prompt và phần dành cho output.
func transcriptBudgetTokens(contextTokens int) int {
	if contextTokens <= 0 {
		contextTokens = defaultContextTokens
	}
	budget := contextTokens - promptOverheadTokens - reservedOutputTokens
	if budget > chunkTokensCap {
		budget = chunkTokensCap
	}
	if budget < minChunkTokens {
		budget = minChunkTokens
	}
	return budget
}

// tokenEstimateOverhead — chỗ chừa cho phần cộng cố định của EstimateTokens
// (8 token) nhân đôi: khi cắt đúng bằng 2×ngân sách ký tự thì phần vừa cắt có
// thể vượt ngân sách vài token vì hằng số đó không chia theo độ dài.
const tokenEstimateOverhead = 16

// splitTranscriptChunksByTokens — chia transcript theo NGÂN SÁCH TOKEN (không
// phải theo số ký tự) và kiểm tra lại từng phần; phần nào vẫn vượt ngân sách thì
// trả TokenBudgetError kèm hướng dẫn thay vì âm thầm gửi thiếu nội dung.
func splitTranscriptChunksByTokens(transcript string, budgetTokens int) ([]string, error) {
	if budgetTokens <= 0 {
		budgetTokens = transcriptBudgetTokens(0)
	}
	capRunes := budgetTokens*runesPerTokenFloor - tokenEstimateOverhead
	if capRunes < 1 {
		capRunes = 1
	}
	chunks := splitTranscriptChunks(transcript, capRunes)
	for i, chunk := range chunks {
		if err := EnsureTokenBudget(fmt.Sprintf("chia transcript phần %d/%d", i+1, len(chunks)), chunk, budgetTokens); err != nil {
			return nil, err
		}
	}
	return chunks, nil
}

// SummarizeMeeting sinh biên bản AI và ghi lại provider thực sự đã phục vụ.
func (s *AIService) SummarizeMeeting(ctx context.Context, userID uint, title, transcript string) (*MeetingAISummary, error) {
	summary, err := s.summarizeMeetingWith(ctx, userID, title, transcript, nil)
	return s.stampServedProvider(userID, summary, err)
}

func (s *AIService) SummarizeMeetingWithTemplate(ctx context.Context, userID, templateID uint, title, transcript string) (*MeetingAISummary, error) {
	summary, err := s.summarizeMeetingWith(ctx, userID, title, transcript, s.templateFor(userID, templateID))
	return s.stampServedProvider(userID, summary, err)
}

// stampServedProvider ghi endpoint đã phục vụ vào biên bản (W07: phải lưu lại
// provider thực sự dùng, để khi chất lượng giảm còn biết đang chạy trên cái gì).
func (s *AIService) stampServedProvider(userID uint, summary *MeetingAISummary, err error) (*MeetingAISummary, error) {
	if err == nil && summary != nil {
		summary.ProviderID = s.ServedProviderFor(userID)
	}
	return summary, err
}

func (s *AIService) summarizeMeetingWith(ctx context.Context, userID uint, title, transcript string, tpl *models.SummaryTemplate) (*MeetingAISummary, error) {
	if s == nil || s.providers == nil {
		return nil, errors.New("dịch vụ AI chưa được khởi tạo")
	}
	provider, err := s.providers.GetDefaultProvider(userID)
	if err != nil || !isUsableAIProvider(provider) {
		return nil, NewConfigFailure("tóm tắt cuộc họp", "")
	}

	// Chuẩn hoá theo TỪNG DÒNG, giữ nguyên xuống dòng: mỗi dòng là một đoạn
	// transcript, và chỉ số trong [] ở đầu dòng chính là segment_index mà
	// citations dùng (W08). Gộp cả transcript thành một dòng sẽ phá chỉ số này.
	transcript = normalizeTranscriptLines(transcript)
	if transcript == "" {
		return nil, NewInputFailure("tóm tắt cuộc họp", "transcript trống")
	}

	// Ngân sách tính theo TOKEN: context của provider (khai báo năng lực — W06)
	// trừ chỗ cho system prompt, template và phần tóm tắt trả về.
	budget := transcriptBudgetTokens(ProviderContextTokens(provider))

	// Vừa MỘT lời gọi (cả ngân sách ngữ cảnh lẫn trần ĐẦU RA): gửi thẳng, chất lượng tốt nhất.
	// W06: nếu provider báo TRÀN NGỮ CẢNH cho cả transcript thì hạ cấp sang chia phần.
	vuMotLoiGoi := EnsureTokenBudget("gửi transcript trong một request", transcript, budget) == nil &&
		EstimateTokens(transcript) <= structuredSingleCallTokens
	if vuMotLoiGoi {
		summary, err := s.summarizeChunk(ctx, provider, userID, title, transcript, tpl)
		if err == nil {
			return summary, nil
		}
		var failure *AIFailure
		if !errors.As(err, &failure) || failure.Action != ActionRechunk {
			return nil, err
		}
		log.Printf("Hạ cấp tóm tắt sang từng phần: provider báo tràn ngữ cảnh (%s)", failure.Code())
	}

	// Cuộc họp dài: chia theo DÒNG rồi hợp nhất tất định — xem ai_summary_mapreduce.go để biết
	// vì sao không gọi AI một lần cho cả cuộc họp và vì sao không reduce bằng AI.
	return s.summarizeLongTranscript(ctx, provider, userID, title, transcript, tpl)
}

// splitTranscriptChunks — tách transcript thành chunk ≤ maxRunes ký tự,
// ưu tiên cắt tại ranh giới câu (. ! ?) gần nhất để không đứt giữa ý.
func splitTranscriptChunks(transcript string, maxRunes int) []string {
	runes := []rune(transcript)
	if len(runes) <= maxRunes {
		return []string{transcript}
	}
	var chunks []string
	start := 0
	for start < len(runes) {
		end := start + maxRunes
		if end >= len(runes) {
			chunks = append(chunks, strings.TrimSpace(string(runes[start:])))
			break
		}
		// Tìm ranh giới câu trong 1500 ký tự cuối của chunk
		cut := -1
		for i := end; i > end-1500 && i > start; i-- {
			r := runes[i-1]
			if r == '.' || r == '!' || r == '?' {
				cut = i
				break
			}
		}
		if cut == -1 {
			cut = end
		}
		chunks = append(chunks, strings.TrimSpace(string(runes[start:cut])))
		start = cut
	}
	return chunks
}

// summarizeChunk — tóm tắt 1 transcript ngắn thành MeetingAISummary đầy đủ.
func (s *AIService) summarizeChunk(ctx context.Context, provider *models.AIProviderConfig, userID uint, title, transcript string, tpl *models.SummaryTemplate) (*MeetingAISummary, error) {
	baseLines := []string{
		"Bạn là thư ký cuộc họp tiếng Việt cho một ứng dụng AI notetaker.",
		"Nhiệm vụ là tóm tắt TRUNG THỰC transcript, giữ đầy đủ các ý chính, không làm mất ý quan trọng.",
		"Chỉ sử dụng thông tin có trong transcript. Không suy diễn, không bịa tên người, hạn xử lý, quyết định hoặc số liệu.",
		"Nếu ASR có lỗi nghe nhầm, chỉ chuẩn hóa nhẹ lỗi chính tả/dấu câu khi ngữ cảnh rất rõ; không tự đổi nghĩa.",
		"Overview phải là bản tóm tắt cô đọng nhưng bao quát toàn bộ nội dung, không chỉ lấy đoạn đầu.",
		"Key points phải bao phủ các chủ đề chính theo thứ tự xuất hiện hoặc theo nhóm nội dung.",
		"Decisions chỉ liệt kê nội dung đã được chốt/quyết rõ. Nếu không có quyết định rõ, trả mảng rỗng.",
		"Action items chỉ liệt kê việc cần làm có căn cứ trong transcript. Mỗi item nên theo dạng: Việc: ... | Người phụ trách: ... | Hạn: ... | Căn cứ: ...",
		"Nếu người phụ trách hoặc hạn không được nói rõ, ghi 'Chưa rõ' cho trường đó.",
		"Mỗi key point/decision/action item QUAN TRỌNG phải trích được nguồn: thêm mảng citations, mỗi phần tử {\"claim\":\"ý chính nguyên văn ngắn\",\"segment_index\":số trong [] ở đầu dòng transcript (đúng chỉ số đoạn),\"quote\":\"câu gốc\"}. Chỉ trích dòng có thật, không bịa index.",
		"NGÂN SÁCH TRÍCH DẪN: tối đa 8 citations cho một lần tóm tắt; mỗi quote chỉ lấy CÂU NGẮN NHẤT chứa ý đó (≤ 20 từ). Chọn các ý quan trọng nhất, đừng trích dẫn mọi dòng — biên bản dài quá sẽ bị cắt giữa JSON và hỏng cả bản tóm tắt.",
		"Trả lời CHỈ bằng JSON hợp lệ, không markdown, không giải thích thêm.",
		"Schema: {\"overview\":\"...\",\"key_points\":[\"...\"],\"decisions\":[\"...\"],\"action_items\":[\"Việc: ... | Người phụ trách: ... | Hạn: ... | Căn cứ: ...\"],\"citations\":[{\"claim\":\"...\",\"segment_index\":0,\"quote\":\"...\"}]}",
		"RÀNG BUỘC KIỂU DỮ LIỆU: key_points, decisions và action_items là mảng CHUỖI, tuyệt đối không đặt object bên trong. Object claim/segment_index/quote chỉ được đặt trong citations. Không lấy ngày trong tiêu đề làm ngày sự kiện. Nếu transcript không rõ ngày, ghi chưa rõ; không tự suy ra.",
	}
	systemPrompt := withTemplatePrompt(strings.Join(baseLines, "\n"), tpl)

	userPrompt := fmt.Sprintf("Tiêu đề: %s\n\nTranscript (số trong [] ở đầu dòng là segment_index):\n%s", title, numberedLines(transcript))
	segCount := countNonEmptyLines(transcript)

	// W06 (phần còn lại): đường gọi CÓ KIỂM TRA ĐẦU RA. Provider khai báo hỗ trợ
	// thì gửi kèm schema; nơi không hỗ trợ thì prompt + tự kiểm tra JSON, và nếu
	// sai thì cho ĐÚNG MỘT lượt sửa (gửi kèm lỗi) trong cùng deadline của lời gọi.
	var summary *MeetingAISummary
	_, err := s.CallStructuredJSON(ctx, provider, userID, StructuredRequest{
		Stage:        "tóm tắt cuộc họp",
		SystemPrompt: systemPrompt,
		UserPrompt:   userPrompt,
		Schema:       MeetingSummarySchema(),
		Validate: func(content string) error {
			raw, ok := extractJSONObject(content)
			if !ok {
				return MalformedOutput("không tìm thấy JSON trong phản hồi của AI", nil)
			}
			if !json.Valid([]byte(raw)) {
				return MalformedOutput("JSON trong phản hồi của AI không hợp lệ", nil)
			}
			parsed, parseErr := parseMeetingAISummary(content, segCount)
			if parseErr != nil {
				return InvalidOutputSchema(parseErr.Error(), parseErr)
			}
			summary = parsed
			return nil
		},
	})
	if err != nil {
		return nil, err
	}
	if summary == nil {
		return nil, NewInternalFailure("tóm tắt cuộc họp", errors.New("thiếu kết quả sau khi kiểm tra đầu ra"))
	}
	return summary, nil
}

// SummarizeTurn — tóm tắt ngắn (1-3 câu) một lượt phát biểu của một người,
// dùng cho chế độ chuyển mic thủ công. Các turn-summary sẽ được ghép thành
// biên bản cuối nên phải gọn và trung thực.
func (s *AIService) SummarizeTurn(ctx context.Context, userID uint, speaker, title, turnText string) (string, error) {
	if s == nil || s.providers == nil {
		return "", errors.New("dịch vụ AI chưa được khởi tạo")
	}
	provider, err := s.providers.GetDefaultProvider(userID)
	if err != nil || !isUsableAIProvider(provider) {
		return "", NewConfigFailure("tóm tắt lượt nói", "")
	}

	turnText = limitRunes(strings.Join(strings.Fields(turnText), " "), 8000)
	if turnText == "" {
		return "", errors.New("nội dung turn trống")
	}

	systemPrompt := strings.Join([]string{
		"Bạn là thư ký cuộc họp tiếng Việt. Tóm tắt lượt phát biểu của MỘT người nói.",
		"",
		"YÊU CẦU SẢN PHẨM:",
		"- 2-4 câu, nêu ĐIỂM CHÍNH người nói đưa ra (không phải mô tả 'người này nói rằng...').",
		"- Viết trực tiếp nội dung: 'Đề xuất hoàn thành báo cáo trước thứ sáu' thay vì 'Người nói đề xuất...'.",
		"- Trung thực: chỉ dùng thông tin trong văn bản, không suy diễn, không bịa tên/hạn/số liệu.",
		"- ASR transcript có thể lỗi từ nghe nhầm — hiểu ý theo ngữ cảnh, viết lại đúng chính tả trong tóm tắt.",
		"- Nội dung vô nghĩa (chào hỏi, 'ạ', 'ừ', test mic, im lặng): trả về chuỗi rỗng.",
		"Trả về CHỈ văn bản thuần, không markdown, không tiêu đề, không giải thích.",
	}, "\n")

	userPrompt := fmt.Sprintf("Cuộc họp: %s\nNgười nói: %s\n\nNội dung phát biểu (transcript ASR thô):\n%s", title, speaker, turnText)
	payload := chatCompletionRequest{
		Model: provider.Model,
		Messages: []chatMessage{
			{Role: "system", Content: systemPrompt},
			{Role: "user", Content: userPrompt},
		},
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, OpenAICompatibleChatURL(provider.BaseURL), bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+provider.APIKey)

	resp, err := s.doCall(ctx, req, userID)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("AI provider HTTP %d: %s", resp.StatusCode, limitRunes(string(respBody), 300))
	}

	var parsed chatCompletionResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return "", err
	}
	if len(parsed.Choices) == 0 {
		return "", errors.New("AI provider trả về response rỗng")
	}
	return strings.TrimSpace(parsed.Choices[0].Message.Content), nil
}

// TranscriptCorrection — kết quả AI sửa transcript: danh sách dòng được sửa
// (đã validate index + khác nội dung gốc) và confidence tổng thể.
type TranscriptCorrection struct {
	Corrections []SegmentCorrection `json:"corrections"`
	Confidence  string              `json:"confidence"`
}

type SegmentCorrection struct {
	Index     int    `json:"index"`
	Original  string `json:"original"`
	Corrected string `json:"corrected"`
}

func (s *AIService) TranslateText(ctx context.Context, userID uint, text, sourceLang string) (string, error) {
	if s == nil || s.providers == nil {
		return "", errors.New("dịch vụ AI chưa được khởi tạo")
	}
	provider, err := s.providers.GetDefaultProvider(userID)
	if err != nil || !isUsableAIProvider(provider) {
		return "", NewConfigFailure("dịch văn bản", "")
	}

	text = strings.Join(strings.Fields(text), " ")
	if text == "" {
		return "", errors.New("văn bản trống")
	}
	if len([]rune(text)) > 10000 {
		return "", errors.New("văn bản vượt quá 10.000 ký tự, vui lòng chia nhỏ")
	}

	langMap := map[string]string{
		"lo":   "Lao",
		"km":   "Khmer (Campuchia)",
		"zh":   "Trung Quốc (Chinese)",
		"en":   "English",
		"auto": "ngôn ngữ gốc",
	}
	langName := langMap[sourceLang]
	if langName == "" {
		langName = sourceLang
	}

	systemPrompt := fmt.Sprintf(
		"Bạn là phiên dịch viên chuyên nghiệp. Dịch văn bản từ %s sang tiếng Việt.\n"+
			"Quy tắc:\n"+
			"- Dịch CHÍNH XÁC nội dung, giữ nguyên ý nghĩa\n"+
			"- Giữ nguyên tên riêng, số liệu, định dạng\n"+
			"- Không thêm giải thích, không thêm chú thích\n"+
			"- Trả về CHỈ phần đã dịch, không có mở đầu hay kết luận\n"+
			"- Nếu không chắc chắn, vẫn dịch và ghi chú trong ngoặc vuông",
		langName,
	)

	userPrompt := fmt.Sprintf("Văn bản cần dịch:\n%s", text)
	payload := chatCompletionRequest{
		Model: provider.Model,
		Messages: []chatMessage{
			{Role: "system", Content: systemPrompt},
			{Role: "user", Content: userPrompt},
		},
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, OpenAICompatibleChatURL(provider.BaseURL), bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+provider.APIKey)

	resp, err := s.doCall(ctx, req, userID)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("AI provider HTTP %d: %s", resp.StatusCode, limitRunes(string(respBody), 300))
	}

	var parsed chatCompletionResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return "", err
	}
	if len(parsed.Choices) == 0 || strings.TrimSpace(parsed.Choices[0].Message.Content) == "" {
		return "", errors.New("AI provider trả về response rỗng")
	}

	result := strings.TrimSpace(parsed.Choices[0].Message.Content)
	return result, nil
}

// OcrTranslate gửi ảnh (base64) đến AI provider có vision để OCR + dịch sang tiếng Việt trong 1 lần gọi.
// Trả về (sourceText, translated, err) — sourceText là văn bản gốc nhận diện được trong ảnh (ngôn ngữ nguồn).
func (s *AIService) OcrTranslate(ctx context.Context, userID uint, imageBase64, mimeType, sourceLang string) (string, string, error) {
	if s == nil || s.providers == nil {
		return "", "", errors.New("dịch vụ AI chưa được khởi tạo")
	}
	provider, err := s.providers.GetDefaultProvider(userID)
	if err != nil || !isUsableAIProvider(provider) {
		return "", "", NewConfigFailure("dịch ảnh (OCR)", "")
	}

	imageBase64 = strings.TrimSpace(imageBase64)
	if imageBase64 == "" {
		return "", "", errors.New("ảnh rỗng")
	}
	if mimeType == "" {
		mimeType = "image/png"
	}

	langMap := map[string]string{
		"lo":   "Lao",
		"km":   "Khmer (Campuchia)",
		"zh":   "Trung Quốc (Chinese)",
		"en":   "English",
		"auto": "ngôn ngữ trong ảnh",
	}
	langName := langMap[sourceLang]
	if langName == "" {
		langName = sourceLang
	}

	systemPrompt := fmt.Sprintf(
		"Bạn là phiên dịch viên chuyên nghiệp. Nhìn vào ảnh được cung cấp, đọc toàn bộ văn bản có trong ảnh và dịch từ %s sang tiếng Việt.\n"+
			"Trả về KẾT QUẢ DƯỚI DẠNG JSON duy nhất, không kèm giải thích hay markdown, đúng cấu trúc:\n"+
			"{\"source_text\": \"<toàn bộ văn bản gốc trong ảnh, giữ nguyên ngôn ngữ gốc và dấu câu>\", \"translation\": \"<bản dịch tiếng Việt>\"}\n"+
			"Quy tắc:\n"+
			"- source_text: đọc CHÍNH XÁC văn bản xuất hiện trong ảnh, KHÔNG dịch\n"+
			"- translation: dịch CHÍNH XÁC nội dung, giữ nguyên ý nghĩa, số liệu, định dạng\n"+
			"- Giữ nguyên tên riêng, thuật ngữ nếu không chắc\n"+
			"- Nếu ảnh không có văn bản, trả về {\"source_text\": \"\", \"translation\": \"\"}\n"+
			"- Không thêm nội dung ngoài JSON",
		langName,
	)

	dataURL := "data:" + mimeType + ";base64," + imageBase64
	payload := chatCompletionMultimodalRequest{
		Model: provider.Model,
		Messages: []chatMultimodalMessage{
			{Role: "system", Content: []chatCompletionPart{{Type: "text", Text: systemPrompt}}},
			{Role: "user", Content: []chatCompletionPart{
				{Type: "text", Text: "Trích xuất văn bản trong ảnh và dịch sang tiếng Việt."},
				{Type: "image_url", ImageURL: &chatImageURL{URL: dataURL}},
			}},
		},
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return "", "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, OpenAICompatibleChatURL(provider.BaseURL), bytes.NewReader(body))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+provider.APIKey)

	label := providerLabel(provider)
	resp, err := s.doCall(ctx, req, userID)
	if err != nil {
		return "", "", ClassifyTransportFailure("dịch ảnh (OCR)", label, err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return "", "", ClassifyTransportFailure("dịch ảnh (OCR)", label, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// W06 (phần còn lại): provider từ chối VÌ ẢNH là lỗi NĂNG LỰC, không phải lỗi mạng
		// chung. Nói "HTTP 400" thì người vận hành không biết phải làm gì; nói rõ năng lực
		// nhận ảnh mới dẫn tới hành động đúng (bật ô "nhận ảnh" cho provider, hoặc đổi sang
		// provider có vision). KHÔNG chặn cứng trước khi gọi: provider chưa khai báo năng lực
		// vẫn có thể phục vụ được ảnh, chặn cứng chỉ làm hỏng tính năng đang chạy.
		if visionRejectedByProvider(resp.StatusCode, string(respBody)) {
			return "", "", NewCapabilityFailure("gọi AI có ảnh", string(CapVision), label)
		}
		return "", "", ClassifyHTTPFailure("dịch ảnh (OCR)", label, resp.StatusCode, string(respBody))
	}

	var parsed chatCompletionResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return "", "", ClassifyEmptyResponse("dịch ảnh (OCR)", label, err)
	}
	if len(parsed.Choices) == 0 || strings.TrimSpace(parsed.Choices[0].Message.Content) == "" {
		return "", "", ClassifyEmptyResponse("dịch ảnh (OCR)", label, nil)
	}

	content := strings.TrimSpace(parsed.Choices[0].Message.Content)
	sourceText, translated := parseOcrTranslateJSON(content)
	return sourceText, translated, nil
}

// visionRejectedByProvider — provider từ chối VÌ ẢNH hay vì lý do khác?
//
// Nhận diện HẸP có chủ đích: chỉ những mã lỗi thuộc nhóm "yêu cầu sai" VÀ thân lỗi nhắc tới
// ảnh/vision/multimodal. Nhận diện rộng tay sẽ biến mọi lỗi 400 thành "thiếu năng lực nhận
// ảnh", tức là dạy người vận hành đi sai đường.
func visionRejectedByProvider(status int, body string) bool {
	switch status {
	case http.StatusBadRequest, http.StatusNotFound, http.StatusUnsupportedMediaType, http.StatusUnprocessableEntity:
	default:
		return false
	}
	low := strings.ToLower(body)
	for _, needle := range []string{"image", "vision", "multimodal", "image_url"} {
		if strings.Contains(low, needle) {
			return true
		}
	}
	return false
}

// parseOcrTranslateJSON tách văn bản gốc và bản dịch từ phản hồi của AI.
// Ưu tiên JSON {"source_text","translation"}; nếu không parse được (model cũ trả text thuần),
// fallback coi toàn bộ phản hồi là bản dịch, source_text rỗng.
func parseOcrTranslateJSON(content string) (sourceText, translated string) {
	trimmed := strings.TrimSpace(content)
	// Bỏ code fence ```json ... ``` nếu model bọc JSON trong markdown.
	trimmed = strings.TrimPrefix(trimmed, "```json")
	trimmed = strings.TrimPrefix(trimmed, "```")
	trimmed = strings.TrimSuffix(trimmed, "```")
	trimmed = strings.TrimSpace(trimmed)

	var out struct {
		SourceText  string `json:"source_text"`
		Translation string `json:"translation"`
	}
	if err := json.Unmarshal([]byte(trimmed), &out); err == nil {
		src := strings.TrimSpace(out.SourceText)
		tr := strings.TrimSpace(out.Translation)
		if src != "" || tr != "" {
			return src, tr
		}
	}
	return "", trimmed
}

// speakerLabelRe — nhãn speaker đầu dòng do hệ thống sinh (SPEAKER_01:, Speaker 2:, ...)
// Tách nhãn khỏi nội dung trước khi gửi AI: AI chỉ được đụng vào lời nói,
// không bao giờ được đụng vào nhãn → không thể xóa/sửa nhãn nữa.
var speakerLabelRe = regexp.MustCompile(`(?i)^\s*(\[[^\]]+\]|SPEAKER[_ ]?\d+|Người nói \d+)\s*[:\-–]\s*`)

type TranscriptSegment struct {
	Index   int    `json:"index"`
	Text    string `json:"text"`
	Speaker string `json:"speaker,omitempty"`
}

// SpeakerLabelFind — trả về vị trí [bắt, kết thúc] của nhãn speaker đầu dòng,
// nil nếu dòng không có nhãn. Handler dùng để giữ nguyên nhãn khi ghi đè.
func SpeakerLabelFind(line string) []int {
	return speakerLabelRe.FindStringIndex(line)
}

// splitLine — 1 dòng transcript đã tách nhãn speaker khỏi thân bài.
type splitLine struct {
	speaker string
	body    string
}

func (s *AIService) CorrectTranscript(ctx context.Context, userID uint, segments []TranscriptSegment, vocab []string) (*TranscriptCorrection, error) {
	if s == nil || s.providers == nil {
		return nil, errors.New("dịch vụ AI chưa được khởi tạo")
	}
	provider, err := s.providers.GetDefaultProvider(userID)
	if err != nil || !isUsableAIProvider(provider) {
		return nil, NewConfigFailure("sửa lỗi ASR trong biên bản", "")
	}

	// Tách speaker label khỏi từng dòng: AI nhận THÂN BÀI, không nhận nhãn.
	lines := make([]splitLine, len(segments))
	for i, seg := range segments {
		speaker := ""
		body := seg.Text
		if m := speakerLabelRe.FindStringSubmatch(seg.Text); m != nil {
			speaker = strings.TrimSpace(m[1])
			body = strings.TrimSpace(seg.Text[len(m[0]):])
		}
		lines[i] = splitLine{speaker: speaker, body: body}
	}

	// Chunk 25 dòng/request: prompt ngắn → nhanh, ít hallucinate, không bị
	// cắt cụt im lặng như khi nhồi 20k ký tự vào 1 request.
	const chunkSize = 25
	var all []SegmentCorrection
	confidence := "high"
	for start := 0; start < len(lines); start += chunkSize {
		end := start + chunkSize
		if end > len(lines) {
			end = len(lines)
		}
		chunk := lines[start:end]
		if s.client == nil {
			s.client = &http.Client{Timeout: 60 * time.Second}
		}
		chunkCtx, cancel := context.WithTimeout(ctx, 55*time.Second)
		corrs, conf, err := s.correctChunk(chunkCtx, provider, start, chunk, vocab)
		cancel()
		if err != nil {
			return nil, err
		}
		if conf == "low" {
			confidence = "low"
		}
		for _, c := range corrs {
			c.Index += start // map về index toàn cục
			all = append(all, c)
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Index < all[j].Index })
	return &TranscriptCorrection{Corrections: all, Confidence: confidence}, nil
}

// vocabRule — dòng quy tắc từ điển riêng bơm vào prompt. vocab rỗng → chuỗi rỗng
// (hành vi cũ giữ nguyên từng chữ).
func vocabRule(vocab []string) string {
	terms := make([]string, 0, len(vocab))
	for _, v := range vocab {
		if t := strings.TrimSpace(v); t != "" {
			terms = append(terms, t)
		}
	}
	if len(terms) == 0 {
		return ""
	}
	return "- TỪ ĐIỂN RIÊNG của user (ƯU TIÊN đúng chính tả các từ này khi nghe gần giống): " +
		strings.Join(terms, ", ") + "."
}

// correctChunk — gửi 1 chunk thân bài (đã tách speaker), chỉ nhận về các dòng
// CÓ LỖI. Model không echo lại dòng gốc → ít token, nhanh, không thể ghi đè
// nhầm dòng khác.
func (s *AIService) correctChunk(ctx context.Context, provider *models.AIProviderConfig, offset int, lines []splitLine, vocab []string) ([]SegmentCorrection, string, error) {
	var sb strings.Builder
	for i, l := range lines {
		sb.WriteString(fmt.Sprintf("[%d] %s\n", offset+i, l.body))
	}
	fullText := strings.TrimRight(sb.String(), "\n")
	if strings.TrimSpace(fullText) == "" {
		return nil, "high", nil
	}

	systemPrompt := strings.Join([]string{
		"Bạn là bộ sửa lỗi ASR tiếng Việt. Nhận transcript họp đã bóc nhãn người nói,",
		"sửa CHỈ các lỗi ASR chắc chắn (nghe nhầm thành từ khác, sai chính tả, sai dấu câu nặng).",
		"",
		"QUY TẮC:",
		"- KHÔNG viết lại câu, KHÔNG đổi văn phong, KHÔNG thêm/bớt ý.",
		"- Giữ nguyên từ ngữ chuyên ngành, tên riêng, tên đơn vị nếu không chắc chắn là sai.",
		"- Số + đơn vị (ngày, giờ, con số) chỉ sửa khi chắc chắn nghe nhầm.",
		"- Dòng không có lỗi: KHÔNG liệt kê. Chỉ liệt kê dòng có sửa.",
		"- Nếu không dòng nào có lỗi: trả mảng corrections rỗng.",
		vocabRule(vocab),
		"",
		"Trả lời CHỈ bằng JSON, không markdown:",
		`{"corrections":[{"index":0,"corrected":"nội dung dòng SAU KHI sửa, chỉ thân bài không nhãn"}],"confidence":"high|medium|low"}`,
	}, "\n")
	userPrompt := fmt.Sprintf("Transcript (số trong [] là index):\n%s", fullText)

	// W06 (phần còn lại): đi qua đường CÓ KIỂM TRA ĐẦU RA thay vì tự gọi HTTP, để:
	// lỗi provider được phân loại (mã máy đọc được thay vì chuỗi HTTP thô), đầu ra sai
	// được cho ĐÚNG MỘT lượt sửa kèm lỗi cụ thể, và năng lực đã khai báo của provider
	// (schema / json_object) được tôn trọng như mọi lời gọi AI khác.
	var corrections []SegmentCorrection
	confidence := "high"
	result, err := s.CallStructuredJSON(ctx, provider, provider.UserID, StructuredRequest{
		Stage:        "sửa lỗi ASR trong biên bản",
		SystemPrompt: systemPrompt,
		UserPrompt:   userPrompt,
		Schema:       ChunkCorrectionsSchema(),
		Validate: func(content string) error {
			corrs, conf, verr := validateChunkCorrections(content, offset, lines)
			if verr != nil {
				return verr
			}
			corrections, confidence = corrs, conf
			return nil
		},
	})
	if err != nil {
		return nil, "", err
	}
	if result == nil {
		return nil, "", NewInternalFailure("sửa lỗi ASR trong biên bản",
			errors.New("thiếu kết quả sau khi kiểm tra đầu ra"))
	}
	return corrections, confidence, nil
}

// validateChunkCorrections — kiểm tra đầu ra của bước sửa lỗi ASR.
//
// Khác parseChunkCorrections (đọc mềm: hiểu được gì thì nhận nấy), hàm này NÓI RÕ vì sao
// đầu ra không dùng được, để tầng gọi cho ĐÚNG MỘT lượt sửa kèm lỗi cụ thể. Mảng
// corrections RỖNG là đầu ra HỢP LỆ — model nói "không dòng nào có lỗi".
func validateChunkCorrections(content string, offset int, lines []splitLine) ([]SegmentCorrection, string, error) {
	raw, ok := extractJSONObject(content)
	if !ok {
		return nil, "", MalformedOutput("không tìm thấy JSON trong phản hồi sửa lỗi ASR", nil)
	}
	var probe struct {
		Corrections *[]struct {
			Index     *int   `json:"index"`
			Corrected string `json:"corrected"`
		} `json:"corrections"`
		Confidence string `json:"confidence"`
	}
	if err := json.Unmarshal([]byte(raw), &probe); err != nil {
		return nil, "", MalformedOutput("JSON trong phản hồi sửa lỗi ASR không hợp lệ", err)
	}
	if probe.Corrections == nil {
		return nil, "", InvalidOutputSchema("thiếu mảng corrections", nil)
	}
	for _, c := range *probe.Corrections {
		if c.Index == nil {
			return nil, "", InvalidOutputSchema("phần tử corrections thiếu index", nil)
		}
		if *c.Index < offset || *c.Index >= offset+len(lines) {
			return nil, "", InvalidOutputSchema(fmt.Sprintf("index %d nằm ngoài chunk [%d..%d]",
				*c.Index, offset, offset+len(lines)-1), nil)
		}
		if strings.TrimSpace(c.Corrected) == "" {
			return nil, "", InvalidOutputSchema(fmt.Sprintf("index %d thiếu nội dung đã sửa", *c.Index), nil)
		}
	}
	if probe.Confidence != "" && probe.Confidence != "high" && probe.Confidence != "medium" && probe.Confidence != "low" {
		return nil, "", InvalidOutputSchema("confidence phải là high, medium hoặc low", nil)
	}
	corrs, conf := parseChunkCorrections(content, offset, lines)
	return corrs, conf, nil
}

// parseChunkCorrections — chỉ nhận corrections có index nằm trong chunk và
// corrected khác thân bài gốc (đã trim).
func parseChunkCorrections(content string, offset int, lines []splitLine) ([]SegmentCorrection, string) {
	content = strings.TrimSpace(content)
	content = strings.TrimPrefix(content, "```json")
	content = strings.TrimPrefix(content, "```")
	content = strings.TrimSuffix(content, "```")
	content = strings.TrimSpace(content)

	var parsed struct {
		Corrections []struct {
			Index     int    `json:"index"`
			Corrected string `json:"corrected"`
		} `json:"corrections"`
		Confidence string `json:"confidence"`
	}
	if err := json.Unmarshal([]byte(content), &parsed); err != nil {
		return nil, "low"
	}

	valid := make([]SegmentCorrection, 0, len(parsed.Corrections))
	for _, c := range parsed.Corrections {
		rel := c.Index - offset
		if rel < 0 || rel >= len(lines) {
			continue
		}
		fixed := strings.TrimSpace(c.Corrected)
		if fixed == "" || fixed == strings.TrimSpace(lines[rel].body) {
			continue
		}
		valid = append(valid, SegmentCorrection{
			Index:     c.Index,
			Original:  lines[rel].body,
			Corrected: fixed,
		})
	}
	conf := parsed.Confidence
	if conf != "high" && conf != "medium" && conf != "low" {
		conf = "high"
	}
	return valid, conf
}

func isUsableAIProvider(provider *models.AIProviderConfig) bool {
	if provider == nil || !provider.IsEnabled {
		return false
	}
	return strings.TrimSpace(provider.BaseURL) != "" &&
		strings.TrimSpace(provider.APIKey) != "" &&
		strings.TrimSpace(provider.APIKey) != "ogw_live_your_key_here" &&
		strings.TrimSpace(provider.Model) != ""
}

// flexibleSummaryList — đọc một trường danh sách trong JSON của AI một cách
// khoan dung (finding AI-01): model thật có thể trả mảng chuỗi, mảng object,
// một object đơn, null hoặc thiếu hẳn. Mọi hình dạng trên đều được chuẩn hoá về
// []string; chỉ dữ liệu không đọc được mới gây lỗi.
type flexibleSummaryList []string

func (l *flexibleSummaryList) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		*l = nil
		return nil
	}
	switch trimmed[0] {
	case '"':
		var single string
		if err := json.Unmarshal(data, &single); err != nil {
			return err
		}
		*l = flexibleSummaryList{single}
		return nil
	case '{':
		*l = nil
		if item := summaryItemText(data); item != "" {
			*l = flexibleSummaryList{item}
		}
		return nil
	}

	var raw []json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	out := make(flexibleSummaryList, 0, len(raw))
	for _, item := range raw {
		text := summaryItemText(item)
		if text != "" {
			out = append(out, text)
		}
	}
	*l = out
	return nil
}

// summaryItemText — lấy phần nội dung của một phần tử bất kỳ trong mảng.
func summaryItemText(raw json.RawMessage) string {
	item := strings.TrimSpace(string(raw))
	if item == "" || item == "null" {
		return ""
	}
	switch item[0] {
	case '"':
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return ""
		}
		return strings.TrimSpace(s)
	case '{':
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(raw, &obj); err != nil {
			return ""
		}
		pick := func(keys ...string) string {
			for _, key := range keys {
				for k, v := range obj {
					if !strings.EqualFold(k, key) {
						continue
					}
					var s string
					if err := json.Unmarshal(v, &s); err == nil && strings.TrimSpace(s) != "" {
						return strings.TrimSpace(s)
					}
				}
			}
			return ""
		}
		body := pick("text", "task", "content", "point", "title", "claim", "value", "summary", "decision", "action", "item")
		if body == "" {
			// Object không có khoá quen thuộc: lấy giá trị chuỗi đầu tiên để
			// không đánh mất nội dung model đã trả về.
			for _, v := range obj {
				var s string
				if err := json.Unmarshal(v, &s); err == nil && strings.TrimSpace(s) != "" {
					body = strings.TrimSpace(s)
					break
				}
			}
		}
		if body == "" {
			return ""
		}
		// Giữ người phụ trách/hạn ở dạng "Việc: ... | Người phụ trách: ..." để
		// ParseActionItemText phía sau vẫn đọc được đủ trường.
		parts := []string{body}
		if assignee := pick("assignee", "owner", "người phụ trách", "nguoi phu trach"); assignee != "" {
			parts = append(parts, "Người phụ trách: "+assignee)
		}
		if due := pick("due", "deadline", "hạn", "han"); due != "" {
			parts = append(parts, "Hạn: "+due)
		}
		return strings.Join(parts, " | ")
	default:
		return strings.TrimSpace(item)
	}
}

// extractJSONObject — lấy object JSON đầu tiên trong phản hồi, bỏ qua rào ```
// / ~~~ và lời dẫn trước/sau. Quét có tính đến chuỗi và ký tự escape để dấu
// ngoặc nằm trong nội dung không làm lệch phép đếm.
func extractJSONObject(content string) (string, bool) {
	start := strings.IndexByte(content, '{')
	if start < 0 {
		return "", false
	}
	depth := 0
	inString := false
	escaped := false
	for i := start; i < len(content); i++ {
		c := content[i]
		if inString {
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return content[start : i+1], true
			}
		}
	}
	return "", false
}

func parseMeetingAISummary(content string, segCount int) (*MeetingAISummary, error) {
	raw, ok := extractJSONObject(content)
	if !ok {
		return nil, errors.New("không tìm thấy JSON trong phản hồi của AI")
	}

	var payload struct {
		Overview    string              `json:"overview"`
		KeyPoints   flexibleSummaryList `json:"key_points"`
		Decisions   flexibleSummaryList `json:"decisions"`
		ActionItems flexibleSummaryList `json:"action_items"`
		Citations   []SummaryCitation   `json:"citations"`
	}
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return nil, fmt.Errorf("không parse được JSON summary từ AI: %w", err)
	}

	summary := MeetingAISummary{
		Overview:    strings.TrimSpace(payload.Overview),
		KeyPoints:   compactStrings(payload.KeyPoints, 20),
		Decisions:   compactStrings(payload.Decisions, 20),
		ActionItems: compactStrings(payload.ActionItems, 30),
		Citations:   filterCitations(payload.Citations, segCount),
	}
	if summary.Overview == "" && len(summary.KeyPoints) == 0 && len(summary.Decisions) == 0 && len(summary.ActionItems) == 0 {
		return nil, errors.New("AI summary không có nội dung")
	}
	return &summary, nil
}

// filterCitations — lọc CẤU TRÚC trích dẫn do model trả về.
//
// Không cắt theo số dòng nữa (W08): chỉ số đoạn do model trả về nằm trong không
// gian chỉ số của BẢNG ĐOẠN (segments), còn số dòng của đoạn văn bản chỉ là con
// số gần đúng — cắt theo số dòng đã làm mất sạch trích dẫn đúng. Việc đối chiếu
// thật (câu trích có tồn tại trong đoạn đó không) do VerifyCitations làm khi lưu
// biên bản, và mọi trích dẫn bị từ chối đều được đếm vào "cần xem lại".
func filterCitations(cites []SummaryCitation, segCount int) []SummaryCitation {
	result := make([]SummaryCitation, 0, len(cites))
	for _, c := range cites {
		c.Claim = strings.TrimSpace(c.Claim)
		c.Quote = strings.TrimSpace(c.Quote)
		if c.Claim == "" || c.Quote == "" {
			continue
		}
		if c.SegmentIndex < 0 {
			continue
		}
		result = append(result, c)
		if len(result) >= 30 {
			break
		}
	}
	return result
}

func countNonEmptyLines(text string) int {
	n := 0
	for _, ln := range strings.Split(text, "\n") {
		if strings.TrimSpace(ln) != "" {
			n++
		}
	}
	return n
}

func numberedLines(text string) string {
	var sb strings.Builder
	i := 0
	for _, ln := range strings.Split(text, "\n") {
		line := strings.TrimSpace(ln)
		if line == "" {
			continue
		}
		// Dòng đã có số đoạn (do AITranscriptWithSegmentIndex sinh ra) thì GIỮ
		// NGUYÊN số đó — chỉ số phải trùng với chỉ số đoạn trong bảng segments.
		if _, ok := leadingSegmentIndex(line); ok {
			sb.WriteString(line + "\n")
			continue
		}
		fmt.Fprintf(&sb, "[%d] %s\n", i, line)
		i++
	}
	return strings.TrimRight(sb.String(), "\n")
}

// leadingSegmentIndex — đọc số đoạn ở đầu dòng dạng "[12] ...".
func leadingSegmentIndex(line string) (int, bool) {
	if !strings.HasPrefix(line, "[") {
		return 0, false
	}
	end := strings.Index(line, "]")
	if end < 2 {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimSpace(line[1:end]))
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

// normalizeTranscriptLines — gộp khoảng trắng trong từng dòng, giữ xuống dòng.
func normalizeTranscriptLines(text string) string {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		if collapsed := strings.Join(strings.Fields(line), " "); collapsed != "" {
			out = append(out, collapsed)
		}
	}
	return strings.Join(out, "\n")
}

func compactStrings(values []string, max int) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		result = append(result, value)
		if len(result) >= max {
			break
		}
	}
	return result
}

func limitRunes(value string, max int) string {
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return string(runes[:max]) + "..."
}

// MeetingInsight — một cảnh báo/gợi ý điều hành của thư ký chủ động.
// Kind: no_action_items | repetition | time_check | agenda_hint.
type MeetingInsight struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}

// AnalyzeMeetingPulse — AI đọc dồn tích turn summaries và phát hiện vấn đề
// điều hành (thiếu action item, nội dung lặp, đã họp lâu...). Trả về tối đa
// 2 insight; danh sách rỗng = không có gì đáng nói (không phải lỗi).
func (s *AIService) AnalyzeMeetingPulse(ctx context.Context, userID uint, title, summariesJoined string) ([]MeetingInsight, error) {
	if s == nil || s.providers == nil {
		return nil, errors.New("dịch vụ AI chưa được khởi tạo")
	}
	provider, err := s.providers.GetDefaultProvider(userID)
	if err != nil || !isUsableAIProvider(provider) {
		return nil, NewConfigFailure("phân tích nhịp cuộc họp", "")
	}

	summariesJoined = limitRunes(strings.Join(strings.Fields(summariesJoined), " "), 12000)
	if summariesJoined == "" {
		return nil, nil
	}

	systemPrompt := strings.Join([]string{
		"Bạn là thư ký chủ động trong cuộc họp tiếng Việt: quan sát diễn biến và cảnh báo cho người chủ trì.",
		"Dựa CHỈ trên các tóm tắt lượt phát biểu đã cho, phát hiện tối đa 2 vấn đề đáng chú ý:",
		"kind=no_action_items nếu chưa thấy việc cần làm nào được chốt sau nhiều lượt nói;",
		"kind=repetition nếu cùng một nội dung/vấn đề bị nhắc lại nhiều lượt không đi tới kết luận;",
		"kind=time_check nếu cuộc họp kéo dài nhưng thiếu quyết định;",
		"kind=agenda_hint để gợi ý chủ trì chốt dồn hoặc quay về chương trình.",
		"Không suy diễn, không bịa số liệu, mỗi text tối đa 2 câu, ngắn và cụ thể.",
		"Trả về CHỈ JSON hợp lệ: {\"insights\":[{\"kind\":\"...\",\"text\":\"...\"}]}. Không có gì đáng nói thì trả {\"insights\":[]}.",
	}, "\n")

	userPrompt := fmt.Sprintf("Cuộc họp: %s\n\nCác tóm tắt lượt phát biểu:\n%s", title, summariesJoined)
	payload := chatCompletionRequest{
		Model: provider.Model,
		Messages: []chatMessage{
			{Role: "system", Content: systemPrompt},
			{Role: "user", Content: userPrompt},
		},
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, OpenAICompatibleChatURL(provider.BaseURL), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+provider.APIKey)

	resp, err := s.doCall(ctx, req, userID)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("AI provider HTTP %d: %s", resp.StatusCode, limitRunes(string(respBody), 300))
	}

	var parsed chatCompletionResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return nil, err
	}
	if len(parsed.Choices) == 0 {
		return nil, errors.New("AI provider trả về response rỗng")
	}

	content := strings.TrimSpace(parsed.Choices[0].Message.Content)
	content = strings.TrimPrefix(content, "```json")
	content = strings.TrimPrefix(content, "```")
	content = strings.TrimSuffix(content, "```")
	content = strings.TrimSpace(content)

	var out struct {
		Insights []MeetingInsight `json:"insights"`
	}
	if err := json.Unmarshal([]byte(content), &out); err != nil {
		return nil, fmt.Errorf("không parse được JSON insights từ AI: %w", err)
	}
	result := make([]MeetingInsight, 0, len(out.Insights))
	for _, ins := range out.Insights {
		ins.Kind = strings.TrimSpace(ins.Kind)
		ins.Text = strings.TrimSpace(ins.Text)
		if ins.Text == "" {
			continue
		}
		result = append(result, ins)
		if len(result) >= 2 {
			break
		}
	}
	return result, nil
}
