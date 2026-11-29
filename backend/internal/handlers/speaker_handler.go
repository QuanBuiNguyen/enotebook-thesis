package handlers

import (
	"encoding/json"
	"fmt"
	"html"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v2"
)

// Giọng mẫu (speaker voiceprint) — đăng ký trước giọng của người thường dự họp
// để hệ thống tự gán tên khi nhận dạng.
//
// Khác với nút "lưu giọng" trong màn hình cuộc họp (chỉ lưu được từ một cuộc đã
// tách người nói xong), màn hình này cho phép:
//   - ghi âm trực tiếp trên trình duyệt (MediaRecorder), hoặc
//   - tải lên một tệp ghi âm ngắn có sẵn (wav/mp3/m4a/ogg/webm…).
//
// Hệ thống đang dùng HAI không gian đặc trưng: đường tải tệp so khớp bằng
// pyannote (transcript.Speakers), đường realtime so khớp bằng ECAPA
// (StreamingDiarization) — nên mỗi mẫu được lưu vào CẢ HAI không gian để hồ sơ
// dùng được ở cả hai đường.

const speakerSampleMaxBytes = 25 << 20 // 25 MB

var speakerSampleExts = map[string]bool{
	".wav":  true,
	".mp3":  true,
	".m4a":  true,
	".aac":  true,
	".ogg":  true,
	".oga":  true,
	".opus": true,
	".webm": true,
	".flac": true,
	".mp4":  true,
}

// speakerSampleResponse — phản hồi của dịch vụ STT /speaker_embedding.
type speakerSampleResponse struct {
	DurationS float64   `json:"duration_s"`
	RMS       float64   `json:"rms"`
	ECAPA     []float64 `json:"ecapa"`
	Pyannote  []float64 `json:"pyannote"`
	Error     string    `json:"error"`
}

func allowedSpeakerSampleName(name string) bool {
	return speakerSampleExts[strings.ToLower(filepath.Ext(name))]
}

// speakerAlert — thẻ thông báo trong màn hình (thành công/lỗi).
func speakerAlert(kind, message string) string {
	if kind == "success" {
		return fmt.Sprintf(`<div class="alert-success">%s</div>`, html.EscapeString(message))
	}
	return fmt.Sprintf(`<div class="alert-error">%s</div>`, html.EscapeString(message))
}

// ListSpeakers — GET /api/speakers: danh sách hồ sơ giọng mẫu của đơn vị (mảnh HTMX).
func (h *MeetingHandler) ListSpeakers(c *fiber.Ctx) error {
	return c.SendString(h.renderSpeakerProfiles(currentOrgID(c), ""))
}

// DeleteSpeakerProfile — DELETE /api/speakers/:id: xoá hồ sơ giọng mẫu của đơn vị.
// Xoá cả vector trong kho (Chroma) lẫn bản ghi trong CSDL; các cuộc họp đã gán tên
// trước đó giữ nguyên (tên đã lưu trong biên bản của cuộc họp, không phải tham chiếu).
func (h *MeetingHandler) DeleteSpeakerProfile(c *fiber.Ctx) error {
	orgID := currentOrgID(c)
	if h.speakerMemory == nil {
		return c.SendString(speakerAlert("error", "Tính năng giọng mẫu chưa bật trên máy chủ."))
	}
	id, err := strconv.Atoi(c.Params("id"))
	if err != nil || id <= 0 {
		return c.SendString(speakerAlert("error", "Hồ sơ không hợp lệ."))
	}
	if err := h.speakerMemory.DeleteProfile(uint(id), orgID); err != nil {
		log.Printf("xoá hồ sơ giọng mẫu %d thất bại: %v", id, err)
		return c.SendString(speakerAlert("error", "Không xoá được hồ sơ (có thể đã bị xoá trước đó).") +
			h.renderSpeakerProfiles(orgID, ""))
	}
	return c.SendString(speakerAlert("success", "Đã xoá hồ sơ giọng mẫu.") + h.renderSpeakerProfiles(orgID, ""))
}

// EnrollSpeakerSample — POST /api/speakers/enroll-sample: đăng ký giọng mẫu từ
// một tệp ghi âm (multipart: name + file).
func (h *MeetingHandler) EnrollSpeakerSample(c *fiber.Ctx) error {
	orgID := currentOrgID(c)
	if h.speakerMemory == nil {
		return c.SendString(speakerAlert("error", "Tính năng giọng mẫu chưa bật trên máy chủ."))
	}

	name := strings.TrimSpace(c.FormValue("name"))
	if name == "" {
		return c.SendString(speakerAlert("error", "Cần nhập tên người trước khi lưu."))
	}
	if len([]rune(name)) > 60 {
		return c.SendString(speakerAlert("error", "Tên quá dài (tối đa 60 ký tự)."))
	}

	fh, err := c.FormFile("file")
	if err != nil || fh == nil {
		return c.SendString(speakerAlert("error", "Chưa chọn tệp ghi âm — tải tệp lên hoặc ghi âm trực tiếp."))
	}
	if fh.Size > speakerSampleMaxBytes {
		return c.SendString(speakerAlert("error", "Tệp quá lớn (tối đa 25 MB)."))
	}
	if !allowedSpeakerSampleName(fh.Filename) {
		return c.SendString(speakerAlert("error", "Định dạng chưa hỗ trợ — dùng wav, mp3, m4a, ogg, flac hoặc webm."))
	}

	resp, err := h.forwardSampleToPython(fh, "speaker_embedding")
	if err != nil {
		return c.SendString(speakerAlert("error", "Không gọi được dịch vụ nhận dạng giọng nói."))
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))

	var parsed speakerSampleResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return c.SendString(speakerAlert("error", fmt.Sprintf("Dịch vụ nhận dạng trả dữ liệu không hợp lệ (HTTP %d).", resp.StatusCode)))
	}
	if parsed.Error != "" {
		return c.SendString(speakerAlert("error", parsed.Error))
	}
	if len(parsed.Pyannote) == 0 && len(parsed.ECAPA) == 0 {
		return c.SendString(speakerAlert("error", "Không trích được đặc trưng giọng từ mẫu này."))
	}

	// Ưu tiên không gian pyannote (đường tải tệp); thiếu thì lưu ECAPA (realtime).
	primary := parsed.Pyannote
	sourceLabel := "sample"
	if len(primary) == 0 {
		primary = parsed.ECAPA
		sourceLabel = "sample_ecapa"
	}
	profile, _, err := h.speakerMemory.Enroll(orgID, currentUserID(c), 0, name, sourceLabel, primary)
	if err != nil {
		return c.SendString(speakerAlert("error", "Không lưu được hồ sơ giọng mẫu."))
	}
	// Lưu nốt không gian còn lại để hồ sơ dùng được ở cả hai đường.
	if len(parsed.Pyannote) > 0 && len(parsed.ECAPA) > 0 {
		if err := h.speakerMemory.AddEmbedding(profile.ID, orgID, 0, "sample_ecapa", parsed.ECAPA); err != nil {
			log.Printf("speaker sample: thêm ECAPA thất bại (profile %d): %v", profile.ID, err)
		}
	}

	note := fmt.Sprintf("Đã lưu giọng mẫu cho %s (%.1f giây tiếng nói).", name, parsed.DurationS)
	return c.SendString(speakerAlert("success", note) + h.renderSpeakerProfiles(orgID, name))
}

// BackfillRealtimeEmbedding — POST /api/speakers/:id/backfill-realtime.
//
// Bổ sung không gian đặc trưng ECAPA (đường ghi âm trực tiếp) cho hồ sơ CŨ chỉ có vector
// pyannote: lấy đoạn người đó nói theo biên bản của cuộc họp còn lưu tệp audio, nhờ dịch vụ
// STT trích ECAPA (cắt đúng khoảng thời gian), rồi lưu vector trung bình.
func (h *MeetingHandler) BackfillRealtimeEmbedding(c *fiber.Ctx) error {
	orgID := currentOrgID(c)
	if h.speakerMemory == nil {
		return c.SendString(speakerAlert("error", "Tính năng giọng mẫu chưa bật trên máy chủ."))
	}
	id, err := strconv.Atoi(c.Params("id"))
	if err != nil || id <= 0 {
		return c.SendString(speakerAlert("error", "Hồ sơ không hợp lệ."))
	}

	segs, err := h.speakerMemory.ProfileVoiceSegments(orgID, uint(id), 3, 2.0)
	if err != nil || len(segs) == 0 {
		return c.SendString(speakerAlert("error",
			"Không tìm thấy đoạn nói nào của hồ sơ trong các cuộc họp còn lưu tệp ghi âm — hãy đăng ký lại giọng mẫu bằng ghi âm trực tiếp.") +
			h.renderSpeakerProfiles(orgID, ""))
	}

	var vectors [][]float64
	seconds := 0.0
	for _, sg := range segs {
		path, name, err := h.speakerMemory.MeetingAudioFile(sg.MeetingID)
		if err != nil {
			continue
		}
		parsed, err := h.forwardLocalAudioToPython(path, name, map[string]string{
			"start_s": strconv.FormatFloat(sg.Start, 'f', 2, 64),
			"end_s":   strconv.FormatFloat(sg.End, 'f', 2, 64),
		}, "speaker_embedding")
		if err != nil {
			log.Printf("bổ sung giọng realtime: đoạn %.1f-%.1f giây thất bại: %v", sg.Start, sg.End, err)
			continue
		}
		if len(parsed.ECAPA) == 0 {
			continue
		}
		vectors = append(vectors, parsed.ECAPA)
		seconds += sg.End - sg.Start
	}
	if len(vectors) == 0 {
		return c.SendString(speakerAlert("error", "Không trích được đặc trưng giọng từ các đoạn đã tìm thấy.") +
			h.renderSpeakerProfiles(orgID, ""))
	}

	mean := meanVector(vectors)
	if len(mean) == 0 {
		return c.SendString(speakerAlert("error", "Vector bổ sung không hợp lệ.") + h.renderSpeakerProfiles(orgID, ""))
	}
	if err := h.speakerMemory.AddEmbedding(uint(id), orgID, segs[0].MeetingID, "backfill-realtime", mean); err != nil {
		log.Printf("bổ sung giọng realtime cho hồ sơ %d thất bại: %v", id, err)
		return c.SendString(speakerAlert("error", "Không lưu được vector bổ sung.") + h.renderSpeakerProfiles(orgID, ""))
	}
	note := fmt.Sprintf("Đã bổ sung giọng cho ghi âm trực tiếp (%d đoạn, %.1f giây tiếng nói).", len(vectors), seconds)
	return c.SendString(speakerAlert("success", note) + h.renderSpeakerProfiles(orgID, ""))
}

// forwardLocalAudioToPython — gửi một tệp audio trong kho lên dịch vụ STT kèm trường phụ.
func (h *MeetingHandler) forwardLocalAudioToPython(path, filename string, fields map[string]string, endpoint string) (*speakerSampleResponse, error) {
	src, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer src.Close()

	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	go func() {
		for k, v := range fields {
			if err := mw.WriteField(k, v); err != nil {
				pw.CloseWithError(err)
				return
			}
		}
		part, partErr := mw.CreateFormFile("file", filename)
		if partErr != nil {
			pw.CloseWithError(partErr)
			return
		}
		if _, err := io.Copy(part, src); err != nil {
			pw.CloseWithError(err)
			return
		}
		pw.CloseWithError(mw.Close())
	}()

	req, err := http.NewRequest(http.MethodPost, fmt.Sprintf("%s/%s", h.sttClient.ServiceURL, endpoint), pr)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := h.httpClient.Do(req)
	if err != nil {
		_ = pw.Close()
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))

	var parsed speakerSampleResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	if parsed.Error != "" {
		return nil, fmt.Errorf("%s", parsed.Error)
	}
	return &parsed, nil
}

// meanVector — trung bình cộng theo từng chiều (bỏ qua vector khác số chiều).
func meanVector(vectors [][]float64) []float64 {
	dims := 0
	for _, v := range vectors {
		if len(v) > dims {
			dims = len(v)
		}
	}
	if dims == 0 {
		return nil
	}
	sum := make([]float64, dims)
	n := 0
	for _, v := range vectors {
		if len(v) != dims {
			continue
		}
		for i, x := range v {
			sum[i] += x
		}
		n++
	}
	if n == 0 {
		return nil
	}
	for i := range sum {
		sum[i] /= float64(n)
	}
	return sum
}

// renderSpeakerProfiles — mảnh danh sách hồ sơ giọng mẫu của đơn vị.
func (h *MeetingHandler) renderSpeakerProfiles(orgID uint, justSaved string) string {
	if h.speakerMemory == nil {
		return `<p class="text-dim text-sm">Tính năng giọng mẫu chưa bật trên máy chủ.</p>`
	}
	profiles, err := h.speakerMemory.ListProfiles(orgID)
	if err != nil {
		return `<p class="text-dim text-sm">Không đọc được danh sách hồ sơ giọng mẫu.</p>`
	}
	spaces, _ := h.speakerMemory.ProfileSpaces(orgID)
	if len(profiles) == 0 {
		return `<p class="text-dim text-sm">Chưa có hồ sơ giọng mẫu nào. Đăng ký bên trên để hệ thống tự gán tên khi họp.</p>`
	}

	var b strings.Builder
	fmt.Fprintf(&b, `<p class="card-label mb-2">Hồ sơ đã lưu (%d)</p>`, len(profiles))
	for _, p := range profiles {
		badge := ""
		if justSaved != "" && strings.EqualFold(strings.TrimSpace(p.DisplayName), strings.TrimSpace(justSaved)) {
			badge = ` <span class="tag tag-sm">vừa lưu</span>`
		}
		sp := spaces[p.ID]
		fileMark, realtimeMark := "✓", "✓"
		if sp.File == 0 {
			fileMark = "✗"
		}
		backfill := ""
		if sp.Realtime == 0 {
			realtimeMark = "✗"
			backfill = fmt.Sprintf(`<button hx-post="/api/speakers/%d/backfill-realtime" hx-target="#voiceprint-list" hx-swap="innerHTML" hx-confirm="Bổ sung giọng cho ghi âm trực tiếp từ biên bản cuộc họp đã có? (cần còn tệp ghi âm gốc)" class="btn-icon-sm btn-no-border" title="Bổ sung giọng cho ghi âm trực tiếp"><i aria-hidden='true' class="fas fa-microphone-alt text-xs"></i></button>`, p.ID)
		}
		fmt.Fprintf(&b, `<div class="flex items-center justify-between border-t pt-2" style="margin-top:0.5rem">
			<div><p class="fw-700">%s%s</p><p class="text-dim text-xs">Lưu ngày %s</p></div>
			<div class="flex items-center gap-2">
				<span class="tag tag-sm" title="Dùng khi tải tệp ghi âm lên">tệp %s</span>
				<span class="tag tag-sm" title="Dùng khi ghi âm trực tiếp">realtime %s</span>
				%s<button hx-delete="/api/speakers/%d" hx-target="#voiceprint-list" hx-swap="innerHTML" hx-confirm="Xoá hồ sơ giọng mẫu %s? Các cuộc họp đã gán tên trước đó giữ nguyên." class="btn-icon-sm btn-no-border" title="Xoá hồ sơ"><i aria-hidden='true' class="fas fa-trash-alt text-xs"></i></button>
			</div>
		</div>`, html.EscapeString(p.DisplayName), badge, vnTime(p.CreatedAt).Format("02/01/2006 15:04"), fileMark, realtimeMark, backfill, p.ID, html.EscapeString(p.DisplayName))
	}
	return b.String()
}

// forwardSampleToPython — gửi một tệp ghi âm mẫu sang dịch vụ STT (multipart).
func (h *MeetingHandler) forwardSampleToPython(fh *multipart.FileHeader, endpoint string) (*http.Response, error) {
	src, err := fh.Open()
	if err != nil {
		return nil, err
	}
	defer src.Close()

	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	go func() {
		part, partErr := mw.CreateFormFile("file", fh.Filename)
		if partErr != nil {
			pw.CloseWithError(partErr)
			return
		}
		if _, err := io.Copy(part, src); err != nil {
			pw.CloseWithError(err)
			return
		}
		pw.CloseWithError(mw.Close())
	}()

	req, err := http.NewRequest(http.MethodPost, fmt.Sprintf("%s/%s", h.sttClient.ServiceURL, endpoint), pr)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := h.httpClient.Do(req)
	if err != nil {
		_ = pw.Close()
		return nil, err
	}
	return resp, nil
}
