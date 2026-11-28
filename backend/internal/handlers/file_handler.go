package handlers

import (
	"cohere-stt-backend/internal/services"
	"fmt"
	"mime"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v2"
)

type FileHandler struct {
	service *services.FileService
}

func NewFileHandler(service *services.FileService) *FileHandler {
	return &FileHandler{service: service}
}

func (h *FileHandler) UploadFile(c *fiber.Ctx) error {
	file, err := c.FormFile("file")
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}

	meetingID, err := strconv.Atoi(c.FormValue("meeting_id"))
	if err != nil || meetingID <= 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "meeting_id is required"})
	}

	if !isAllowedUpload(file.Filename) {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Unsupported file type"})
	}

	// W12: `meeting_id` đến từ biểu mẫu nên không tin được. Không kiểm quyền ghi thì người
	// dùng gắn được tệp vào cuộc họp của người khác (và sau đó tệp đó nằm trong danh sách
	// tệp của cuộc họp ấy). Ngoài phạm vi trả 404 như không tồn tại.
	if !h.service.MeetingWritableByUser(uint(meetingID), currentUserID(c), currentOrgID(c), currentRole(c)) {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Meeting not found"})
	}

	src, err := file.Open()
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	defer src.Close()

	savedFile, err := h.service.SaveFile(file.Filename, src, uint(meetingID))
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	return c.Status(fiber.StatusCreated).JSON(savedFile)
}

// DownloadFile — tải tệp trong phạm vi người gọi (xem GetFileForUser).
func (h *FileHandler) DownloadFile(c *fiber.Ctx) error {
	id, _ := strconv.Atoi(c.Params("id"))
	file, err := h.service.GetFileForUser(uint(id), currentUserID(c), currentOrgID(c), currentRole(c))
	if err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "File not found"})
	}
	return c.Download(file.Path)
}

// StreamFile — phát tệp trong phạm vi người gọi (xem GetFileForUser).
func (h *FileHandler) StreamFile(c *fiber.Ctx) error {
	id, _ := strconv.Atoi(c.Params("id"))
	file, err := h.service.GetFileForUser(uint(id), currentUserID(c), currentOrgID(c), currentRole(c))
	if err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "File not found"})
	}

	contentType := fileMediaContentType(file.Filename)
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	c.Set("Content-Type", contentType)
	c.Set("Content-Disposition", fmt.Sprintf("inline; filename=%q", file.Filename))
	c.Set("Accept-Ranges", "bytes")
	return c.SendFile(file.Path)
}

func fileMediaContentType(filename string) string {
	ext := strings.ToLower(filepath.Ext(filename))
	contentType := mime.TypeByExtension(ext)
	if contentType != "" {
		return contentType
	}
	switch ext {
	case ".wav":
		return "audio/wav"
	case ".mp3":
		return "audio/mpeg"
	case ".m4a":
		return "audio/mp4"
	case ".aac":
		return "audio/aac"
	case ".flac":
		return "audio/flac"
	case ".ogg":
		return "audio/ogg"
	case ".webm":
		return "audio/webm"
	case ".mp4":
		return "video/mp4"
	default:
		return ""
	}
}

func isAllowedUpload(filename string) bool {
	allowed := map[string]bool{
		".wav":  true,
		".mp3":  true,
		".m4a":  true,
		".mp4":  true,
		".webm": true,
		".ogg":  true,
		".flac": true,
		".aac":  true,
	}
	ext := strings.ToLower(filepath.Ext(filename))
	return allowed[ext]
}
