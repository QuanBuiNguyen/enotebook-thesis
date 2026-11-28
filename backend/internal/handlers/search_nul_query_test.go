package handlers

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"testing"
	"time"

	"cohere-stt-backend/internal/database"
	"cohere-stt-backend/internal/models"
	"cohere-stt-backend/internal/services"

	"github.com/gofiber/fiber/v2"
)

// Tìm kiếm nhận `q` từ URL nên người dùng gửi được BYTE NUL (`?q=%00`). SQLite cắt
// câu lệnh tại NUL ⇒ FTS5 báo "unterminated string" ⇒ trước bản vá này là 500.
// Hai điều khoá ở tầng HTTP: NUL không làm hỏng yêu cầu, và chữ quanh NUL vẫn được
// tìm (bỏ NUL chứ không bỏ cả câu).
func TestSearchTranscripts_NulByteInQuery(t *testing.T) {
	db := setupHandlerTestDB(t)
	if err := database.EnsureTranscriptFTS(db); err != nil {
		t.Fatalf("EnsureTranscriptFTS: %v", err)
	}
	svc := services.NewMeetingService(db)
	auth := services.NewAuthService("w12l-search-local")

	suffix := "nul"
	user := models.User{Username: "w12l-search-" + suffix, Role: "member", OrgID: 7710}
	if err := db.Create(&user).Error; err != nil {
		t.Fatalf("tạo người dùng: %v", err)
	}
	meeting, err := svc.CreateMeeting("Hop nul", "", time.Now(), time.Now(), user.ID)
	if err != nil {
		t.Fatalf("tạo cuộc họp: %v", err)
	}
	if err := db.Create(&models.Transcript{
		MeetingID: meeting.ID,
		Text:      "hop giao ban dau tuan",
		Segments:  `[{"text":"hop giao ban","start":3.5}]`,
	}).Error; err != nil {
		t.Fatalf("tạo bản ghi lời: %v", err)
	}

	h := NewMeetingHandler(svc, nil, nil, nil, nil, nil)
	app := fiber.New()
	app.Get("/api/search/transcripts", AuthMiddleware(auth), h.SearchTranscripts)

	token, err := auth.GenerateToken(user.ID, user.Username, user.Role, user.OrgID)
	if err != nil {
		t.Fatalf("token: %v", err)
	}

	call := func(rawQuery string) (int, []services.SearchHit) {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, "/api/search/transcripts?q="+rawQuery, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := app.Test(req, -1)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		var hits []services.SearchHit
		_ = json.Unmarshal(body, &hits)
		return resp.StatusCode, hits
	}

	// (1) Chỉ có NUL: phải 200 (trước đây 500 vì FTS5 "unterminated string").
	if code, _ := call("%00"); code != fiber.StatusOK {
		t.Fatalf("q=%%00 phải trả 200, có %d", code)
	}
	// (2) Nhiều NUL liền nhau cũng vậy.
	if code, _ := call("%00%00%00"); code != fiber.StatusOK {
		t.Fatalf("q=%%00%%00%%00 phải trả 200")
	}
	// (3) NUL chen giữa câu: bỏ NUL, phần chữ còn lại vẫn phải tìm ra cuộc họp.
	code, hits := call(url.QueryEscape("hop\x00giao"))
	if code != fiber.StatusOK {
		t.Fatalf("q có NUL ở giữa phải trả 200, có %d", code)
	}
	if len(hits) != 1 || hits[0].MeetingID != meeting.ID {
		t.Fatalf("phải tìm được đúng cuộc họp đã tạo, có %+v", hits)
	}
	// (4) Ngoặc kép lạc vẫn không được làm hỏng yêu cầu.
	if code, _ := call(url.QueryEscape(`hop" OR "khac`)); code != fiber.StatusOK {
		t.Fatalf("q có nháy kép lạc phải trả 200, có %d", code)
	}
}
