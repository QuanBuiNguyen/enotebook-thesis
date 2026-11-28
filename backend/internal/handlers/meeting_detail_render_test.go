package handlers

import (
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"cohere-stt-backend/internal/models"
	"cohere-stt-backend/internal/services"

	"github.com/gofiber/fiber/v2"
)

// Exercise the handler's actual arguments: dummy arguments inferred from the
// template cannot catch swapped HTML and numeric values at the call site.
func TestMeetingDetailRendersNotesAndExecutableMeetingID(t *testing.T) {
	db := setupHandlerTestDB(t)
	user := models.User{Username: "detail-render", Role: "member", OrgID: 1}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	meetings := services.NewMeetingService(db)
	meeting, err := meetings.CreateMeeting("Review <meeting>", "", time.Now(), time.Now(), user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(meeting).Update("status", "upgrading").Error; err != nil {
		t.Fatal(err)
	}
	note := models.MeetingNote{MeetingID: meeting.ID, UserID: user.ID, Timestamp: 4.5, Content: "Review note <safe>"}
	if err := db.Create(&note).Error; err != nil {
		t.Fatal(err)
	}
	handler := NewMeetingHandler(meetings, nil, nil, nil, nil, nil)
	auth := services.NewAuthService("handler-test-secret")
	app := fiber.New()
	app.Get("/meetings/:id/detail", AuthMiddleware(auth), handler.GetMeetingDetail)
	resp := doReq(t, app, "GET", fmt.Sprintf("/meetings/%d/detail", meeting.ID), handlerTestToken(t, auth, user.ID), "")
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("detail status = %d: %s", resp.StatusCode, body)
	}
	html := string(body)
	if strings.Contains(html, "%!") {
		t.Fatal("detail contains fmt error artifacts; handler arguments do not match the template")
	}
	for _, want := range []string{
		fmt.Sprintf(`hx-get="/api/meetings/%d/status"`, meeting.ID),
		"Review &lt;meeting&gt;", "Review note &lt;safe&gt;",
		fmt.Sprintf("const meetingId = %d;", meeting.ID),
		"function enoteTogglePlay(", "function enoteSeekToTranscript(",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("detail missing %q", want)
		}
	}
}
