package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/gofiber/fiber/v2"
)

// PublicTranscribeHandler — MỘT đầu API cho hệ thống ngoài (crawl/batch):
//
//	POST /api/v1/transcribe   (multipart: file, tuỳ chọn language, punctuate)
//
// Không tạo cuộc họp, không ghi lịch sử. Backend gọi dịch vụ ASR rồi tự thêm dấu câu bằng LLM nội bộ
// (có cổng kiểm chứng từ-đổi). Người dùng cuối chỉ cần gửi tệp và nhận văn bản.
type PublicTranscribeHandler struct {
	sttURL   string
	llmURL   string
	llmModel string
	llmKey   string
	client   *http.Client
	llm      *http.Client
}

// publicASRFields — bộ tham số đã đo là tốt nhất cho crawl (xem docs/api-stt-khong-token-*.md §9):
// tắt tách người nói (nhãn nhấp nháy), bật khử nhiễu quang phổ, chunk dài.
var publicASRFields = [][2]string{
	{"use_enhancement", "true"},
	{"use_vad", "true"},
	{"use_dedup", "true"},
	{"use_diarization", "false"},
	{"punctuation", "true"},
	{"use_postprocess", "false"},
	{"chunk_size", "10.0"},
	{"min_chunk_size", "3.5"},
	{"chunk_overlap", "1.0"},
	{"silence_threshold", "0.3"},
	{"vad_threshold", "0.30"},
}

const (
	publicLLMPrompt = "Bạn là công cụ thêm dấu câu cho văn bản tiếng Việt của hệ thống nhận dạng giọng nói. " +
		"QUY TẮC BẮT BUỘC: chỉ thêm dấu câu (. , ? !) và viết hoa đầu câu / viết hoa tên riêng. " +
		"TUYỆT ĐỐI không thêm, bớt, đổi hay sửa từ nào — kể cả từ sai, từ đệm, từ lặp. " +
		"Trả về DUY NHẤT văn bản đã có dấu câu.\n\nVĂN BẢN:\n"
	publicLLMPromptStrict = "Bạn là công cụ thêm dấu câu cho văn bản tiếng Việt của hệ thống nhận dạng giọng nói. " +
		"Chỉ thêm dấu câu và viết hoa đầu câu / tên riêng. GIỮ NGUYÊN từ đệm, từ lặp, từ sai và CÁCH VIẾT SỐ BẰNG CHỮ " +
		"(không đổi 'một mươi bảy' thành '17'). Không thêm, bớt, đổi từ nào. Trả về duy nhất văn bản đã có dấu câu.\n\nVĂN BẢN:\n"

	publicMaxBatchSegments = 4
	publicMaxBatchChars    = 1800
	// Số lô thêm dấu câu chạy SONG SONG. vLLM đang để --max-num-seqs 4 và cùng GPU với phòng họp
	// đang ghi âm ⇒ 3 là mức cân bằng đã đo (xem docs/api-crawl-mot-dau-*.md).
	publicLLMConcurrency = 4
	// Số TỆP xử lý song song trong một request nhiều tệp. ASR là GPU-bound ⇒ 2 là mức an toàn.
	publicFileConcurrency = 2
	publicMaxWordChange    = 0.02 // >2% số từ bị đổi ⇒ coi là model sửa nội dung, giữ bản gốc
	publicMinWordKeep      = 0.98 // mất >2% số từ ⇒ loại
)

// NewPublicTranscribeHandler — llmURL/llmKey/llmModel để trống thì endpoint trả văn bản thô (không thêm dấu).
func NewPublicTranscribeHandler(sttURL, llmURL, llmKey, llmModel string) *PublicTranscribeHandler {
	tr := &http.Transport{IdleConnTimeout: 90 * time.Second}
	h := &PublicTranscribeHandler{
		sttURL:   strings.TrimRight(sttURL, "/"),
		llmURL:   strings.TrimRight(llmURL, "/"),
		llmModel: llmModel,
		llmKey:   llmKey,
		client:   &http.Client{Transport: tr, Timeout: 30 * time.Minute},
		llm:      &http.Client{Transport: tr.Clone(), Timeout: 3 * time.Minute},
	}
	if h.llmModel == "" {
		h.llmModel = "enotebook-local"
	}
	return h
}

type publicSegment struct {
	Text  string  `json:"text"`
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

type asrFileResponse struct {
	Status            string  `json:"status"`
	ProcessingTimeSec float64 `json:"processing_time_sec"`
	DurationSec       float64 `json:"duration_sec"`
	Results           []struct {
		Filename    string          `json:"filename"`
		Transcript  string          `json:"transcript"`
		DurationSec float64         `json:"duration_sec"`
		Segments    []publicSegment `json:"segments"`
	} `json:"results"`
	Error string `json:"error"`
}

// Transcribe — POST /api/v1/transcribe (nhận 1 hoặc NHIỀU tệp trong cùng một request).
func (h *PublicTranscribeHandler) Transcribe(c *fiber.Ctx) error {
	files, err := collectFiles(c)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "multipart không đọc được: " + err.Error()})
	}
	if len(files) == 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "thiếu tệp — gửi trường 'file' (hoặc 'files' nếu gửi nhiều tệp)",
		})
	}
	for _, fh := range files {
		if sniffSignature(fh) == "" {
			return c.Status(fiber.StatusUnsupportedMediaType).JSON(fiber.Map{
				"error": "định dạng tệp không nhận diện được âm thanh (wav/mp3/ogg/flac/m4a/webm): " + fh.Filename,
			})
		}
	}

	lang := strings.TrimSpace(c.FormValue("language"))
	if lang == "" {
		lang = "vi"
	}
	wantPunct := c.Query("punctuate", "true") != "false" && h.llmURL != "" && h.llmKey != ""

	// Song song ở mức TỆP: mỗi tệp một luồng (tối đa publicFileConcurrency) để không dồn GPU;
	// trong mỗi tệp, bước thêm dấu câu lại chạy song song theo lô (publicLLMConcurrency).
	results := make([]publicFileResult, len(files))
	workers := publicFileConcurrency
	if workers > len(files) {
		workers = len(files)
	}
	var wg sync.WaitGroup
	jobs := make(chan int)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				results[i] = h.processOne(files[i], lang, wantPunct)
			}
		}()
	}
	for i := range files {
		jobs <- i
	}
	close(jobs)
	wg.Wait()

	return writeResponses(c, results, c.Query("debug") == "1")
}

func sniffSignature(fh *multipart.FileHeader) string {
	f, err := fh.Open()
	if err != nil {
		return ""
	}
	defer f.Close()
	head := make([]byte, 16)
	n, _ := io.ReadFull(f, head)
	return detectAudioSignature(head[:n])
}

func (h *PublicTranscribeHandler) callASR(fh *multipart.FileHeader, lang string) (*asrFileResponse, error) {
	src, err := fh.Open()
	if err != nil {
		return nil, err
	}
	defer src.Close()
	return h.callASRReader(fh.Filename, src, lang)
}

// callASRBytes — như callASR nhưng nguồn là byte trong bộ nhớ (lượt chốt của realtime).
func (h *PublicTranscribeHandler) callASRBytes(data []byte, filename, lang string) (*asrFileResponse, error) {
	return h.callASRReader(filename, bytes.NewReader(data), lang)
}

func (h *PublicTranscribeHandler) callASRReader(filename string, src io.Reader, lang string) (*asrFileResponse, error) {
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	go func() {
		part, partErr := mw.CreateFormFile("file", filename)
		if partErr != nil {
			pw.CloseWithError(partErr)
			return
		}
		if _, err := io.Copy(part, src); err != nil {
			pw.CloseWithError(err)
			return
		}
		if err := mw.WriteField("language", lang); err != nil {
			pw.CloseWithError(err)
			return
		}
		for _, kv := range publicASRFields {
			if err := mw.WriteField(kv[0], kv[1]); err != nil {
				pw.CloseWithError(err)
				return
			}
		}
		pw.CloseWithError(mw.Close())
	}()

	req, err := http.NewRequest(http.MethodPost, h.sttURL+"/transcribe_file", pr)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := h.client.Do(req)
	if err != nil {
		_ = pw.Close()
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	var out asrFileResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("phản hồi ASR không phải JSON (HTTP %d)", resp.StatusCode)
	}
	if resp.StatusCode >= 400 || out.Error != "" {
		msg := out.Error
		if msg == "" {
			msg = fmt.Sprintf("ASR trả HTTP %d", resp.StatusCode)
		}
		return nil, fmt.Errorf("%s", msg)
	}
	return &out, nil
}

type punctStats struct {
	Words    int `json:"words"`
	Changed  int `json:"changed"`
	Batches  int `json:"batches"`
	Rejected int `json:"rejected"`
}

// addPunctuation — thêm dấu câu theo lô, mỗi lô phải qua cổng kiểm chứng từ-đổi.
func (h *PublicTranscribeHandler) addPunctuation(segs []publicSegment) (string, punctStats, int64) {
	batches := splitBatches(segs, publicMaxBatchSegments, publicMaxBatchChars)
	stats := punctStats{Batches: len(batches)}
	started := time.Now()
	out := make([]string, 0, len(batches))

	for _, batch := range batches {
		stats.Words += len(normalizeWords(batch))
	}

	// Chạy SONG SONG nhưng ghi kết quả theo ĐÚNG chỉ số lô ⇒ thứ tự văn bản không đổi.
	type outcome struct {
		text     string
		changed  int
		rejected bool
	}
	results := make([]outcome, len(batches))
	workers := publicLLMConcurrency
	if workers > len(batches) {
		workers = len(batches)
	}
	var wg sync.WaitGroup
	jobs := make(chan int)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				batch := batches[i]
				got, ok := h.llmPunctuate(batch, publicLLMPrompt)
				if !ok || !wordChangeOK(batch, got) {
					if alt, ok2 := h.llmPunctuate(batch, publicLLMPromptStrict); ok2 && wordChangeOK(batch, alt) {
						got, ok = alt, true
					}
				}
				if !ok || !wordChangeOK(batch, got) {
					results[i] = outcome{text: batch, rejected: true} // giữ nguyên văn bản gốc của lô
					continue
				}
				results[i] = outcome{text: got,
					changed: wordEdits(normalizeWords(batch), normalizeWords(got))}
			}
		}()
	}
	for i := range batches {
		jobs <- i
	}
	close(jobs)
	wg.Wait()

	for _, r := range results {
		if r.rejected {
			stats.Rejected++
		}
		stats.Changed += r.changed
		out = append(out, r.text)
	}
	return strings.Join(out, "\n\n"), stats, time.Since(started).Milliseconds()
}

func splitBatches(segs []publicSegment, maxSegs, maxChars int) []string {
	var batches []string
	cur := ""
	n := 0
	for _, s := range segs {
		t := strings.TrimSpace(s.Text)
		if t == "" {
			continue
		}
		if cur != "" && (n >= maxSegs || len([]rune(cur))+1+len([]rune(t)) > maxChars) {
			batches = append(batches, cur)
			cur, n = t, 1
			continue
		}
		if cur == "" {
			cur = t
		} else {
			cur += " " + t
		}
		n++
	}
	if cur != "" {
		batches = append(batches, cur)
	}
	return batches
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model       string        `json:"model"`
	Temperature float64       `json:"temperature"`
	MaxTokens   int           `json:"max_tokens"`
	Messages    []chatMessage `json:"messages"`
}

func (h *PublicTranscribeHandler) llmPunctuate(text, prompt string) (string, bool) {
	body, err := json.Marshal(chatRequest{
		Model:       h.llmModel,
		Temperature: 0,
		MaxTokens:   2048,
		Messages:    []chatMessage{{Role: "user", Content: prompt + text}},
	})
	if err != nil {
		return "", false
	}
	req, err := http.NewRequest(http.MethodPost, h.llmURL+"/chat/completions", strings.NewReader(string(body)))
	if err != nil {
		return "", false
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+h.llmKey)
	resp, err := h.llm.Do(req)
	if err != nil {
		return "", false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", false
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content          string `json:"content"`
				ReasoningContent string `json:"reasoning_content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&out); err != nil || len(out.Choices) == 0 {
		return "", false
	}
	msg := out.Choices[0].Message
	got := strings.TrimSpace(msg.Content)
	if got == "" {
		got = strings.TrimSpace(msg.ReasoningContent)
	}
	return got, got != ""
}

// normalizeWords — chữ thường, bỏ dấu câu/ký hiệu, tách từ. Dùng cho cổng kiểm chứng.
func normalizeWords(s string) []string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(unicode.ToLower(r))
		} else {
			b.WriteRune(' ')
		}
	}
	return strings.Fields(b.String())
}

// wordEdits — khoảng cách sửa đổi mức TỪ (Levenshtein DP).
func wordEdits(a, b []string) int {
	n, m := len(a), len(b)
	if n == 0 {
		return m
	}
	prev := make([]int, m+1)
	cur := make([]int, m+1)
	for j := 0; j <= m; j++ {
		prev[j] = j
	}
	for i := 1; i <= n; i++ {
		cur[0] = i
		for j := 1; j <= m; j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			mn := prev[j] + 1
			if v := cur[j-1] + 1; v < mn {
				mn = v
			}
			if v := prev[j-1] + cost; v < mn {
				mn = v
			}
			cur[j] = mn
		}
		prev, cur = cur, prev
	}
	return prev[m]
}

// wordChangeOK — bản LLM có được dùng thay bản gốc không.
func wordChangeOK(orig, got string) bool {
	a, b := normalizeWords(orig), normalizeWords(got)
	if len(a) == 0 {
		return true
	}
	if float64(len(b)) < publicMinWordKeep*float64(len(a)) {
		return false
	}
	return float64(wordEdits(a, b)) <= publicMaxWordChange*float64(len(a))
}
