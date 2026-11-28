package handlers

import (
	"strings"
	"time"

	"cohere-stt-backend/internal/models"

	"github.com/gofiber/fiber/v2"
)

// Công tắc "tóm tắt TỰ ĐỘNG" của một cuộc họp — câu hỏi chính sách, không phải câu giao diện.
//
// Ba điều được thi hành ở đây, mỗi điều có lý do:
//
//  1. AI được bật/tắt: người TẠO cuộc họp và người có quyền SỬA. Quản trị viên KHÔNG
//     được tắt hộ người khác — chỉ xem (trừ khi chính họ là người tạo). Người tạo biết
//     nội dung có nhạy cảm hay không; quản trị thì không.
//  2. Mặc định: chụp từ mặc định của ĐƠN VỊ lúc TẠO cuộc họp, và giữ nguyên trên cuộc họp
//     đó. Đổi mặc định về sau không hồi tố — người đã họp không bị đổi quyết định sau lưng.
//  3. Vết kiểm: mỗi lần bật/tắt ghi một hàng bốn trường (ai, lúc nào, cuộc họp, trạng thái
//     job). Không có hàng vết kiểm nghĩa là không có bằng chứng đã gửi hay chưa.
//
// Công tắc chỉ cai ĐƯỜNG TỰ ĐỘNG: nó không xoá tóm tắt đã có, không giết job đang chạy, và
// không cấm nút tóm tắt thủ công. Tắt giữa lúc job chạy => job đó chạy tiếp; chỉ những
// lần tự động SAU đó mới dừng.

const aiAutoDefaultMetaPrefix = "ai_auto_default.org."

// orgAIAutoDefault — mặc định của đơn vị: "off" thì cuộc họp mới sinh ra đã tắt tự động.
func (h *MeetingHandler) orgAIAutoDefault(orgID uint) bool {
	if h.db == nil {
		return true
	}
	var row models.AppMeta
	key := aiAutoDefaultMetaPrefix + uintToStr(orgID)
	if err := h.db.First(&row, "key = ?", key).Error; err != nil {
		return true // chưa đặt thì mặc định BẬT như hành vi cũ
	}
	return !strings.EqualFold(strings.TrimSpace(row.Value), "off")
}

func uintToStr(v uint) string {
	if v == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for v > 0 {
		i--
		b[i] = byte('0' + v%10)
		v /= 10
	}
	return string(b[i:])
}

// jobStateOf — trạng thái đường tóm tắt TỰ ĐỘNG tại thời điểm bấm công tắc.
// Chỉ đọc, không đụng tới job: đó là điểm mấu chốt của "tắt không giết job đang chạy".
func (h *MeetingHandler) jobStateOf(meetingID uint) string {
	if isAutoSummaryPending(meetingID) {
		return "pending"
	}
	if h.service != nil {
		if _, _, err := h.service.GetSavedAISummary(meetingID); err == nil {
			return "done"
		}
	}
	if autoSummaryFailedFlag(meetingID) {
		return "failed"
	}
	return "none"
}

// SetMeetingAIAuto — POST /api/meetings/:id/ai-auto  body {"enabled": false}
func (h *MeetingHandler) SetMeetingAIAuto(c *fiber.Ctx) error {
	id, err := c.ParamsInt("id")
	if err != nil || id <= 0 {
		return h.errorResponse(c, fiber.StatusBadRequest, "cuộc họp không hợp lệ")
	}
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := c.BodyParser(&req); err != nil {
		return h.errorResponse(c, fiber.StatusBadRequest, "thiếu trường enabled")
	}
	if h.db == nil {
		return h.errorResponse(c, fiber.StatusServiceUnavailable, "chưa nối CSDL")
	}

	var meeting models.Meeting
	if err := h.db.First(&meeting, id).Error; err != nil {
		return h.errorResponse(c, fiber.StatusNotFound, "không tìm thấy cuộc họp")
	}
	userID, role := currentUserID(c), currentRole(c)

	// Quyền: người tạo, hoặc người có quyền sửa. Quản trị không kiêm người tạo => chỉ xem.
	allowed := meeting.UserID == userID
	if !allowed && h.service != nil {
		if _, editErr := h.service.GetMeetingForEdit(uint(id), userID, currentOrgID(c), role); editErr == nil {
			allowed = true
		}
	}
	if allowed && role == "admin" && meeting.UserID != userID {
		// Quản trị sửa được cuộc họp của người khác, nhưng KHÔNG được quyết định gửi
		// dữ liệu AI hộ họ: đây là quyết định về dữ liệu, không phải về nội dung.
		allowed = false
	}
	if !allowed {
		return h.errorResponse(c, fiber.StatusForbidden,
			"chỉ người tạo hoặc người có quyền sửa cuộc họp mới đổi được công tắc này")
	}

	state := h.jobStateOf(uint(id))
	if err := h.db.Model(&models.Meeting{}).Where("id = ?", id).
		Update("ai_auto_off", !req.Enabled).Error; err != nil {
		return h.errorResponse(c, fiber.StatusInternalServerError, "không lưu được công tắc")
	}
	audit := models.AIConsentAudit{
		OrgID:     currentOrgID(c),
		MeetingID: uint(id),
		ActorID:   userID,
		ActorName: currentActorName(c),
		Enabled:   req.Enabled,
		JobState:  state,
		At:        time.Now(),
	}
	if err := h.db.Create(&audit).Error; err != nil {
		return h.errorResponse(c, fiber.StatusInternalServerError, "không ghi được vết kiểm")
	}
	return c.JSON(fiber.Map{"enabled": req.Enabled, "job_state": state, "audit_id": audit.ID})
}

// GetMeetingAIAudit — GET /api/meetings/:id/ai-audit: vết kiểm của một cuộc họp.
func (h *MeetingHandler) GetMeetingAIAudit(c *fiber.Ctx) error {
	id, err := c.ParamsInt("id")
	if err != nil || id <= 0 {
		return h.errorResponse(c, fiber.StatusBadRequest, "cuộc họp không hợp lệ")
	}
	if h.db == nil {
		return c.JSON([]models.AIConsentAudit{})
	}
	var rows []models.AIConsentAudit
	h.db.Where("meeting_id = ?", id).Order("at desc").Limit(50).Find(&rows)
	return c.JSON(rows)
}

// SetOrgAIAutoDefault — PUT /api/orgs/ai-auto-default  body {"enabled": bool}
// Mặc định của đơn vị cho các cuộc họp TẠO SAU. Không hồi tố.
func (h *MeetingHandler) SetOrgAIAutoDefault(c *fiber.Ctx) error {
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := c.BodyParser(&req); err != nil {
		return h.errorResponse(c, fiber.StatusBadRequest, "thiếu trường enabled")
	}
	if h.db == nil {
		return h.errorResponse(c, fiber.StatusServiceUnavailable, "chưa nối CSDL")
	}
	value := "off"
	if req.Enabled {
		value = "on"
	}
	key := aiAutoDefaultMetaPrefix + uintToStr(currentOrgID(c))
	row := models.AppMeta{Key: key, Value: value, UpdatedAt: time.Now()}
	if err := h.db.Save(&row).Error; err != nil {
		return h.errorResponse(c, fiber.StatusInternalServerError, "không lưu được mặc định")
	}
	return c.JSON(fiber.Map{"enabled": req.Enabled})
}

// currentActorName — tên hiển thị của người đang đăng nhập, chụp tại thời điểm bấm.
func currentActorName(c *fiber.Ctx) string {
	if v, ok := c.Locals("username").(string); ok && v != "" {
		return v
	}
	return "user#" + uintToStr(currentUserID(c))
}
