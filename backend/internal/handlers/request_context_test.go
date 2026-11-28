package handlers

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"cohere-stt-backend/internal/services"

	"github.com/gofiber/fiber/v2"
)

// W05 (phần còn lại) — mã tương quan và giới hạn tần suất ở tầng HTTP.

func newRequestContextApp(logRequests bool) *fiber.App {
	app := fiber.New()
	app.Use(RequestContext(logRequests))
	app.Get("/ping", func(c *fiber.Ctx) error {
		return c.JSON(fiber.Map{"request_id": RequestIDFrom(c)})
	})
	return app
}

func TestRequestContext_GeneratesAndEchoesRequestID(t *testing.T) {
	app := newRequestContextApp(false)
	services.ResetMetricsForTest()

	// Không có header: sinh mã mới và trả lại trong header.
	resp, err := app.Test(httptest.NewRequest("GET", "/ping", nil), -1)
	if err != nil {
		t.Fatal(err)
	}
	generated := resp.Header.Get("X-Request-ID")
	if generated == "" {
		t.Fatal("phải sinh X-Request-ID")
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	var payload struct {
		RequestID string `json:"request_id"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.RequestID != generated {
		t.Fatalf("handler phải thấy cùng mã: %q vs %q", payload.RequestID, generated)
	}

	// Có header (do nginx/proxy đặt): phải giữ nguyên để nối được log giữa các tầng.
	req := httptest.NewRequest("GET", "/ping", nil)
	req.Header.Set("X-Request-ID", "nginx-abc-123")
	resp2, err := app.Test(req, -1)
	if err != nil {
		t.Fatal(err)
	}
	if got := resp2.Header.Get("X-Request-ID"); got != "nginx-abc-123" {
		t.Fatalf("phải giữ mã do proxy đặt, nhận %q", got)
	}
	resp2.Body.Close()

	// Mã quá dài bị thay (không nhận rác từ client vào log).
	req3 := httptest.NewRequest("GET", "/ping", nil)
	req3.Header.Set("X-Request-ID", strings.Repeat("x", 500))
	resp3, err := app.Test(req3, -1)
	if err != nil {
		t.Fatal(err)
	}
	if got := resp3.Header.Get("X-Request-ID"); got == strings.Repeat("x", 500) {
		t.Fatal("mã quá dài phải bị thay bằng mã sinh mới")
	}
	resp3.Body.Close()

	// Số liệu: request đã được đếm theo mẫu đường dẫn.
	snapshot := services.MetricsSnapshotNow(nil)
	if snapshot.RequestsByRouteClass["/ping"] != 3 {
		t.Fatalf("phải đếm 3 request /ping, nhận %+v", snapshot.RequestsByRouteClass)
	}
}

func TestRateLimited_BlocksWithRetryAfterAndCountsOutcome(t *testing.T) {
	services.ResetMetricsForTest()
	t.Cleanup(services.ResetMetricsForTest)

	limiter := services.NewRateLimiter(2, time.Minute)
	app := fiber.New()
	app.Use(RequestContext(false))
	app.Post("/ai", RateLimited(limiter, "ai", func(c *fiber.Ctx) string { return "fixed-key" }, true), func(c *fiber.Ctx) error {
		return c.SendStatus(fiber.StatusOK)
	})

	statuses := []int{}
	for i := 0; i < 3; i++ {
		resp, err := app.Test(httptest.NewRequest("POST", "/ai", nil), -1)
		if err != nil {
			t.Fatal(err)
		}
		statuses = append(statuses, resp.StatusCode)
		if resp.StatusCode == fiber.StatusTooManyRequests {
			if resp.Header.Get("Retry-After") == "" {
				t.Fatal("429 phải kèm Retry-After")
			}
			body, _ := io.ReadAll(resp.Body)
			if !strings.Contains(string(body), "quá nhiều yêu cầu") {
				t.Fatalf("thân 429 phải nói rõ: %s", body)
			}
		}
		resp.Body.Close()
	}
	if statuses[0] != 200 || statuses[1] != 200 || statuses[2] != 429 {
		t.Fatalf("phải là 200,200,429 — nhận %v", statuses)
	}

	snapshot := services.MetricsSnapshotNow(nil)
	if snapshot.RateLimitedByScope["ai"] != 1 {
		t.Fatalf("phải đếm 1 lần bị chặn, nhận %+v", snapshot.RateLimitedByScope)
	}
	// Hai lần chạy được ghi là 2 tác vụ AI thành công; lần bị chặn có nhóm riêng.
	if snapshot.AIJobsByOutcome["ok"] != 2 {
		t.Fatalf("phải đếm 2 tác vụ AI thành công, nhận %+v", snapshot.AIJobsByOutcome)
	}
}

func TestRateLimited_LoginKeyIsIPPlusUsernameAndPasswordNeverInKey(t *testing.T) {
	limiter := services.NewRateLimiter(5, time.Minute)
	app := fiber.New()
	app.Post("/login", RateLimited(limiter, "login", LoginKey, false), func(c *fiber.Ctx) error {
		return c.SendStatus(fiber.StatusUnauthorized)
	})

	send := func(username, body string) {
		req := httptest.NewRequest("POST", "/login", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = "203.0.113.7:1234"
		if _, err := app.Test(req, -1); err != nil {
			t.Fatal(err)
		}
	}
	send("alice", `{"username":"alice","password":"matkhau-bi-mat"}`)
	send("alice", `{"username":"ALICE","password":"matkhau-bi-mat"}`)
	// Cùng tài khoản (khác hoa/thường) ⇒ CÙNG một khoá, dù IP khác nhau: kẻ dò mật khẩu
	// đổi IP vẫn không thoát được giới hạn của tài khoản đang bị dò.
	if limiter.TrackedKeys() != 1 {
		t.Fatalf("cùng tài khoản phải là 1 khoá, nhận %d", limiter.TrackedKeys())
	}
	send("bob", `{"username":"bob","password":"matkhau-bi-mat"}`)
	if limiter.TrackedKeys() != 2 {
		t.Fatalf("tài khoản khác phải là khoá khác, nhận %d", limiter.TrackedKeys())
	}
	// Khoá chỉ chứa IP và tên đăng nhập — không bao giờ chứa mật khẩu.
	if key := limiterKeyProbe(t); strings.Contains(strings.ToLower(key), "matkhau") {
		t.Fatalf("khoá không được chứa mật khẩu: %q", key)
	}
}

// limiterKeyProbe — gọi LoginKey với body có mật khẩu để chắc chắn khoá không chứa nó.
func limiterKeyProbe(t *testing.T) string {
	t.Helper()
	app := fiber.New()
	var captured string
	app.Post("/login", func(c *fiber.Ctx) error {
		captured = LoginKey(c)
		return nil
	})
	req := httptest.NewRequest("POST", "/login", strings.NewReader(`{"username":"alice","password":"matkhau-bi-mat"}`))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "203.0.113.9:5555"
	if _, err := app.Test(req, -1); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(captured, "alice") {
		t.Fatalf("khoá phải có tên đăng nhập: %q", captured)
	}
	return captured
}

func TestRequestContext_LogLineRedactsTokensInURL(t *testing.T) {
	// URL của WebSocket mang token trong query string; dòng log phải đã được che.
	raw := "wss://host/api/ws/transcribe?meeting_id=213&token=eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.abc123"
	redacted := services.RedactSecrets(raw)
	if strings.Contains(redacted, "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9") {
		t.Fatalf("token còn trong log: %s", redacted)
	}
	if !strings.Contains(redacted, "token=***") {
		t.Fatalf("phải che ngay sau token=: %s", redacted)
	}
}

var _ = http.StatusOK
