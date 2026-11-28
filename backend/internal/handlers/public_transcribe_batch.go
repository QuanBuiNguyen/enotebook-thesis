package handlers

import (
	"fmt"
	"mime/multipart"
	"time"

	"github.com/gofiber/fiber/v2"
)

// publicFileResult — kết quả của MỘT tệp trong một lượt gọi.
type publicFileResult struct {
	Filename        string          `json:"filename"`
	Status          string          `json:"status"`
	DurationSec     float64         `json:"duration_sec"`
	AsrMs           int64           `json:"asr_ms"`
	PostMs          int64           `json:"post_ms"`
	Punctuated      bool            `json:"punctuated"`
	Words           int             `json:"words"`
	WordsChanged    int             `json:"words_changed"`
	Batches         int             `json:"batches"`
	BatchesRejected int             `json:"batches_rejected"`
	Text            string          `json:"text"`
	Segments        []publicSegment `json:"segments"`
	Error           string          `json:"error,omitempty"`
}

// collectFiles — nhận cả `file` (một hoặc nhiều lần) và `files` (nhiều lần) để client cũ và mới đều chạy.
func collectFiles(c *fiber.Ctx) ([]*multipart.FileHeader, error) {
	form, err := c.MultipartForm()
	if err != nil {
		return nil, err
	}
	var out []*multipart.FileHeader
	for _, key := range []string{"file", "files"} {
		out = append(out, form.File[key]...)
	}
	return out, nil
}

// processOne — nhận dạng + thêm dấu câu cho MỘT tệp. Không đụng tới Fiber ctx ⇒ chạy song song được.
func (h *PublicTranscribeHandler) processOne(fh *multipart.FileHeader, lang string, wantPunct bool) publicFileResult {
	res := publicFileResult{Filename: fh.Filename, Status: "succeeded"}

	started := time.Now()
	asr, err := h.callASR(fh, lang)
	res.AsrMs = time.Since(started).Milliseconds()
	if err != nil {
		res.Status = "failed"
		res.Error = err.Error()
		return res
	}
	if len(asr.Results) == 0 {
		res.Status = "failed"
		res.Error = "dịch vụ ASR không trả kết quả"
		return res
	}
	item := asr.Results[0]
	res.DurationSec = item.DurationSec
	res.Segments = item.Segments
	res.Text = item.Transcript

	if !wantPunct {
		return res
	}
	text, stats, postMs := h.addPunctuation(item.Segments)
	res.Text = text
	res.Punctuated = true
	res.PostMs = postMs
	res.Words = stats.Words
	res.WordsChanged = stats.Changed
	res.Batches = stats.Batches
	res.BatchesRejected = stats.Rejected
	return res
}

// writeResponses — MẶC ĐỊNH chỉ trả văn bản; `?debug=1` mới trả đủ số đo và segments.
//
// Một tệp:  {"text": "…", "duration_sec": 142.0}
// Nhiều tệp: {"results": [{"filename": "a.wav", "text": "…"}, …]}
func writeResponses(c *fiber.Ctx, results []publicFileResult, debug bool) error {
	if len(results) == 1 {
		r := results[0]
		if r.Status != "succeeded" {
			return c.Status(fiber.StatusBadGateway).JSON(fiber.Map{"error": r.Error})
		}
		if debug {
			return c.JSON(fiber.Map{
				"text": r.Text, "duration_sec": r.DurationSec, "asr_ms": r.AsrMs,
				"post_ms": r.PostMs, "punctuated": r.Punctuated, "words": r.Words,
				"words_changed": r.WordsChanged, "batches": r.Batches,
				"batches_rejected": r.BatchesRejected, "segments": r.Segments,
			})
		}
		return c.JSON(fiber.Map{"text": r.Text, "duration_sec": r.DurationSec})
	}

	if debug {
		ok := 0
		for _, r := range results {
			if r.Status == "succeeded" {
				ok++
			}
		}
		code := fiber.StatusOK
		if ok == 0 {
			code = fiber.StatusBadGateway
		}
		return c.Status(code).JSON(fiber.Map{
			"status": fmt.Sprintf("succeeded %d/%d", ok, len(results)),
			"count":  len(results), "results": results,
		})
	}

	// Gọn: chỉ tên tệp + văn bản (hoặc lỗi) — đủ để đối tác lưu/đối chiếu.
	out := make([]fiber.Map, 0, len(results))
	for _, r := range results {
		item := fiber.Map{"filename": r.Filename, "text": r.Text}
		if r.Status != "succeeded" {
			item["error"] = r.Error
		}
		out = append(out, item)
	}
	return c.JSON(fiber.Map{"results": out})
}
