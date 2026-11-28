package handlers

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cohere-stt-backend/internal/models"

	"github.com/glebarez/sqlite"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// Nghiệm thu của công tắc tóm tắt tự động, kiểm trên CSDL thật:
//   - bật/tắt sinh ĐÚNG MỘT hàng vết kiểm, đủ bốn trường;
//   - tắt GIỮA LÚC JOB ĐANG CHẠY không giết job (job vẫn pending sau khi tắt) — đây là
//     yêu cầu "chỉ cai đường tự động", không phải "huỷ việc đang làm";
//   - quản trị không kiêm người tạo thì bị từ chối (403).
func TestAIConsentToggle(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "consent.db")), &gorm.Config{})
	if err != nil {
		t.Fatalf("mở sqlite: %v", err)
	}
	if sqldb, err := db.DB(); err == nil {
		defer sqldb.Close()
	}
	if err := db.AutoMigrate(&models.Meeting{}, &models.AIConsentAudit{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	m := models.Meeting{Title: "GIEO-consent", UserID: 7, StartTime: time.Now()}
	if err := db.Create(&m).Error; err != nil {
		t.Fatalf("tạo cuộc họp: %v", err)
	}

	h := &MeetingHandler{db: db}
	app := fiber.New()
	app.Post("/api/meetings/:id/ai-auto", func(c *fiber.Ctx) error {
		c.Locals("user_id", 7)
		c.Locals("role", "user")
		c.Locals("org_id", 1)
		return h.SetMeetingAIAuto(c)
	})
	app.Post("/api/meetings/:id/ai-auto-admin", func(c *fiber.Ctx) error {
		c.Locals("user_id", 99) // quản trị KHÔNG phải người tạo
		c.Locals("role", "admin")
		c.Locals("org_id", 1)
		return h.SetMeetingAIAuto(c)
	})

	// Giả lập job tự động ĐANG CHẠY cho cuộc họp này.
	markAutoSummary(m.ID, true)
	defer markAutoSummary(m.ID, false)

	post := func(path, body string) (int, map[string]any) {
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		res, err := app.Test(req)
		if err != nil {
			t.Fatalf("gọi %s: %v", path, err)
		}
		var out map[string]any
		_ = json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}

	code, body := post("/api/meetings/1/ai-auto", `{"enabled":false}`)
	if code != 200 {
		t.Fatalf("người tạo phải đổi được, nhận %d", code)
	}
	if body["job_state"] != "pending" {
		t.Fatalf("vết kiểm phải ghi job đang chạy, nhận %v", body["job_state"])
	}
	if !isAutoSummaryPending(m.ID) {
		t.Fatal("tắt công tắc mà giết job đang chạy — sai yêu cầu")
	}
	var meeting models.Meeting
	db.First(&meeting, m.ID)
	if !meeting.AIAutoOff {
		t.Fatal("cờ ai_auto_off chưa được bật")
	}

	var rows []models.AIConsentAudit
	db.Order("id").Find(&rows)
	if len(rows) != 1 {
		t.Fatalf("phải có đúng 1 hàng vết kiểm, có %d", len(rows))
	}
	r := rows[0]
	if r.MeetingID != m.ID || r.ActorID != 7 || r.ActorName == "" || r.JobState != "pending" || r.Enabled {
		t.Fatalf("hàng vết kiểm thiếu trường: %+v", r)
	}

	// Quản trị không kiêm người tạo: chỉ xem.
	if code, _ := post("/api/meetings/1/ai-auto-admin", `{"enabled":true}`); code != 403 {
		t.Fatalf("quản trị không phải người tạo phải bị 403, nhận %d", code)
	}
	var n int64
	db.Model(&models.AIConsentAudit{}).Count(&n)
	if n != 1 {
		t.Fatalf("lần bị từ chối không được ghi vết kiểm, đang có %d hàng", n)
	}
}
