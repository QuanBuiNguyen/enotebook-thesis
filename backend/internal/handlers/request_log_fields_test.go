package handlers

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"log/slog"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"cohere-stt-backend/internal/logging"
	"cohere-stt-backend/internal/services"

	"github.com/gofiber/fiber/v2"
)

// Dòng log mỗi request phải ĐỌC ĐƯỢC BẰNG MÁY: có mức theo mã trạng thái và mã
// tương quan. Trước đây nó là một chuỗi văn bản nên không lọc được 5xx.
func TestRequestContext_LogsStructuredLineWithLevel(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	logging.SetupWith(&buf, "json", "info")
	t.Cleanup(func() {
		slog.SetDefault(prev)
		log.SetOutput(os.Stderr)
		log.SetFlags(log.LstdFlags)
	})
	services.ResetMetricsForTest()

	app := fiber.New()
	app.Use(RequestContext(true))
	app.Get("/ok", func(c *fiber.Ctx) error { return c.SendStatus(fiber.StatusOK) })
	app.Get("/deny", func(c *fiber.Ctx) error { return c.SendStatus(fiber.StatusForbidden) })
	app.Get("/boom", func(c *fiber.Ctx) error { return c.SendStatus(fiber.StatusBadGateway) })

	for _, path := range []string{"/ok", "/deny", "/boom"} {
		resp, err := app.Test(httptest.NewRequest("GET", path, nil), -1)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if resp.Header.Get("X-Request-ID") == "" {
			t.Errorf("%s: thiếu header X-Request-ID", path)
		}
	}

	type record struct {
		Level     string  `json:"level"`
		Msg       string  `json:"msg"`
		RequestID string  `json:"request_id"`
		Path      string  `json:"path"`
		Status    int     `json:"status"`
		MS        float64 `json:"ms"`
	}
	var byPath = map[string]record{}
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if line == "" {
			continue
		}
		var r record
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatalf("dòng log không phải JSON: %v (%q)", err, line)
		}
		if r.Msg == "request" {
			byPath[r.Path] = r
		}
	}

	want := map[string]string{"/ok": "INFO", "/deny": "WARN", "/boom": "ERROR"}
	for path, level := range want {
		r, ok := byPath[path]
		if !ok {
			t.Fatalf("thiếu dòng log cho %s (có %d dòng request)", path, len(byPath))
		}
		if r.Level != level {
			t.Errorf("%s: mức phải là %s, có %s", path, level, r.Level)
		}
		if r.RequestID == "" {
			t.Errorf("%s: dòng log phải mang request_id", path)
		}
	}
	if byPath["/boom"].Status != fiber.StatusBadGateway {
		t.Errorf("status sai: %d", byPath["/boom"].Status)
	}
	if byPath["/boom"].MS < 0 {
		t.Errorf("ms không hợp lệ: %v", byPath["/boom"].MS)
	}
}

// Mã tương quan phải đi được tới client để người dùng đọc cho quản trị viên.
func TestRequestContext_ClientSuppliedIDIsKept(t *testing.T) {
	prev := slog.Default()
	logging.SetupWith(io.Discard, "text", "info")
	t.Cleanup(func() { slog.SetDefault(prev) })

	app := fiber.New()
	app.Use(RequestContext(false))
	app.Get("/ping", func(c *fiber.Ctx) error {
		return c.JSON(fiber.Map{"request_id": RequestIDFrom(c)})
	})

	req := httptest.NewRequest("GET", "/ping", nil)
	req.Header.Set("X-Request-ID", "tu-nginx-123")
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatal(err)
	}
	if got := resp.Header.Get("X-Request-ID"); got != "tu-nginx-123" {
		t.Errorf("phải giữ mã do proxy gửi, có %q", got)
	}
}
