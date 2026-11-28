package handlers

import (
	"strings"
	"time"

	"cohere-stt-backend/internal/database"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// VersionHandler — thông tin bản đang chạy (W00, F-W00-03).
type VersionHandler struct {
	db        *gorm.DB
	startedAt time.Time
}

func NewVersionHandler(db *gorm.DB) *VersionHandler {
	return &VersionHandler{db: db, startedAt: time.Now()}
}

// effectiveAppVersion — nguồn sự thật duy nhất là database.EffectiveAppVersion (env rồi tới giá
// trị nhúng lúc build). Đọc lúc gọi chứ không cache: đổi env của container là thấy ngay.
func effectiveAppVersion() string {
	return database.EffectiveAppVersion()
}

// Health — điểm kiểm tra sức khoẻ CÔNG KHAI (healthcheck của Docker gọi). Chỉ nêu phiên bản và mức
// lược đồ, KHÔNG nêu danh sách di trú hay đường dẫn CSDL: đây là endpoint không cần đăng nhập.
func (h *VersionHandler) Health(c *fiber.Ctx) error {
	snapshot := database.AppMetaSnapshot(h.db)
	return c.JSON(fiber.Map{
		"status":         "ok",
		"message":        "Go backend running",
		"version":        effectiveAppVersion(),
		"schema_version": snapshot[database.MetaSchemaVersion],
	})
}

// Version — bản đầy đủ, chỉ dành cho người quản trị.
func (h *VersionHandler) Version(c *fiber.Ctx) error {
	snapshot := database.AppMetaSnapshot(h.db)
	migrations := []string{}
	if raw := strings.TrimSpace(snapshot[database.MetaMigrations]); raw != "" {
		migrations = strings.Split(raw, ",")
	}
	databaseOK := h.db.Exec("SELECT 1").Error == nil
	return c.JSON(fiber.Map{
		"app_version":     effectiveAppVersion(),
		"schema_version":  snapshot[database.MetaSchemaVersion],
		"migrations":      migrations,
		"migrations_from": "app_meta (ghi lúc khởi động từ bảng dấu enote_migrations)",
		"database_ok":     databaseOK,
		"started_at":      snapshot[database.MetaStartedAt],
		"process_started": h.startedAt.Format(time.RFC3339),
	})
}
