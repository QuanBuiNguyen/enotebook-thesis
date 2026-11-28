package handlers

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cohere-stt-backend/internal/models"
	"cohere-stt-backend/internal/services"

	"github.com/gofiber/fiber/v2"
)

// W09 — kiểm tầng URL UI: deep link trả khung, HTMX trả mảnh, mảnh phải có token,
// view quản trị phải là admin, và cờ tắt phải quay về hành vi cũ.
//
// Đây là lớp chứng minh nối dây: nếu ai đó quên xác thực nhánh mảnh HTML thì lỗ hổng
// nằm ở đây; nếu quên chặn vai trò thì mục quản trị lộ ra ở đây.

// pointUIShellAtRepo — trỏ khung SPA về tệp thật của repo. Bắt buộc cho mọi test chạm
// nhánh "điều hướng đầy đủ": mặc định là "./public/index.html" (đúng trong container,
// sai khi test chạy ở internal/handlers). Tạo tệp tạm sẽ hỏng trên Windows vì SendFile
// giữ tay cầm mở, nên dùng chính tệp trong repo.
func pointUIShellAtRepo(t *testing.T) {
	t.Helper()
	shell := filepath.Join("..", "..", "public", "index.html")
	if _, err := os.Stat(shell); err != nil {
		t.Fatalf("không thấy khung %s: %v", shell, err)
	}
	UIShellPath = shell
	t.Cleanup(func() { UIShellPath = "./public/index.html" })
}

type uiPageFixture struct {
	app    *fiber.App
	auth   *services.AuthService
	svc    *services.MeetingService
	owner  models.User
	member models.User
	admin  models.User
}

func newUIPageFixture(t *testing.T) *uiPageFixture {
	t.Helper()
	db := setupHandlerTestDB(t)
	if err := db.AutoMigrate(&models.Folder{}, &models.FolderShare{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	svc := services.NewMeetingService(db)
	auth := services.NewAuthService("w09-local-only")

	f := &uiPageFixture{svc: svc, auth: auth}
	suffix := strings.TrimPrefix(t.Name(), "Test")
	f.owner = models.User{Username: "w09-owner-" + suffix, Role: "member", OrgID: 1}
	f.member = models.User{Username: "w09-member-" + suffix, Role: "member", OrgID: 1}
	f.admin = models.User{Username: "w09-admin-" + suffix, Role: "admin", OrgID: 1}
	for _, u := range []*models.User{&f.owner, &f.member, &f.admin} {
		if err := db.Create(u).Error; err != nil {
			t.Fatalf("tạo người dùng: %v", err)
		}
	}

	pointUIShellAtRepo(t)

	mh := NewMeetingHandler(svc, nil, nil, nil, nil, nil)
	f.app = fiber.New()
	f.app.Get("/dashboard", UIPage(auth, mh.GetDashboard, false, true))
	f.app.Get("/users", UIPage(auth, func(c *fiber.Ctx) error { return c.SendString("trang quản trị") }, true, true))
	f.app.Get("/off", UIPage(auth, mh.GetDashboard, false, false))
	f.app.Get("/meetings/:id", UIPage(auth, mh.GetMeetingDetail, false, true))
	return f
}

func (f *uiPageFixture) do(t *testing.T, path string, u *models.User, htmx bool) (int, string, http.Header) {
	t.Helper()
	req, err := http.NewRequest("GET", path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if u != nil {
		token, err := f.auth.GenerateToken(u.ID, u.Username, u.Role, u.OrgID)
		if err != nil {
			t.Fatalf("token: %v", err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if htmx {
		req.Header.Set("HX-Request", "true")
	}
	resp, err := f.app.Test(req, -1)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, strings.TrimSpace(string(raw)), resp.Header
}

// Deep link: gõ địa chỉ / F5 / copy URL sang tab khác → trả khung, KHÔNG cần token
// (khung chỉ là khung; dữ liệu vẫn phải qua API có xác thực).
func TestUIPage_FullNavigationServesShell(t *testing.T) {
	f := newUIPageFixture(t)

	code, body, header := f.do(t, "/dashboard", nil, false)
	if code != 200 {
		t.Fatalf("điều hướng đầy đủ phải là 200, nhận %d", code)
	}
	if !strings.Contains(body, `id="main-area"`) {
		t.Fatalf("phải trả khung có #main-area, nhận: %.120s", body)
	}
	if got := header.Get("Cache-Control"); got != "no-store" {
		t.Fatalf("khung phải có Cache-Control no-store (tránh Back hiện bản cũ sau đăng xuất), nhận %q", got)
	}
}

// HTMX gọi cùng URL đó → trả mảnh HTML, BẮT BUỘC token.
func TestUIPage_FragmentRequiresToken(t *testing.T) {
	f := newUIPageFixture(t)

	if code, _, _ := f.do(t, "/dashboard", nil, true); code != 401 {
		t.Fatalf("mảnh không token phải là 401, nhận %d", code)
	}
	code, body, _ := f.do(t, "/dashboard", &f.owner, true)
	if code != 200 {
		t.Fatalf("mảnh có token phải là 200, nhận %d", code)
	}
	if strings.Contains(body, `id="main-area"`) {
		t.Fatal("nhánh HTMX phải trả MẢNH, không được trả khung")
	}
	if len(body) < 200 {
		t.Fatalf("mảnh Tổng quan trông rỗng: %.120s", body)
	}
}

// Mục chỉ dành cho quản trị: thành viên 403, admin 200.
func TestUIPage_AdminOnlyViewIsGated(t *testing.T) {
	f := newUIPageFixture(t)

	if code, _, _ := f.do(t, "/users", &f.member, true); code != 403 {
		t.Fatalf("thành viên vào /users phải là 403, nhận %d", code)
	}
	if code, body, _ := f.do(t, "/users", &f.admin, true); code != 200 || !strings.Contains(body, "trang quản trị") {
		t.Fatalf("admin vào /users phải là 200 + nội dung, nhận %d %.80s", code, body)
	}
}

// Tắt cờ: mọi URL UI quay về hành vi cũ (chuyển hướng về "/"), đây là đường lùi.
func TestUIPage_DisabledRedirectsToRoot(t *testing.T) {
	f := newUIPageFixture(t)

	code, _, header := f.do(t, "/off", nil, false)
	if code != 302 {
		t.Fatalf("khi tắt phải chuyển hướng 302, nhận %d", code)
	}
	if header.Get("Location") != "/" {
		t.Fatalf("đích chuyển hướng phải là /, nhận %q", header.Get("Location"))
	}
}

// /meetings/:id là URL THẬT của biên bản: người ngoài phạm vi vẫn 404 như API,
// nghĩa là deep link không mở thêm đường rò dữ liệu nào.
func TestUIPage_MeetingDeepLinkKeepsScopeRules(t *testing.T) {
	f := newUIPageFixture(t)

	meeting, err := f.svc.CreateMeeting("họp deep link", "", time.Now(), time.Now(), f.owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	path := "/meetings/" + numStr(meeting.ID)

	code, body, _ := f.do(t, path, &f.owner, true)
	if code != 200 {
		t.Fatalf("chủ cuộc họp mở deep link phải là 200, nhận %d", code)
	}
	if !strings.Contains(body, "họp deep link") {
		t.Fatalf("mảnh biên bản phải chứa dữ liệu cuộc họp, nhận: %.160s", body)
	}
	if code, _, _ := f.do(t, path, &f.member, true); code != 404 {
		t.Fatalf("người ngoài phạm vi phải là 404, nhận %d", code)
	}
}
