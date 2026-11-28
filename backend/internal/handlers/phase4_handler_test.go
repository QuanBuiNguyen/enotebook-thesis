package handlers

import (
	"archive/zip"
	"bytes"
	"cohere-stt-backend/internal/models"
	"cohere-stt-backend/internal/services"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

func setupHandlerTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:handlers_%d?mode=memory&cache=shared", time.Now().UnixNano())), &gorm.Config{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(
		&models.User{}, &models.Org{}, &models.Meeting{}, &models.Transcript{},
		&models.Correction{}, &models.File{}, &models.Speaker{}, &models.MeetingNote{},
		&models.UserAsrConfig{}, &models.AIProviderConfig{}, &models.MeetingAISummary{},
		// Phải khớp AutoMigrate ở internal/database/db.go: xoá cuộc họp đụng
		// tới mọi bảng con, thiếu bảng nào là test lệch schema production.
		&models.MeetingAttendee{}, &models.TurnRecord{}, &models.SecretaryInsight{},
		&models.ActionItem{}, &models.CleanupTask{}, &models.SummaryTemplate{},
		&models.SpeakerProfile{}, &models.SpeakerEmbedding{}, &models.Translation{},
		// W12: nhật ký xoá/khôi phục/purge.
		&models.DeletionAudit{},
		&models.Folder{},
		// W12: chia sẻ thư mục (accessibleMeetingsQuery đọc bảng này).
		&models.FolderShare{},
	); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

func handlerTestApp(db *gorm.DB, auth *services.AuthService, meetings *services.MeetingService) *fiber.App {
	app := fiber.New()
	notes := NewNoteHandler(services.NewNoteService(db), meetings)
	stats := NewStatsHandler(services.NewStatsService(db), "")
	app.Post("/meetings/:id/notes", AuthMiddleware(auth), notes.CreateNote)
	app.Get("/meetings/:id/notes", AuthMiddleware(auth), notes.ListNotes)
	app.Get("/stats", AuthMiddleware(auth), stats.GetDashboardStats)
	return app
}

func handlerTestToken(t *testing.T, auth *services.AuthService, userID uint) string {
	t.Helper()
	token, err := auth.GenerateToken(userID, "tester", "member", 1)
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	return token
}

func doReq(t *testing.T, app *fiber.App, method, url, token, body string) *http.Response {
	t.Helper()
	var r *http.Request
	if body == "" {
		r = httptest.NewRequest(method, url, nil)
	} else {
		r = httptest.NewRequest(method, url, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := app.Test(r)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	return resp
}

func TestNoteEndpoints(t *testing.T) {
	db := setupHandlerTestDB(t)
	auth := services.NewAuthService("handler-test-secret")
	meetings := services.NewMeetingService(db)
	app := handlerTestApp(db, auth, meetings)

	u := models.User{Username: "noteuser", OrgID: 1, Role: "member"}
	db.Create(&u)
	other := models.User{Username: "noteother", OrgID: 1, Role: "member"}
	db.Create(&other)
	m, _ := meetings.CreateMeeting("T", "D", time.Now(), time.Now(), u.ID)
	om, _ := meetings.CreateMeeting("O", "D", time.Now(), time.Now(), other.ID)

	token := handlerTestToken(t, auth, u.ID)
	_ = om

	resp := doReq(t, app, "POST", fmt.Sprintf("/meetings/%d/notes", m.ID), token,
		`{"timestamp":12.5,"content":"chot phuong an"}`)
	if resp.StatusCode != fiber.StatusCreated {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("create status = %d, body %s", resp.StatusCode, body)
	}

	resp = doReq(t, app, "POST", fmt.Sprintf("/meetings/%d/notes", m.ID), token, `{"timestamp":1,"content":"  "}`)
	if resp.StatusCode != fiber.StatusBadRequest {
		t.Fatalf("empty content status = %d, want 400", resp.StatusCode)
	}

	resp = doReq(t, app, "GET", fmt.Sprintf("/meetings/%d/notes", m.ID), token, "")
	var listed struct {
		Notes []models.MeetingNote `json:"notes"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&listed); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(listed.Notes) != 1 || listed.Notes[0].Timestamp != 12.5 {
		t.Fatalf("notes = %+v", listed.Notes)
	}

	resp = doReq(t, app, "GET", fmt.Sprintf("/meetings/%d/notes", m.ID), "", "")
	if resp.StatusCode != fiber.StatusUnauthorized {
		t.Fatalf("no token status = %d, want 401", resp.StatusCode)
	}

	resp = doReq(t, app, "GET", fmt.Sprintf("/meetings/%d/notes", om.ID), token, "")
	if resp.StatusCode != fiber.StatusNotFound {
		t.Fatalf("other user meeting status = %d, want 404", resp.StatusCode)
	}
}

func TestStatsEndpoint(t *testing.T) {
	db := setupHandlerTestDB(t)
	auth := services.NewAuthService("handler-test-secret")
	meetings := services.NewMeetingService(db)
	app := handlerTestApp(db, auth, meetings)

	resp := doReq(t, app, "GET", "/stats", "", "")
	if resp.StatusCode != fiber.StatusUnauthorized {
		t.Fatalf("no token status = %d, want 401", resp.StatusCode)
	}

	u := models.User{Username: "statsuser", OrgID: 1, Role: "member"}
	db.Create(&u)
	token := handlerTestToken(t, auth, u.ID)
	resp = doReq(t, app, "GET", "/stats", token, "")
	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("stats status = %d", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	if !bytes.Contains(body, []byte("cuoc hop")) && !bytes.Contains(body, []byte("cuộc họp")) {
		t.Fatalf("stats missing meeting count block: %s", body[:200])
	}
	_ = meetings
}

func TestUpgradingMeetingsRenderAsProcessing(t *testing.T) {
	db := setupHandlerTestDB(t)
	auth := services.NewAuthService("handler-test-secret")
	meetings := services.NewMeetingService(db)
	handler := NewMeetingHandler(meetings, nil, nil, nil, nil, nil)
	app := fiber.New()
	app.Get("/meetings/table", AuthMiddleware(auth), handler.GetMeetingsTable)

	admin := models.User{Username: "admin", OrgID: 1, Role: "admin"}
	if err := db.Create(&admin).Error; err != nil {
		t.Fatalf("create admin: %v", err)
	}
	meeting, err := meetings.CreateMeeting("Dang nang cap", "D", time.Now(), time.Now(), admin.ID)
	if err != nil {
		t.Fatalf("create meeting: %v", err)
	}
	if _, err := meetings.UpdateMeeting(meeting.ID, "", "", time.Time{}, "upgrading"); err != nil {
		t.Fatalf("set upgrading: %v", err)
	}

	metrics := handler.getDashboardMetricsForScope(admin.ID, admin.OrgID, admin.Role)
	if metrics.ProcessingCount != 1 || metrics.PendingCount != 0 {
		t.Fatalf("upgrading metrics processing=%d pending=%d, want processing=1 pending=0", metrics.ProcessingCount, metrics.PendingCount)
	}

	token, err := auth.GenerateToken(admin.ID, admin.Username, admin.Role, admin.OrgID)
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	resp := doReq(t, app, "GET", "/meetings/table", token, "")
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("table status = %d: %s", resp.StatusCode, body)
	}
	if !bytes.Contains(body, []byte("Dang nang cap")) {
		t.Fatalf("table missing meeting row: %s", body)
	}
	if !bytes.Contains(body, []byte("Đang xử lý")) && !bytes.Contains(body, []byte("Dang xu ly")) {
		t.Fatalf("upgrading row should render as processing: %s", body)
	}
	if bytes.Contains(body, []byte("Hoàn thành")) || bytes.Contains(body, []byte("Hoan thanh")) {
		t.Fatalf("upgrading row should not render as completed: %s", body)
	}
}

func TestBuildMeetingDocx(t *testing.T) {
	meeting := &models.Meeting{ID: 7, Title: "Giao ban tuan 37"}
	tr := models.Transcript{MeetingID: 7, Text: "Noi dung bien ban"}
	sum := &services.MeetingAISummary{
		Overview:    "Tong quan",
		KeyPoints:   []string{"y 1"},
		Decisions:   []string{"chot A"},
		ActionItems: []string{"Viec: X | Nguoi phu trach: Tuan | Han: 20/09"},
	}
	data, err := buildMeetingDocx(meeting, tr, sum, nil)
	if err != nil {
		t.Fatalf("buildMeetingDocx: %v", err)
	}
	if len(data) < 4 || string(data[:2]) != "PK" {
		t.Fatal("output is not a zip/docx")
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("open docx zip: %v", err)
	}
	var docXML []byte
	for _, f := range zr.File {
		if f.Name == "word/document.xml" {
			rc, _ := f.Open()
			docXML, _ = io.ReadAll(rc)
			rc.Close()
		}
	}
	if len(docXML) == 0 {
		t.Fatal("docx missing word/document.xml")
	}
	if !bytes.Contains(docXML, []byte("Giao ban tuan 37")) {
		t.Fatal("docx missing meeting title")
	}
	if !bytes.Contains(docXML, []byte("Tong quan")) {
		t.Fatal("docx missing summary overview")
	}
}
