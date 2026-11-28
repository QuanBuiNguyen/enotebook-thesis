package handlers

import (
	"encoding/json"
	"io"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"cohere-stt-backend/internal/database"
	"cohere-stt-backend/internal/models"

	"github.com/glebarez/sqlite"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

func versionTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "version_handler.db")), &gorm.Config{})
	if err != nil {
		t.Fatalf("mở CSDL tạm: %v", err)
	}
	t.Cleanup(func() { closeTempDB(t, db) })
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("lấy sql.DB: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&models.AppMeta{}); err != nil {
		t.Fatalf("tạo bảng app_meta: %v", err)
	}
	return db
}

func getJSON(t *testing.T, app *fiber.App, path string) (int, map[string]interface{}, string) {
	t.Helper()
	resp, err := app.Test(httptest.NewRequest("GET", path, nil))
	if err != nil {
		t.Fatalf("gọi %s: %v", path, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	payload := map[string]interface{}{}
	_ = json.Unmarshal(body, &payload)
	return resp.StatusCode, payload, string(body)
}

// /health là endpoint CÔNG KHAI: đủ để biết bản đang chạy, nhưng không được lộ chi tiết nội bộ.
func TestHealth_CoPhienBanNhungKhongLoChiTiet(t *testing.T) {
	db := versionTestDB(t)
	if err := database.RecordAppMeta(db); err != nil {
		t.Fatalf("ghi app_meta: %v", err)
	}
	app := fiber.New()
	app.Get("/health", NewVersionHandler(db).Health)

	status, payload, raw := getJSON(t, app, "/health")
	if status != 200 || payload["status"] != "ok" {
		t.Fatalf("health phải trả 200/ok: %d %v", status, payload)
	}
	if payload["version"] == nil || payload["version"] == "" {
		t.Fatalf("health phải nói được phiên bản đang chạy: %v", payload)
	}
	if payload["schema_version"] != database.SchemaVersion {
		t.Fatalf("health phải nêu mức lược đồ, nhận %v", payload["schema_version"])
	}
	for _, leak := range []string{"migrations", "started_at", "process_started", "database_ok"} {
		if strings.Contains(raw, leak) {
			t.Fatalf("endpoint công khai không được lộ %q: %s", leak, raw)
		}
	}
}

// Đổi biến môi trường đóng gói là thấy ngay, không phải khởi động lại để "đoán" phiên bản.
func TestHealth_UuTienBienMoiTruong(t *testing.T) {
	db := versionTestDB(t)
	app := fiber.New()
	app.Get("/health", NewVersionHandler(db).Health)

	t.Setenv("ENOTEBOOK_APP_VERSION", "v9.9.9-kiem-thu")
	_, payload, _ := getJSON(t, app, "/health")
	if payload["version"] != "v9.9.9-kiem-thu" {
		t.Fatalf("phải ưu tiên ENOTEBOOK_APP_VERSION, nhận %v", payload["version"])
	}
}

// Health phải sống được cả khi bảng app_meta chưa tồn tại (lần chạy đầu) — healthcheck của Docker
// gọi endpoint này, nó không được chết vì một bảng phụ.
func TestHealth_KhongCoBangAppMeta(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "no_meta.db")), &gorm.Config{})
	if err != nil {
		t.Fatalf("mở CSDL tạm: %v", err)
	}
	t.Cleanup(func() { closeTempDB(t, db) })
	app := fiber.New()
	app.Get("/health", NewVersionHandler(db).Health)

	status, payload, _ := getJSON(t, app, "/health")
	if status != 200 || payload["status"] != "ok" {
		t.Fatalf("health phải vẫn ok: %d %v", status, payload)
	}
}

func TestVersion_ChiTietDayDu(t *testing.T) {
	db := versionTestDB(t)
	db.Exec("CREATE TABLE IF NOT EXISTS enote_migrations (name TEXT PRIMARY KEY)")
	db.Exec("INSERT INTO enote_migrations(name) VALUES ('fts_backfill_v1')")
	if err := database.RecordAppMeta(db); err != nil {
		t.Fatalf("ghi app_meta: %v", err)
	}
	app := fiber.New()
	app.Get("/api/system/version", NewVersionHandler(db).Version)

	status, payload, _ := getJSON(t, app, "/api/system/version")
	if status != 200 {
		t.Fatalf("phải trả 200, nhận %d", status)
	}
	if payload["database_ok"] != true {
		t.Fatalf("phải cho biết CSDL trả lời được: %v", payload)
	}
	migrations, ok := payload["migrations"].([]interface{})
	if !ok || len(migrations) != 1 || migrations[0] != "fts_backfill_v1" {
		t.Fatalf("phải liệt kê di trú đã áp: %v", payload["migrations"])
	}
	if payload["schema_version"] != database.SchemaVersion {
		t.Fatalf("phải nêu mức lược đồ: %v", payload["schema_version"])
	}
}

// closeTempDB — trên Windows, tệp CSDL đang mở bị khoá nên t.TempDir() không xoá được (test báo
// "The process cannot access the file"). Đóng kết nối trước khi dọn.
func closeTempDB(t *testing.T, db *gorm.DB) {
	t.Helper()
	if sqlDB, err := db.DB(); err == nil {
		_ = sqlDB.Close()
	}
}
