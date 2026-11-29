package handlers

import (
	"fmt"
	"html"
	"strconv"
	"strings"

	"cohere-stt-backend/internal/services"
	"github.com/gofiber/fiber/v2"
)

// W08 — lịch sử và so sánh phiên bản bản ghi.
//
// Hai tuyến:
//   GET /api/meetings/:id/revisions        — danh sách phiên bản
//   GET /api/meetings/:id/revisions/diff   — so sánh hai phiên bản (from, to)
//
// Mỗi tuyến trả HTML cho giao diện (HTMX) hoặc JSON khi `?format=json` / Accept:
// application/json — dùng cho phép kiểm sống, không phải viết hai bản logic.
//
// Quy ước truy cập giống các tuyến khác của cuộc họp: không có quyền và không tồn
// tại trả CÙNG một kết quả, để không lộ sự tồn tại của dữ liệu người khác.
// Với HTML: trả HTTP 200 kèm thẻ báo lỗi (HTMX không thay nội dung khi gặp 4xx,
// người dùng sẽ bấm mà không thấy gì xảy ra). Với JSON: trả đúng mã lỗi.

func revisionWantsJSON(c *fiber.Ctx) bool {
	return c.Query("format") == "json" || strings.Contains(c.Get("Accept"), "application/json")
}

func revisionSourceLabel(source string) string {
	switch source {
	case services.RevisionSourceASR:
		return "máy nhận dạng"
	case services.RevisionSourceCorrection:
		return "sửa tay"
	case services.RevisionSourceDocument:
		return "sửa theo tài liệu"
	case services.RevisionSourceImport:
		return "nhập vào"
	}
	if trimmed := strings.TrimSpace(source); trimmed != "" {
		return trimmed
	}
	return "không rõ nguồn"
}

// GetMeetingRevisions — danh sách phiên bản của bản ghi thuộc một cuộc họp.
func (h *MeetingHandler) GetMeetingRevisions(c *fiber.Ctx) error {
	id, _ := strconv.Atoi(c.Params("id"))
	meeting, err := h.getMeetingForCurrentUser(c, uint(id))
	if err != nil {
		if revisionWantsJSON(c) {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "không tìm thấy cuộc họp"})
		}
		return c.Status(fiber.StatusNotFound).Type("html").
			SendString(`<div class="revision-error">Không tìm thấy cuộc họp.</div>`)
	}

	revisions, err := services.NewTranscriptRevisionService(h.service.GetDB()).ListRevisions(meeting.ID)
	if err != nil {
		if revisionWantsJSON(c) {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "không đọc được phiên bản"})
		}
		return c.Status(fiber.StatusOK).Type("html").
			SendString(`<div class="revision-error">Không đọc được danh sách phiên bản. Thử lại sau.</div>`)
	}

	if revisionWantsJSON(c) {
		return c.JSON(fiber.Map{
			"meeting_id": meeting.ID,
			"count":      len(revisions),
			"revisions":  revisions,
		})
	}
	return c.Type("html").SendString(renderRevisionListHTML(int(meeting.ID), revisions))
}

// GetRevisionDiff — so sánh hai phiên bản. Mặc định: hai phiên bản mới nhất.
func (h *MeetingHandler) GetRevisionDiff(c *fiber.Ctx) error {
	id, _ := strconv.Atoi(c.Params("id"))
	meeting, err := h.getMeetingForCurrentUser(c, uint(id))
	if err != nil {
		if revisionWantsJSON(c) {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "không tìm thấy cuộc họp"})
		}
		return c.Status(fiber.StatusNotFound).Type("html").
			SendString(`<div class="revision-error">Không tìm thấy cuộc họp.</div>`)
	}

	service := services.NewTranscriptRevisionService(h.service.GetDB())
	revisions, err := service.ListRevisions(meeting.ID)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "không đọc được phiên bản"})
	}
	if len(revisions) < 2 {
		message := "Cuộc họp mới có một phiên bản bản ghi — chưa có gì để so sánh."
		if revisionWantsJSON(c) {
			return c.JSON(fiber.Map{"meeting_id": meeting.ID, "from": 0, "to": 0, "lines": []any{}, "note": message})
		}
		return c.Type("html").SendString(fmt.Sprintf(`<p class="revision-note">%s</p>`, html.EscapeString(message)))
	}

	from, _ := strconv.Atoi(c.Query("from"))
	to, _ := strconv.Atoi(c.Query("to"))
	if from <= 0 || to <= 0 || from == to {
		// Mặc định so hai phiên bản mới nhất (mới nhất là "to").
		to = revisions[0].Revision
		from = revisions[1].Revision
	}

	diff, err := service.W08DiffFromTo(meeting.ID, from, to)
	if err != nil {
		message := fmt.Sprintf("Không tìm thấy phiên bản #%d hoặc #%d trong cuộc họp này.", from, to)
		if revisionWantsJSON(c) {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": message})
		}
		return c.Status(fiber.StatusOK).Type("html").
			SendString(fmt.Sprintf(`<p class="revision-error">%s</p>`, html.EscapeString(message)))
	}

	if revisionWantsJSON(c) {
		return c.JSON(diff)
	}
	return c.Type("html").SendString(renderRevisionDiffHTML(diff))
}

// renderRevisionListHTML — danh sách phiên bản + ô chọn để so sánh.
func renderRevisionListHTML(meetingID int, revisions []services.RevisionInfo) string {
	var b strings.Builder
	b.WriteString(`<div class="revision-panel">`)
	if len(revisions) == 0 {
		b.WriteString(`<p class="revision-note">Chưa có phiên bản bản ghi nào. Phiên bản được ghi khi nội dung bản ghi thay đổi.</p></div>`)
		return b.String()
	}

	b.WriteString(`<table class="revision-table"><thead><tr>`)
	b.WriteString(`<th class="rev-col-num">#</th><th>Thời điểm</th><th>Nguồn</th><th class="rev-col-num">Đoạn</th><th>Ảnh chụp</th>`)
	b.WriteString(`</tr></thead><tbody>`)
	for _, revision := range revisions {
		rowClass := ""
		current := ""
		if revision.IsCurrent {
			rowClass = ` class="revision-current"`
			current = ` <span class="tag tag-primary text-xs">hiện tại</span>`
		}
		snapshot := `<span class="tag tag-primary text-xs">có</span>`
		if !revision.HasSnapshot {
			// Phiên bản ghi trước khi có ảnh chụp: nói thẳng, không hứa diff được.
			snapshot = `<span class="tag tag-muted text-xs">không có (bản cũ)</span>`
		}
		created := revision.CreatedAt
		createdLabel := "không rõ"
		if !created.IsZero() {
			createdLabel = vnTime(created).Format("15:04 02/01/2006")
		}
		fmt.Fprintf(&b, `<tr%s><td class="rev-col-num">#%d</td><td>%s</td><td>%s</td><td class="rev-col-num">%d</td><td>%s%s</td></tr>`,
			rowClass, revision.Revision, html.EscapeString(createdLabel),
			html.EscapeString(revisionSourceLabel(revision.Source)), revision.SegmentCount, snapshot, current)
	}
	b.WriteString(`</tbody></table>`)

	b.WriteString(fmt.Sprintf(
		`<form class="revision-compare" hx-get="/api/meetings/%d/revisions/diff" hx-target="#revision-diff" hx-swap="innerHTML" hx-indicator="#revision-spinner">`,
		meetingID))
	b.WriteString(`<label class="revision-pick">Từ phiên bản `)
	b.WriteString(`<select name="from" class="revision-select">`)
	for i, revision := range revisions {
		selected := ""
		if i == 1 || (len(revisions) == 1 && i == 0) {
			selected = ` selected`
		}
		fmt.Fprintf(&b, `<option value="%d"%s>#%d · %s</option>`,
			revision.Revision, selected, revision.Revision, html.EscapeString(revisionSourceLabel(revision.Source)))
	}
	b.WriteString(`</select></label>`)
	b.WriteString(`<label class="revision-pick">đến `)
	b.WriteString(`<select name="to" class="revision-select">`)
	for i, revision := range revisions {
		selected := ""
		if i == 0 {
			selected = ` selected`
		}
		fmt.Fprintf(&b, `<option value="%d"%s>#%d · %s</option>`,
			revision.Revision, selected, revision.Revision, html.EscapeString(revisionSourceLabel(revision.Source)))
	}
	b.WriteString(`</select></label>`)
	b.WriteString(`<button type="submit" class="btn-text"><i aria-hidden="true" class="fas fa-code-compare"></i> So sánh</button>`)
	b.WriteString(`<i id="revision-spinner" class="fas fa-circle-notch fa-spin icon-primary-spin" aria-hidden="true"></i>`)
	b.WriteString(`</form>`)
	b.WriteString(`<div id="revision-diff" class="revision-diff"><p class="revision-note">Chọn hai phiên bản rồi bấm So sánh.</p></div>`)
	b.WriteString(`</div>`)
	return b.String()
}

// renderRevisionDiffHTML — kết quả so sánh. Thiếu ảnh chụp thì NÓI THẲNG là thiếu,
// tuyệt đối không dựng diff từ nội dung hiện tại.
func renderRevisionDiffHTML(diff *services.RevisionDiff) string {
	if diff == nil {
		return `<p class="revision-error">Không đọc được kết quả so sánh.</p>`
	}
	if diff.MissingFrom || diff.MissingTo {
		missing := make([]string, 0, 2)
		if diff.MissingFrom {
			missing = append(missing, fmt.Sprintf("#%d", diff.From))
		}
		if diff.MissingTo {
			missing = append(missing, fmt.Sprintf("#%d", diff.To))
		}
		return fmt.Sprintf(
			`<p class="revision-note">Không so sánh được nội dung: phiên bản %s được ghi trước khi hệ thống lưu ảnh chụp nội dung. Chỉ đối chiếu được thời điểm, nguồn và số đoạn.</p>`,
			html.EscapeString(strings.Join(missing, ", ")))
	}

	var b strings.Builder
	b.WriteString(`<div class="revdiff">`)
	fmt.Fprintf(&b,
		`<p class="revision-note">Phiên bản <strong>#%d</strong> (%s) → <strong>#%d</strong> (%s) · thêm %d dòng · bỏ %d dòng</p>`,
		diff.From, html.EscapeString(revisionSourceLabel(diff.FromSource)),
		diff.To, html.EscapeString(revisionSourceLabel(diff.ToSource)),
		diff.AddedLines, diff.RemovedLines)
	if diff.Truncated {
		b.WriteString(`<p class="revision-warn">Một trong hai phiên bản có ảnh chụp bị cắt bớt do quá dài — phần đuôi không được so sánh.</p>`)
	}
	if diff.LargeChange {
		b.WriteString(`<p class="revision-warn">Phần thay đổi quá lớn để so từng dòng; kết quả dưới đây là "thay cả khối", không phải từng dòng đều bị sửa.</p>`)
	}
	if diff.AddedLines == 0 && diff.RemovedLines == 0 {
		b.WriteString(`<p class="revision-note">Nội dung đọc được của hai phiên bản giống hệt nhau.</p>`)
	}
	b.WriteString(`<div class="revdiff-body">`)
	for _, line := range diff.Lines {
		class, sign := "revdiff-line revdiff-same", " "
		switch line.Type {
		case "add":
			class, sign = "revdiff-line revdiff-add", "+"
		case "del":
			class, sign = "revdiff-line revdiff-del", "−"
		}
		b.WriteString(`<div class="` + class + `"><span class="revdiff-sign" aria-hidden="true">` + sign + `</span><span class="revdiff-text">`)
		if len(line.Words) == 0 {
			b.WriteString(html.EscapeString(line.Text))
		} else {
			for _, word := range line.Words {
				switch word.Type {
				case "add":
					b.WriteString(`<ins class="revdiff-w-add">` + html.EscapeString(word.Text) + `</ins>`)
				case "del":
					b.WriteString(`<del class="revdiff-w-del">` + html.EscapeString(word.Text) + `</del>`)
				default:
					b.WriteString(html.EscapeString(word.Text))
				}
				b.WriteString(" ")
			}
		}
		b.WriteString(`</span></div>`)
	}
	b.WriteString(`</div></div>`)
	return b.String()
}
