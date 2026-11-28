package handlers

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"strconv"
	"strings"
	"time"

	"cohere-stt-backend/internal/models"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// Khoá API cho hệ thống ngoài: header `X-API-Key`. Chỉ lưu SHA-256 trong DB.
const (
	APIKeyHeader     = "X-API-Key"
	apiKeyLocalsID   = "api_key_id"
	apiKeyLocalsName = "api_key_name"
)

// HashAPIKey — chuẩn hoá rồi băm; mọi nơi so sánh đều dùng hàm này.
func HashAPIKey(key string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(key)))
	return hex.EncodeToString(sum[:])
}

// APIKeyAuthLoose — như APIKeyAuth nhưng KHÔNG bắt buộc khoá: không gửi khoá thì cho qua
// (dùng cho giai đoạn thử nghiệm nội bộ, đã chốt với chủ hệ thống); gửi khoá sai vẫn 401 để
// không ai tưởng khoá hỏng mà vẫn chạy.
func APIKeyAuthLoose(db *gorm.DB) fiber.Handler {
	strict := APIKeyAuth(db)
	return func(c *fiber.Ctx) error {
		raw := strings.TrimSpace(c.Get(APIKeyHeader))
		if raw == "" {
			if auth := c.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
				raw = strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
			}
		}
		if raw == "" {
			return c.Next()
		}
		return strict(c)
	}
}

// APIKeyAuth — chặn request thiếu/sai khoá, nạp id+tên khoá vào Locals cho limiter và log.
//
// So sánh băm bằng subtle.ConstantTimeCompare để không lộ thông tin qua thời gian.
// `last_used_at` chỉ ghi khi đã cũ hơn 60 giây: một request một lần ghi SQLite là quá đắt.
func APIKeyAuth(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		raw := strings.TrimSpace(c.Get(APIKeyHeader))
		if raw == "" {
			// Chấp nhận cả Authorization: Bearer <khoá> để client cũ không phải sửa.
			if auth := c.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
				raw = strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
			}
		}
		if raw == "" {
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
				"error": "thiếu khoá API — gửi header " + APIKeyHeader,
			})
		}
		if db == nil {
			return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"error": "chưa cấu hình khoá API"})
		}

		hash := HashAPIKey(raw)
		var key models.APIKey
		if err := db.Where("key_hash = ? AND revoked_at IS NULL", hash).First(&key).Error; err != nil {
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "khoá API không đúng hoặc đã thu hồi"})
		}
		if subtle.ConstantTimeCompare([]byte(key.KeyHash), []byte(hash)) != 1 {
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "khoá API không đúng hoặc đã thu hồi"})
		}

		c.Locals(apiKeyLocalsID, key.ID)
		c.Locals(apiKeyLocalsName, key.Name)

		if key.LastUsedAt == nil || time.Since(*key.LastUsedAt) > time.Minute {
			now := time.Now()
			_ = db.Model(&models.APIKey{}).Where("id = ?", key.ID).Update("last_used_at", now).Error
		}
		return c.Next()
	}
}

// PublicAPIKey — hàm lấy khoá giới hạn tần suất: theo KHOÁ chứ không theo IP (một đối tác có thể
// chạy nhiều máy sau cùng một IP NAT).
func PublicAPIKey(c *fiber.Ctx) string {
	if id, ok := c.Locals(apiKeyLocalsID).(uint); ok && id > 0 {
		return "apikey:" + strconv.FormatUint(uint64(id), 10)
	}
	return SocketIPKey(c)
}
