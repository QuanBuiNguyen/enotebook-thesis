package handlers

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"

	"cohere-stt-backend/internal/models"
	"cohere-stt-backend/internal/services"
)

// Lỗi AI trên màn hình cuộc họp phải TỚI ĐƯỢC MẮT NGƯỜI DÙNG.
//
// HTMX 1.9 KHÔNG hoán đổi nội dung khi mã trả về là 4xx/5xx. Vì vậy một banner lỗi gửi kèm 502
// là banner người dùng không bao giờ thấy: vùng #summary-content đứng yên như bị treo, còn mã
// lỗi + hướng dẫn xử lý (thứ nói được phải sửa gì) bị nuốt. Đó chính là "lỗi giao diện" đi kèm
// mỗi lần AI lỗi.
//
// Hợp đồng: lượt gọi từ GIAO DIỆN (HX-Request) ⇒ 200 kèm banner; phía MÁY ĐỌC (script kiểm,
// giám sát) ⇒ giữ nguyên 502/500 để không làm mất tín hiệu giám sát.

func summaryFixture(t *testing.T) (*fiber.App, string, uint) {
	t.Helper()
	db := setupHandlerTestDB(t)
	user := models.User{Username: "summary-swap", Role: "member", OrgID: 1}
	db.Create(&user)
	m := models.Meeting{Title: "summary", UserID: user.ID, StartTime: time.Now(), Status: "completed"}
	db.Create(&m)
	db.Create(&models.Transcript{MeetingID: m.ID, Text: "Một bản ghi đủ dài để dịch vụ tóm tắt chạy thật."})

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(502)
		w.Write([]byte("upstream unavailable"))
	}))
	t.Cleanup(upstream.Close)
	providers := services.NewAIProviderService(db, upstream.URL, "test-key", "test-model")
	h := NewMeetingHandler(services.NewMeetingService(db), nil, nil, services.NewAIService(providers), nil, nil)
	auth := services.NewAuthService("handler-test-secret")

	app := fiber.New()
	app.Get("/meetings/:id/summary", AuthMiddleware(auth), h.GetSummary)
	app.Post("/meetings/:id/summary", AuthMiddleware(auth), h.SaveAISummary)
	return app, handlerTestToken(t, auth, user.ID), m.ID
}

func doReqHX(t *testing.T, app *fiber.App, method, url, token string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, url, nil)
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	r.Header.Set("HX-Request", "true")
	resp, err := app.Test(r)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	buf := make([]byte, 0)
	tmp := make([]byte, 4096)
	for {
		n, readErr := resp.Body.Read(tmp)
		buf = append(buf, tmp[:n]...)
		if readErr != nil || n == 0 {
			break
		}
	}
	_ = resp.Body.Close()
	rec := httptest.NewRecorder()
	rec.Code = resp.StatusCode
	rec.Body.Write(buf)
	return rec
}

func TestSummaryError_HTMXNhanDuocBanner_MayDocVanThay502(t *testing.T) {
	app, token, id := summaryFixture(t)

	for _, tt := range []struct {
		method string
		banner string
	}{
		{"GET", "Chưa gọi được AI provider"},
		{"POST", "Chưa lưu được bản tóm tắt"},
	} {
		path := fmt.Sprintf("/meetings/%d/summary", id)
		if tt.method == "GET" {
			path += "?refresh=1"
		}
		hx := doReqHX(t, app, tt.method, path, token)
		if hx.Code != 200 {
			t.Fatalf("%s kèm HX-Request: nhận %d, muốn 200 (HTMX chỉ hoán đổi khi 2xx)", tt.method, hx.Code)
		}
		if !strings.Contains(hx.Body.String(), tt.banner) {
			t.Fatalf("%s kèm HX-Request: thân phải chứa banner %q để người dùng thấy lỗi:\n%s",
				tt.method, tt.banner, hx.Body.String()[:400])
		}

		plain := doReq(t, app, tt.method, path, token, "")
		defer plain.Body.Close()
		want := 502
		if tt.method == "POST" {
			want = 502
		}
		if plain.StatusCode != want {
			t.Fatalf("%s không kèm HX-Request: nhận %d, muốn %d (giữ tín hiệu giám sát)",
				tt.method, plain.StatusCode, want)
		}
	}
}
