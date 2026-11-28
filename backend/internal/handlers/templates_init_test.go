package handlers

// Trigger package-level init (mustLoadTemplate for all embedded templates).
// If any embed path is wrong, init panics and this test fails.
import "testing"

func TestTemplateEmbedInit(t *testing.T) {
	templates := []string{dashboardHTML, meetingDetailHTML, editMeetingFormHTML, meetingStatsHTML, summaryErrorHTML, aiSummaryHTML}
	if len(templates[0]) < 10 {
		t.Fatalf("dashboardHTML too short: %d", len(templates[0]))
	}
}
