package handlers

import (
	"fmt"
	"strings"
	"testing"
)

// parseVerbs extracts Go fmt verbs from a template, ignoring literal '%' that
// appear in CSS/JS (e.g. "width: 100%"). Returns (verbKinds, argCount) where
// verbKinds[i] is the verb char for the i-th consuming verb. '%%' consumes
// no argument.
func parseVerbs(tpl string) ([]byte, int) {
	var verbs []byte
	i := 0
	for i < len(tpl) {
		if tpl[i] != '%' {
			i++
			continue
		}
		j := i + 1
		// skip flags, width, precision
		for j < len(tpl) && strings.ContainsRune("+-0 #.", rune(tpl[j])) {
			j++
		}
		// index form %[n]x
		if j < len(tpl) && tpl[j] == '[' {
			for j < len(tpl) && tpl[j] != ']' {
				j++
			}
			j++ // skip ']'
		}
		if j >= len(tpl) {
			break
		}
		switch tpl[j] {
		case '%':
			i = j + 1 // literal percent, no arg
			continue
		case 's', 'd', 'v', 'f', 'g', 'q', 'x', 'X', 'b', 'o', 't', 'e', 'E', 'c', 'U', 'p':
			verbs = append(verbs, tpl[j])
			i = j + 1
		default:
			// CSS percent or unrelated
			i = j + 1
		}
	}
	return verbs, len(verbs)
}

func dummyArgs(verbs []byte) []interface{} {
	args := make([]interface{}, len(verbs))
	for i, v := range verbs {
		if v == 'd' || v == 'b' || v == 'o' || v == 'x' || v == 'X' || v == 'U' || v == 'c' {
			args[i] = 7
		} else {
			args[i] = "dummy-value"
		}
	}
	return args
}

func TestTemplateRenderNoArtifacts(t *testing.T) {
	templates := map[string]struct {
		html string
		// minimum expected render length (sanity that the template is real)
		minLen int
	}{
		"editMeetingFormHTML": {editMeetingFormHTML, 500},
		"meetingDetailHTML":   {meetingDetailHTML, 20000},
		"meetingStatsHTML":    {meetingStatsHTML, 100},
		"summaryErrorHTML":    {summaryErrorHTML, 300},
		"aiSummaryHTML":       {aiSummaryHTML, 300},
	}
	for name, tc := range templates {
		t.Run(name, func(t *testing.T) {
			if len(tc.html) < tc.minLen {
				t.Fatalf("template too short: %d chars (want >= %d)", len(tc.html), tc.minLen)
			}
			verbs, n := parseVerbs(tc.html)
			t.Logf("%s: %d verbs (%q), %d chars", name, n, verbs, len(tc.html))
			out := fmt.Sprintf(tc.html, dummyArgs(verbs)...)
			if strings.Contains(out, "%!") {
				t.Fatalf("rendered output contains fmt artifact: %.200s", out)
			}
			// every %s/%d verb must have been consumed -> no "%s" literals left
			for _, v := range []byte{'s', 'd', 'v', 'f'} {
				if strings.Contains(out, "%"+string(v)) {
					t.Fatalf("unconsumed verb %%%s remains in output", string(v))
				}
			}
			if len(out) < tc.minLen {
				t.Fatalf("render too short: %d (want >= %d)", len(out), tc.minLen)
			}
		})
	}
}

// dashboardHTML uses {{PLACEHOLDER}} + strings.ReplaceAll (payloads may contain '%').
func TestDashboardTemplatePlaceholders(t *testing.T) {
	placeholders := []string{
		"{{ACTIVITY_LABELS}}", "{{ACTIVITY_COUNTS}}",
		"{{STATUS_LABELS}}", "{{STATUS_COUNTS}}",
		"{{CHARTS_CLASS}}", "{{CHARTS_EMPTY_CLASS}}",
		"{{ACTIVITY_CHART_CLASS}}", "{{ACTIVITY_NOTE_CLASS}}", "{{ACTIVITY_NOTE_TEXT}}",
		// H1 của Tổng quan là ngày hôm nay (thứ + dd/mm/yyyy). Thiếu một trong hai là
		// người dùng thấy chuỗi {{...}} trên màn hình.
		"{{TODAY_DOW}}", "{{TODAY_NUM}}",
	}
	for _, ph := range placeholders {
		if !strings.Contains(dashboardHTML, ph) {
			t.Fatalf("dashboard HTML missing placeholder %s", ph)
		}
	}
	if strings.Contains(dashboardHTML, "%!") || strings.Contains(dashboardHTML, "{{") == false {
		t.Fatal("dashboard HTML unexpected state")
	}
	// simulate the handler's ReplaceAll chain
	html := dashboardHTML
	for _, ph := range placeholders {
		html = strings.ReplaceAll(html, ph, `["dummy"]`)
	}
	if strings.Contains(html, "{{") {
		t.Fatal("unreplaced {{PLACEHOLDER}} remains after ReplaceAll")
	}
}
