package services

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"cohere-stt-backend/internal/database"
	"cohere-stt-backend/internal/models"
)

func TestAskCrossMeeting_CitesSources(t *testing.T) {
	db := setupMeetingTestDB(t)
	if err := database.EnsureTranscriptFTS(db); err != nil {
		t.Fatal(err)
	}
	meetings := NewMeetingService(db)

	user := models.User{Username: "asker", OrgID: 1, Role: "member"}
	db.Create(&user)
	m, err := meetings.CreateMeeting("Giao ban", "D", time.Now(), time.Now(), user.ID)
	if err != nil {
		t.Fatal(err)
	}
	db.Create(&models.Transcript{MeetingID: m.ID, Text: "chot phuong an dien may tuan nay",
		Segments: `[{"text":"chot phuong an dien may","start":5.0,"end":9.0,"speaker":"SPEAKER_1","confidence":0.9}]`})

	resp := fmt.Sprintf(`{"answer":"Da chot phuong an dien may","citations":[
		{"meeting_id":%d,"timestamp":5.0,"quote":"chot phuong an dien may"},
		{"meeting_id":9999,"timestamp":0,"quote":"bia"},
		{"meeting_id":%d,"timestamp":5,"quote":"invented quote"},
		{"meeting_id":%d,"timestamp":999,"quote":"chot phuong an dien may"},
		{"meeting_id":%d,"timestamp":0,"quote":""}]}`, m.ID, m.ID, m.ID, m.ID)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":` + strconvQuote(resp) + `}}]}`))
	}))
	defer srv.Close()

	providers := NewAIProviderService(db, "", "", "")
	providers.db.Create(&models.AIProviderConfig{
		UserID: user.ID, Name: "test", BaseURL: srv.URL, APIKey: "k",
		Model: "m", IsDefault: true, IsEnabled: true,
	})
	ai := &AIService{providers: providers, client: srv.Client()}
	chat := NewMeetingChatService(db, meetings, ai)

	ans, err := chat.AskCrossMeeting(context.Background(), user.ID, 1, "member", "tuan nay chot phuong an gi?")
	if err != nil {
		t.Fatalf("AskCrossMeeting: %v", err)
	}
	if !strings.Contains(ans.Answer, "phuong an") {
		t.Fatalf("answer = %q", ans.Answer)
	}
	if len(ans.Citations) != 1 {
		t.Fatalf("citations = %+v, want 1 hop le", ans.Citations)
	}
	if ans.Citations[0].MeetingID != m.ID || ans.Citations[0].Timestamp != 5.0 {
		t.Fatalf("citation = %+v", ans.Citations[0])
	}
}
