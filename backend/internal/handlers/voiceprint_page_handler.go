package handlers

import (
	"fmt"
	"html"
	"net/url"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v2"
)

// Màn "Giọng mẫu" (voiceprint) dưới nhóm Cấu hình.
//
// Trước đây danh sách giọng mẫu chỉ là một mảnh nằm lẫn trong màn Cài đặt: không có địa
// chỉ riêng để mở, không có chỗ để nghe thử, và nút xoá nằm cạnh những công tắc không
// liên quan. Ba việc của màn này, theo đúng thứ tự người dùng cần:
//
//	1. Biết đơn vị đang có những giọng nào, mỗi giọng phủ được đường nào (tệp / trực tiếp).
//	2. NGHE được chính giọng đó trước khi tin nó — không phải mở biên bản rồi tua tay.
//	3. Xoá được một hồ sơ, kèm câu nói rõ hậu quả (biên bản cũ giữ nguyên tên).
//
// "Nghe" cần ÂM THANH, mà hồ sơ chỉ lưu vector — nên mẫu nghe được lấy từ đoạn nói dài
// nhất của chính người đó trong một cuộc họp còn tệp gốc (ProfileSample). Hồ sơ đăng ký
// bằng cách tải tệp lên thì không có tệp gốc trong kho: nút Nghe phải nói THẲNG là không
// nghe được, không im lặng phát một tệp khác.

// GetVoiceprintsPage — GET /api/speakers/page: cả màn (đi qua UIPage nên F5/copy URL được).
func (h *MeetingHandler) GetVoiceprintsPage(c *fiber.Ctx) error {
	return c.SendString(voiceprintsPageHTML)
}

// GetVoiceprintRows — GET /api/speakers/rows: chỉ danh sách, để HTMX nạp và làm mới.
func (h *MeetingHandler) GetVoiceprintRows(c *fiber.Ctx) error {
	return c.SendString(h.renderVoiceprintRows(currentOrgID(c)))
}

// DeleteVoiceprintRow — DELETE /api/speakers/:id/row: xoá rồi trả lại danh sách mới.
// Dùng endpoint RIÊNG (không dùng lại /api/speakers/:id) vì phản hồi của đường cũ là mảnh
// của màn Cài đặt — trả sai mảnh thì người dùng thấy hai danh sách chồng nhau.
func (h *MeetingHandler) DeleteVoiceprintRow(c *fiber.Ctx) error {
	orgID := currentOrgID(c)
	if h.speakerMemory == nil {
		return c.SendString(speakerAlert("error", "Tính năng giọng mẫu chưa bật trên máy chủ."))
	}
	id, err := strconv.Atoi(c.Params("id"))
	if err != nil || id <= 0 {
		return c.SendString(speakerAlert("error", "Hồ sơ không hợp lệ.") + h.renderVoiceprintRows(orgID))
	}
	if err := h.speakerMemory.DeleteProfile(uint(id), orgID); err != nil {
		return c.SendString(speakerAlert("error", "Không xoá được hồ sơ (có thể đã bị xoá trước đó).") +
			h.renderVoiceprintRows(orgID))
	}
	return c.SendString(speakerAlert("success", "Đã xoá hồ sơ giọng mẫu. Biên bản cũ giữ nguyên tên đã gán.") +
		h.renderVoiceprintRows(orgID))
}

// GetVoiceprintSample — GET /api/speakers/:id/sample: phát tệp ghi âm gốc của mẫu.
func (h *MeetingHandler) GetVoiceprintSample(c *fiber.Ctx) error {
	if h.speakerMemory == nil {
		return c.Status(fiber.StatusNotFound).SendString("chưa bật")
	}
	id, _ := strconv.Atoi(c.Params("id"))
	path, filename, _, _, err := h.speakerMemory.ProfileSample(currentOrgID(c), uint(id))
	if err != nil || path == "" {
		return c.Status(fiber.StatusNotFound).SendString("không có mẫu")
	}
	c.Set("Content-Disposition", fmt.Sprintf("inline; filename=%q", url.PathEscape(filename)))
	return c.SendFile(path)
}

// GetVoiceprintSampleInfo — GET /api/speakers/:id/sample-info: mốc thời gian để phát đúng
// đoạn nói thay vì bắt người dùng tua. Trả JSON để JS điều khiển <audio>.
func (h *MeetingHandler) GetVoiceprintSampleInfo(c *fiber.Ctx) error {
	if h.speakerMemory == nil {
		return c.JSON(fiber.Map{"available": false, "reason": "Tính năng giọng mẫu chưa bật."})
	}
	id, _ := strconv.Atoi(c.Params("id"))
	path, _, start, end, err := h.speakerMemory.ProfileSample(currentOrgID(c), uint(id))
	if err != nil || path == "" {
		return c.JSON(fiber.Map{
			"available": false,
			"reason":    "Hồ sơ này chỉ có vector, không còn tệp ghi âm gốc để nghe.",
		})
	}
	return c.JSON(fiber.Map{
		"available": true,
		"url":       fmt.Sprintf("/api/speakers/%d/sample", id),
		"start":     start,
		"end":       end,
	})
}

// renderVoiceprintRows — danh sách hồ sơ của đơn vị, kèm nút nghe và nút xoá.
func (h *MeetingHandler) renderVoiceprintRows(orgID uint) string {
	if h.speakerMemory == nil {
		return `<p class="text-dim text-sm">Tính năng giọng mẫu chưa bật trên máy chủ.</p>`
	}
	profiles, err := h.speakerMemory.ListProfiles(orgID)
	if err != nil {
		return `<p class="text-dim text-sm">Không đọc được danh sách hồ sơ giọng mẫu.</p>`
	}
	spaces, _ := h.speakerMemory.ProfileSpaces(orgID)
	if len(profiles) == 0 {
		return `<div class="vp-empty"><p class="fw-600">Đơn vị chưa có giọng mẫu nào.</p>
			<p class="text-dim text-sm">Đăng ký giọng trong màn Cài đặt, hoặc ngay trong cuộc họp sau khi tách người nói.</p></div>`
	}

	var b strings.Builder
	b.WriteString(fmt.Sprintf(`<p class="card-label vp-count">Hồ sơ đã lưu (%d)</p>`, len(profiles)))
	for _, p := range profiles {
		sp := spaces[p.ID]
		fileTag := `<span class="tag tag-sm" title="Dùng khi tải tệp ghi âm lên">tệp ✓</span>`
		if sp.File == 0 {
			fileTag = `<span class="tag tag-sm tag-muted" title="Chưa có mẫu cho đường tải tệp">tệp ✗</span>`
		}
		rtTag := `<span class="tag tag-sm" title="Dùng khi ghi âm trực tiếp">trực tiếp ✓</span>`
		if sp.Realtime == 0 {
			rtTag = `<span class="tag tag-sm tag-muted" title="Chưa có mẫu cho đường ghi âm trực tiếp">trực tiếp ✗</span>`
		}
		name := html.EscapeString(p.DisplayName)
		b.WriteString(fmt.Sprintf(`<div class="vp-row">
	<div class="vp-main">
		<p class="vp-name">%s</p>
		<p class="vp-meta">Lưu ngày %s · %d mẫu tệp · %d mẫu trực tiếp</p>
	</div>
	<div class="vp-tags">%s%s</div>
	<div class="vp-actions">
		<button type="button" class="btn btn-ghost btn-sm" onclick="voiceprintPlay(%d, this)"
			title="Nghe đoạn nói dài nhất của hồ sơ này trong bản ghi gốc">
			<i class="fas fa-play" aria-hidden="true"></i> Nghe
		</button>
		<button hx-delete="/api/speakers/%d/row" hx-target="#vp-list" hx-swap="innerHTML"
			hx-confirm="Xoá hồ sơ giọng mẫu “%s”? Các cuộc họp đã gán tên trước đó giữ nguyên."
			class="btn btn-ghost btn-sm vp-delete" title="Xoá hồ sơ giọng mẫu">
			<i class="fas fa-trash-alt" aria-hidden="true"></i> Xoá
		</button>
	</div>
</div>`, name, vnTime(p.CreatedAt).Format("02/01/2006"), sp.File, sp.Realtime, fileTag, rtTag, p.ID, p.ID, name))
	}
	return b.String()
}
