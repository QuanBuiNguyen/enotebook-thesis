package handlers

import (
	"cohere-stt-backend/internal/services"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v2"
)

type NoteHandler struct {
	noteService    *services.NoteService
	meetingService *services.MeetingService
}

func NewNoteHandler(noteService *services.NoteService, meetingService *services.MeetingService) *NoteHandler {
	return &NoteHandler{noteService: noteService, meetingService: meetingService}
}

// verifyMeetingAccess kiểm tra user có quyền truy cập meeting (owner hoặc admin cùng org).
func (h *NoteHandler) verifyMeetingAccess(c *fiber.Ctx, meetingID uint) error {
	_, err := h.meetingService.GetMeetingForScope(meetingID, currentUserID(c), currentOrgID(c), currentRole(c))
	return err
}

func (h *NoteHandler) ListNotes(c *fiber.Ctx) error {
	meetingID, err := parseUintParam(c, "id")
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "ID không hợp lệ"})
	}
	if err := h.verifyMeetingAccess(c, meetingID); err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Không tìm thấy cuộc họp"})
	}
	notes, err := h.noteService.ListNotesByMeeting(meetingID)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Không thể tải ghi chú"})
	}
	return c.JSON(fiber.Map{"notes": notes})
}

func (h *NoteHandler) CreateNote(c *fiber.Ctx) error {
	meetingID, err := parseUintParam(c, "id")
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "ID không hợp lệ"})
	}
	if err := h.verifyMeetingAccess(c, meetingID); err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Không tìm thấy cuộc họp"})
	}

	var req struct {
		Timestamp float64 `json:"timestamp"`
		Content   string  `json:"content"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Dữ liệu không hợp lệ"})
	}
	content := strings.TrimSpace(req.Content)
	if content == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Nội dung ghi chú không được trống"})
	}

	note, err := h.noteService.CreateNote(meetingID, currentUserID(c), req.Timestamp, content)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Không thể tạo ghi chú"})
	}
	return c.Status(fiber.StatusCreated).JSON(note)
}

func (h *NoteHandler) UpdateNote(c *fiber.Ctx) error {
	noteID, err := parseUintParam(c, "id")
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "ID không hợp lệ"})
	}
	note, err := h.noteService.GetNote(noteID)
	if err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Không tìm thấy ghi chú"})
	}
	if err := h.verifyMeetingAccess(c, note.MeetingID); err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Không tìm thấy cuộc họp"})
	}

	var req struct {
		Timestamp *float64 `json:"timestamp"`
		Content   string   `json:"content"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Dữ liệu không hợp lệ"})
	}

	updated, err := h.noteService.UpdateNote(noteID, strings.TrimSpace(req.Content), req.Timestamp)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Không thể cập nhật ghi chú"})
	}
	return c.JSON(updated)
}

func (h *NoteHandler) DeleteNote(c *fiber.Ctx) error {
	noteID, err := parseUintParam(c, "id")
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "ID không hợp lệ"})
	}
	note, err := h.noteService.GetNote(noteID)
	if err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Không tìm thấy ghi chú"})
	}
	if err := h.verifyMeetingAccess(c, note.MeetingID); err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Không tìm thấy cuộc họp"})
	}
	if err := h.noteService.DeleteNote(noteID); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Không thể xoá ghi chú"})
	}
	return c.JSON(fiber.Map{"ok": true})
}

func parseUintParam(c *fiber.Ctx, key string) (uint, error) {
	val, err := strconv.ParseUint(c.Params(key), 10, 64)
	if err != nil {
		return 0, err
	}
	return uint(val), nil
}
