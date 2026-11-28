package handlers

import "embed"

//go:embed templates/*.html
var embeddedTemplates embed.FS

// Template strings extracted from meeting_handler.go.
// Templates rendered with fmt.Sprintf keep that call-site exactly;
// templates that used string concatenation use {{PLACEHOLDER}} tokens
// replaced via strings.ReplaceAll (JSON payloads may contain "%" so
// they must not pass through fmt.Sprintf).

var (
	dashboardHTML       = mustLoadTemplate("templates/dashboard.html")
	meetingsPageHTML    = mustLoadTemplate("templates/meetings_page.html")
	voiceprintsPageHTML  = mustLoadTemplate("templates/voiceprints_page.html")
	meetingDetailHTML   = mustLoadTemplate("templates/meeting_detail.html")
	editMeetingFormHTML = mustLoadTemplate("templates/edit_meeting_form.html")
	meetingStatsHTML    = mustLoadTemplate("templates/meeting_stats.html")
	summaryErrorHTML    = mustLoadTemplate("templates/summary_error.html")
	aiSummaryHTML       = mustLoadTemplate("templates/ai_summary.html")
)

func mustLoadTemplate(name string) string {
	data, err := embeddedTemplates.ReadFile(name)
	if err != nil {
		panic("embedded template missing: " + name)
	}
	return string(data)
}
