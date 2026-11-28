package handlers

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
)

// TestSaveTranscriptDocumentHTMLPanic — tái hiện full handler với field html.
func TestSaveTranscriptDocumentHTMLPanic(t *testing.T) {
	app := fiber.New()
	app.Post("/api/transcripts/:id/document", func(c *fiber.Ctx) error {
		type Request struct {
			HTML string `json:"html" form:"html"`
			Text string `json:"text" form:"text"`
		}
		var req Request
		if err := c.BodyParser(&req); err != nil {
			return c.Status(400).JSON(fiber.Map{"error": err.Error()})
		}
		cleanHTML := sanitizeTranscriptHTML(req.HTML)
		return c.JSON(fiber.Map{"status": "ok", "html_len": len(cleanHTML)})
	})

	run := func(body string) string {
		req := httptest.NewRequest("POST", "/api/transcripts/94/document", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := app.Test(req)
		if err != nil {
			t.Fatalf("request %q: %v", body, err)
		}
		return strings.TrimSpace(resp.Status)
	}

	t.Run("NoPanicWithHTML", func(t *testing.T) {
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("PANIC: %v", r)
			}
		}()
		for _, body := range []string{
			`{"html":"a"}`,
			`{"html":"a","text":"a"}`,
			`{"html":"<p>hello <b>world</b></p>"}`,
			`{"html":"<script>alert(1)</script><p>safe</p>"}`,
			`{"html":"<img src=x onerror=alert(1)>"}`,
			`{"html":"<a href='javascript:x'>l</a>"}`,
		} {
			if s := run(body); !strings.Contains(s, "200") {
				t.Fatalf("body %q → %s", body, s)
			}
		}
	})
}

// TestSanitizeTranscriptHTML — kiểm tra sanitizer xóa đúng nội dung nguy hiểm.
func TestSanitizeTranscriptHTML(t *testing.T) {
	cases := []struct{ name, in, notWant string }{
		{"script-block", `<script>alert(1)</script><p>keep</p>`, "alert"},
		{"style-block", `<style>body{}</style><p>keep</p>`, "body{}"},
		{"event-handler", `<p onclick="evil()">x</p>`, "onclick"},
		{"js-protocol", `<a href="javascript:bad()">x</a>`, "javascript:bad"},
		{"data-protocol", `<a href="data:text/html,bad">x</a>`, "data:text/html"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := sanitizeTranscriptHTML(tc.in)
			if strings.Contains(got, tc.notWant) {
				t.Fatalf("sanitize còn chứa %q: %q", tc.notWant, got)
			}
			if !strings.Contains(got, "keep") && tc.name != "event-handler" && tc.name != "js-protocol" && tc.name != "data-protocol" {
				t.Fatalf("sanitize mất nội dung hợp lệ: %q", got)
			}
		})
	}
}
