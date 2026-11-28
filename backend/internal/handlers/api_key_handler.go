package handlers

import (
	"crypto/rand"
	"encoding/hex"
	"strings"
	"time"

	"cohere-stt-backend/internal/models"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// APIKeyHandler — quản trị khoá cho hệ thống ngoài (chỉ admin).
//
// Khoá gốc CHỈ hiện đúng một lần trong phản hồi tạo; DB chỉ giữ SHA-256. Không có đường
// "đọc lại khoá" — mất thì thu hồi và tạo khoá mới.
type APIKeyHandler struct {
	db *gorm.DB
}

func NewAPIKeyHandler(db *gorm.DB) *APIKeyHandler {
	return &APIKeyHandler{db: db}
}

type apiKeyCreateRequest struct {
	Name string `json:"name" form:"name"`
	Key  string `json:"key" form:"key"` // bỏ trống ⇒ hệ thống sinh
	OrgID uint  `json:"org_id" form:"org_id"`
}

// Create — POST /api/api-keys
func (h *APIKeyHandler) Create(c *fiber.Ctx) error {
	if h.db == nil {
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"error": "chưa có CSDL"})
	}
	var req apiKeyCreateRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "dữ liệu không hợp lệ"})
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "thiếu 'name' (tên đối tác)"})
	}

	plain := strings.TrimSpace(req.Key)
	if plain == "" {
		buf := make([]byte, 24)
		if _, err := rand.Read(buf); err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "không sinh được khoá"})
		}
		plain = "enote_" + hex.EncodeToString(buf)
	}
	if len(plain) < 16 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "khoá quá ngắn (tối thiểu 16 ký tự)"})
	}

	prefix := plain
	if len(prefix) > 14 {
		prefix = prefix[:14]
	}
	row := models.APIKey{
		Name:    name,
		Prefix:  prefix,
		KeyHash: HashAPIKey(plain),
		OrgID:   req.OrgID,
	}
	if err := h.db.Create(&row).Error; err != nil {
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{"error": "khoá này đã tồn tại"})
	}

	return c.Status(fiber.StatusCreated).JSON(fiber.Map{
		"id":         row.ID,
		"name":       row.Name,
		"prefix":     row.Prefix,
		"created_at": row.CreatedAt,
		"key":        plain, // CHỈ hiện ở đây, không lấy lại được
		"note":       "lưu khoá này ngay; DB chỉ giữ bản băm",
	})
}

// List — GET /api/api-keys (không trả khoá, không trả băm)
func (h *APIKeyHandler) List(c *fiber.Ctx) error {
	if h.db == nil {
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"error": "chưa có CSDL"})
	}
	var rows []models.APIKey
	if err := h.db.Order("id").Find(&rows).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	type item struct {
		ID         uint       `json:"id"`
		Name       string     `json:"name"`
		Prefix     string     `json:"prefix"`
		CreatedAt  time.Time  `json:"created_at"`
		LastUsedAt *time.Time `json:"last_used_at"`
		Revoked    bool       `json:"revoked"`
	}
	out := make([]item, 0, len(rows))
	for _, r := range rows {
		out = append(out, item{ID: r.ID, Name: r.Name, Prefix: r.Prefix,
			CreatedAt: r.CreatedAt, LastUsedAt: r.LastUsedAt, Revoked: r.RevokedAt != nil})
	}
	return c.JSON(out)
}

// Revoke — DELETE /api/api-keys/:id
func (h *APIKeyHandler) Revoke(c *fiber.Ctx) error {
	if h.db == nil {
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"error": "chưa có CSDL"})
	}
	id, err := c.ParamsInt("id")
	if err != nil || id <= 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "id không hợp lệ"})
	}
	now := time.Now()
	res := h.db.Model(&models.APIKey{}).
		Where("id = ? AND revoked_at IS NULL", id).
		Update("revoked_at", now)
	if res.Error != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": res.Error.Error()})
	}
	if res.RowsAffected == 0 {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "không thấy khoá đang hoạt động"})
	}
	return c.JSON(fiber.Map{"status": "revoked", "id": id, "revoked_at": now})
}
