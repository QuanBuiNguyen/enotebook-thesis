package handlers

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"cohere-stt-backend/internal/models"

	"github.com/glebarez/sqlite"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

func keyTestApp(t *testing.T) (*fiber.App, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "keys.db")), &gorm.Config{})
	if err != nil {
		t.Fatalf("mở DB: %v", err)
	}
	if err := db.AutoMigrate(&models.APIKey{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	// Windows: t.TempDir() dọn thư mục TRƯỚC khi test kết thúc ⇒ tệp SQLite còn mở thì unlinkat lỗi.
	t.Cleanup(func() {
		if sqldb, err := db.DB(); err == nil {
			_ = sqldb.Close()
		}
	})
	app := fiber.New()
	app.Post("/api/v1/transcribe", APIKeyAuth(db), func(c *fiber.Ctx) error {
		return c.JSON(fiber.Map{"ok": true, "key": PublicAPIKey(c)})
	})
	return app, db
}

func TestAPIKeyAuth(t *testing.T) {
	app, db := keyTestApp(t)
	plain := "enote_kiem_tra_0123456789abcdef"
	if err := db.Create(&models.APIKey{Name: "doi-tac-A", KeyHash: HashAPIKey(plain), Prefix: plain[:14]}).Error; err != nil {
		t.Fatalf("tạo khoá: %v", err)
	}

	cases := []struct {
		name   string
		header string
		want   int
	}{
		{"không gửi khoá", "", http.StatusUnauthorized},
		{"khoá sai", "sai-hoan-toan", http.StatusUnauthorized},
		{"khoá đúng qua X-API-Key", plain, http.StatusOK},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/transcribe", nil)
		if tc.header != "" {
			req.Header.Set(APIKeyHeader, tc.header)
		}
		res, err := app.Test(req)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if res.StatusCode != tc.want {
			t.Fatalf("%s: được %d, muốn %d", tc.name, res.StatusCode, tc.want)
		}
	}

	// Authorization: Bearer cũng phải nhận.
	req := httptest.NewRequest(http.MethodPost, "/api/v1/transcribe", nil)
	req.Header.Set("Authorization", "Bearer "+plain)
	res, err := app.Test(req)
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("Bearer phải được nhận: %v / %d", err, res.StatusCode)
	}
}

func TestAPIKeyRevokedImmediately(t *testing.T) {
	app, db := keyTestApp(t)
	plain := "enote_thu_hoi_0123456789abcdef"
	row := models.APIKey{Name: "doi-tac-B", KeyHash: HashAPIKey(plain)}
	if err := db.Create(&row).Error; err != nil {
		t.Fatalf("tạo khoá: %v", err)
	}
	if err := db.Model(&models.APIKey{}).Where("id = ?", row.ID).Update("revoked_at", gorm.Expr("CURRENT_TIMESTAMP")).Error; err != nil {
		t.Fatalf("thu hồi: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/transcribe", nil)
	req.Header.Set(APIKeyHeader, plain)
	res, err := app.Test(req)
	if err != nil {
		t.Fatalf("gọi: %v", err)
	}
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("khoá đã thu hồi phải 401, được %d", res.StatusCode)
	}
}

func TestHashAPIKeyStable(t *testing.T) {
	a := HashAPIKey("  enote_abc  ")
	b := HashAPIKey("enote_abc")
	if a != b {
		t.Fatal("băm phải bỏ khoảng trắng đầu/cuối")
	}
	if len(a) != 64 {
		t.Fatalf("sha256 hex phải 64 ký tự, được %d", len(a))
	}
	if HashAPIKey("enote_abc") == HashAPIKey("enote_abd") {
		t.Fatal("hai khoá khác nhau không được cùng băm")
	}
}
