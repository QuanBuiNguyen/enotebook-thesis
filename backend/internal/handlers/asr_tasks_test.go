package handlers

import (
	"cohere-stt-backend/internal/models"
	"cohere-stt-backend/internal/services"
	"cohere-stt-backend/internal/stt"
	"context"
	"fmt"
	"github.com/gofiber/fiber/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestReconcilerCompletesWithoutBrowserAndPreservesFailedUpgrade(t *testing.T) {
	db := setupHandlerTestDB(t)
	user := models.User{Username: "worker", Role: "member", OrgID: 1}
	db.Create(&user)
	m := models.Meeting{Title: "worker", UserID: user.ID, StartTime: time.Now(), Status: "processing", TaskID: "job"}
	db.Create(&m)
	failed := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failed {
			w.WriteHeader(404)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"completed","result":{"transcript":"saved result","segments":[],"speakers":[]}}`))
	}))
	defer server.Close()
	h := NewMeetingHandler(services.NewMeetingService(db), &stt.STTClient{ServiceURL: server.URL}, nil, nil, nil, nil)
	if err := h.ReconcileTasks(context.Background()); err != nil {
		t.Fatal(err)
	}
	db.First(&m, m.ID)
	if m.Status != "completed" {
		t.Fatalf("status=%s", m.Status)
	}
	var tr models.Transcript
	db.Where("meeting_id = ?", m.ID).First(&tr)
	if tr.Text != "Saved result." {
		t.Fatalf("text=%q", tr.Text)
	}
	db.Model(&m).Updates(map[string]interface{}{"status": "upgrading", "task_id": "lost"})
	failed = true
	if err := h.ReconcileTasks(context.Background()); err != nil {
		t.Fatal(err)
	}
	db.First(&m, m.ID)
	db.First(&tr, tr.ID)
	if m.Status != "completed" || m.TaskError == "" || tr.Text != "Saved result." {
		t.Fatalf("upgrade failure lost state: %+v %+v", m, tr)
	}
}

func TestStatusReadsOnlyAndFiltersUpgrading(t *testing.T) {
	db := setupHandlerTestDB(t)
	user := models.User{Username: "status", Role: "member", OrgID: 1}
	db.Create(&user)
	m := models.Meeting{Title: "Active upgrade", UserID: user.ID, StartTime: time.Now(), Status: "upgrading", TaskID: "task"}
	db.Create(&m)
	db.Create(&models.Meeting{Title: "Finished meeting", UserID: user.ID, StartTime: time.Now(), Status: "completed"})
	h := NewMeetingHandler(services.NewMeetingService(db), nil, nil, nil, nil, nil)
	auth := services.NewAuthService("handler-test-secret")
	token := handlerTestToken(t, auth, user.ID)
	app := fiber.New()
	app.Get("/meetings/:id/status", AuthMiddleware(auth), h.GetMeetingStatus)
	app.Get("/meetings/table", AuthMiddleware(auth), h.GetMeetingsTable)
	resp := doReq(t, app, "GET", fmt.Sprintf("/meetings/%d/status", m.ID), token, "")
	if resp.StatusCode != 200 {
		t.Fatalf("status=%d", resp.StatusCode)
	}
	resp.Body.Close()
	resp = doReq(t, app, "GET", "/meetings/table?status=processing", token, "")
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), "Active upgrade") || strings.Contains(string(body), "Finished meeting") {
		t.Fatal("status filter returned incorrect meetings")
	}
}

func TestSummaryProviderErrorHasFailureStatus(t *testing.T) {
	db := setupHandlerTestDB(t)
	user := models.User{Username: "summary-error", Role: "member", OrgID: 1}
	db.Create(&user)
	m := models.Meeting{Title: "summary", UserID: user.ID, StartTime: time.Now(), Status: "completed"}
	db.Create(&m)
	db.Create(&models.Transcript{MeetingID: m.ID, Text: "A sufficiently long transcript for a meeting summary."})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(502)
		w.Write([]byte("upstream unavailable"))
	}))
	defer upstream.Close()
	providers := services.NewAIProviderService(db, upstream.URL, "test-key", "test-model")
	h := NewMeetingHandler(services.NewMeetingService(db), nil, nil, services.NewAIService(providers), nil, nil)
	auth := services.NewAuthService("handler-test-secret")
	app := fiber.New()
	app.Post("/meetings/:id/summary", AuthMiddleware(auth), h.SaveAISummary)
	resp := doReq(t, app, "POST", fmt.Sprintf("/meetings/%d/summary", m.ID), handlerTestToken(t, auth, user.ID), "")
	defer resp.Body.Close()
	if resp.StatusCode != 502 {
		t.Fatalf("provider error returned %d, want 502", resp.StatusCode)
	}
}

func TestReconcilerTimesOutDurably(t *testing.T) {
	db := setupHandlerTestDB(t)
	started := time.Now().Add(-25 * time.Hour)
	m := models.Meeting{Title: "expired", UserID: 1, StartTime: started, Status: "processing", TaskID: "expired", TaskStartedAt: &started}
	db.Create(&m)
	h := NewMeetingHandler(services.NewMeetingService(db), nil, nil, nil, nil, nil)
	if err := h.ReconcileTasks(context.Background()); err != nil {
		t.Fatal(err)
	}
	db.First(&m, m.ID)
	if m.Status != "failed" || m.TaskError == "" {
		t.Fatalf("expired task = %+v", m)
	}
}

func TestFailedUpgradeWithoutTranscriptIsNotCompleted(t *testing.T) {
	db := setupHandlerTestDB(t)
	m := models.Meeting{Title: "empty", UserID: 1, StartTime: time.Now(), Status: "upgrading", TaskID: "lost"}
	db.Create(&m)
	h := NewMeetingHandler(services.NewMeetingService(db), nil, nil, nil, nil, nil)
	if err := h.failASRTask(m, "interrupted"); err != nil {
		t.Fatal(err)
	}
	db.First(&m, m.ID)
	if m.Status != "failed" {
		t.Fatalf("empty result marked %s", m.Status)
	}
}
