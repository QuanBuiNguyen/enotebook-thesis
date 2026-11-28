package handlers

import (
	"os"
	"time"

	"cohere-stt-backend/internal/models"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// Đếm lượt bấm — DỤNG CỤ TẠM, CÓ HẠN.
//
// Câu hỏi cần trả lời: ở màn chi tiết cuộc họp, nút nào được bấm thật? Không có số thì
// mọi đề nghị "gom nút cho gọn" chỉ là cảm tính, và cái giá phải trả là thao tác chính
// bị giấu sau menu. Vì vậy: đếm 7 ngày, rồi TỰ TẮT.
//
// "Tự tắt" ở đây không phải một dòng ghi chú trong tài liệu, mà là một mốc thời gian
// được kiểm ngay đầu mỗi lần ghi: quá mốc thì endpoint trả 410 và giao diện đặt cờ
// `enote_click_log_off` để thôi gửi. Không có đường nào âm thầm ghi tiếp sau ngày thứ 7.
//
// Đặt mốc bằng biến môi trường ENOTE_UI_CLICK_UNTIL (RFC3339) khi cần thử nhánh tắt;
// không đặt thì mốc là 7 ngày kể từ lúc tiến trình khởi động.
var ClickLogUntil = clickLogUntilFromEnv()

func clickLogUntilFromEnv() time.Time {
	if v := os.Getenv("ENOTE_UI_CLICK_UNTIL"); v != "" {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			return t
		}
	}
	return time.Now().AddDate(0, 0, 7)
}

// ClickLogClosed — đã quá hạn đếm hay chưa.
func ClickLogClosed(now time.Time) bool {
	return now.After(ClickLogUntil)
}

// RecordUIClick — POST /api/ui/click  body {"key": "detail.summary"}
//
// Khoá do giao diện đặt (`data-click-key`), không phải nhãn nút: đổi nhãn không làm đứt
// chuỗi số liệu, còn đổi khoá là cố ý bắt đầu chuỗi mới.
func (h *MeetingHandler) RecordUIClick(c *fiber.Ctx) error {
	if ClickLogClosed(time.Now()) {
		return c.Status(fiber.StatusGone).JSON(fiber.Map{"disabled": true})
	}
	var req struct {
		Key string `json:"key"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid body"})
	}
	key := req.Key
	if len(key) == 0 || len(key) > 64 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid key"})
	}
	now := time.Now()
	// Gộp trong một câu SQL: đếm mà không cần đọc-rồi-ghi (hai tab bấm cùng lúc vẫn đúng).
	err := h.db.Exec(`
		INSERT INTO ui_click_stats (button_key, count, first_at, last_at) VALUES (?, 1, ?, ?)
		ON CONFLICT(button_key) DO UPDATE SET count = count + 1, last_at = excluded.last_at`,
		key, now, now).Error
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "không ghi được"})
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// ListUIClicks — GET /api/ui/clicks: số liệu để QUYẾT ĐỊNH, kèm mốc hết hạn.
func (h *MeetingHandler) ListUIClicks(c *fiber.Ctx) error {
	var rows []models.UIClickStat
	if err := h.db.Order("count desc").Find(&rows).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	total := 0
	for _, r := range rows {
		total += r.Count
	}
	return c.JSON(fiber.Map{
		"until":   ClickLogUntil.Format(time.RFC3339),
		"closed":  ClickLogClosed(time.Now()),
		"total":   total,
		"buttons": rows,
	})
}

// PurgeUIClicks — DELETE /api/ui/clicks: quyết định xong thì DỌN, đừng để lại dữ liệu
// hành vi không còn mục đích.
func (h *MeetingHandler) PurgeUIClicks(c *fiber.Ctx) error {
	if err := h.db.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&models.UIClickStat{}).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(fiber.Map{"purged": true})
}
