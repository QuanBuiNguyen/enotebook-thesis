package handlers

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"cohere-stt-backend/internal/models"
	"cohere-stt-backend/internal/services"

	"github.com/gofiber/fiber/v2"
)

// W12 (giao diện) — màn Thùng rác: hiển thị đúng phạm vi, có nút khôi phục/xoá vĩnh viễn,
// và không lộ cuộc họp của người khác.
//
// Lớp này chứng minh nối dây: quy tắc phạm vi nằm trong service, nhưng nếu màn hình đọc
// sai nguồn (ví dụ bỏ quên bộ lọc phạm vi) thì người dùng sẽ thấy cuộc họp của người khác.

type trashPageFixture struct {
	app    *fiber.App
	auth   *services.AuthService
	svc    *services.MeetingService
	owner  models.User
	other  models.User
	marked *models.Meeting
}

func newTrashPageFixture(t *testing.T) *trashPageFixture {
	t.Helper()
	db := setupHandlerTestDB(t)
	svc := services.NewMeetingService(db)
	auth := services.NewAuthService("w12-trash-local")

	f := &trashPageFixture{svc: svc, auth: auth}
	suffix := strings.TrimPrefix(t.Name(), "Test")
	f.owner = models.User{Username: "w12-trash-owner-" + suffix, Role: "member", OrgID: 1}
	f.other = models.User{Username: "w12-trash-other-" + suffix, Role: "member", OrgID: 2}
	for _, u := range []*models.User{&f.owner, &f.other} {
		if err := db.Create(u).Error; err != nil {
			t.Fatalf("tạo người dùng: %v", err)
		}
	}

	f.marked, _ = svc.CreateMeeting("w12 cuộc họp bỏ đi "+suffix, "", time.Now(), time.Now(), f.owner.ID)
	if _, err := svc.CreateMeeting("w12 cuộc họp còn lại "+suffix, "", time.Now(), time.Now(), f.owner.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.TrashMeetingsScoped([]uint{f.marked.ID}, f.owner.ID, f.owner.OrgID, "member", "xoá trong test"); err != nil {
		t.Fatalf("xoá mềm: %v", err)
	}

	pointUIShellAtRepo(t)

	th := NewTrashHandler(svc)
	f.app = fiber.New()
	f.app.Get("/trash", UIPage(auth, th.GetTrashPage, false, true))
	return f
}

func (f *trashPageFixture) get(t *testing.T, u *models.User, htmx bool) (int, string) {
	t.Helper()
	req, err := http.NewRequest("GET", "/trash", nil)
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
		t.Fatalf("GET /trash: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw)
}

// Cuộc họp đã xoá hiện trong thùng rác kèm lý do/người xoá và hai nút thao tác.
func TestTrashPage_ShowsDeletedMeetingWithActions(t *testing.T) {
	f := newTrashPageFixture(t)

	code, body := f.get(t, &f.owner, true)
	if code != 200 {
		t.Fatalf("phải là 200, nhận %d", code)
	}
	if !strings.Contains(body, "w12 cuộc họp bỏ đi") {
		t.Fatalf("cuộc họp đã xoá phải có trong thùng rác, nhận: %.200s", body)
	}
	if strings.Contains(body, "w12 cuộc họp còn lại") {
		t.Fatal("cuộc họp chưa xoá KHÔNG được nằm trong thùng rác")
	}
	if !strings.Contains(body, f.owner.Username) {
		t.Fatal("phải hiện tên người xoá, không chỉ mã số")
	}
	if !strings.Contains(body, "xoá trong test") {
		t.Fatal("phải hiện lý do xoá")
	}
	for _, marker := range []string{`data-trash-action="restore"`, `data-trash-action="purge"`} {
		if !strings.Contains(body, marker) {
			t.Fatalf("thiếu nút thao tác %s", marker)
		}
	}
	if !strings.Contains(body, `data-meeting-id="`+numStr(f.marked.ID)+`"`) {
		t.Fatalf("nút phải mang đúng id cuộc họp %d", f.marked.ID)
	}
}

// Người ở tổ chức khác không thấy cuộc họp trong thùng rác của người khác.
func TestTrashPage_ScopedToOwnMeetings(t *testing.T) {
	f := newTrashPageFixture(t)

	code, body := f.get(t, &f.other, true)
	if code != 200 {
		t.Fatalf("phải là 200, nhận %d", code)
	}
	if strings.Contains(body, "w12 cuộc họp bỏ đi") {
		t.Fatal("người khác không được thấy cuộc họp đã xoá của người khác")
	}
	if !strings.Contains(body, "Thùng rác đang trống") {
		t.Fatalf("thùng rác của người khác phải trống, nhận: %.200s", body)
	}
}

// Thùng rác trống: thông báo rõ ràng, không bảng rỗng.
func TestTrashPage_EmptyStateAfterRestore(t *testing.T) {
	f := newTrashPageFixture(t)

	if _, err := f.svc.RestoreMeetingsScoped([]uint{f.marked.ID}, f.owner.ID, f.owner.OrgID, "member"); err != nil {
		t.Fatalf("khôi phục: %v", err)
	}
	_, body := f.get(t, &f.owner, true)
	if !strings.Contains(body, "Thùng rác đang trống") {
		t.Fatalf("sau khi khôi phục, thùng rác phải trống, nhận: %.200s", body)
	}
	if !strings.Contains(body, "Không có cuộc họp nào trong thùng rác") {
		t.Fatal("phải nói rõ là không có cuộc họp nào trong thùng rác")
	}
}

// Điều hướng đầy đủ /trash trả khung (F5/copy URL dùng được), không cần token.
func TestTrashPage_FullNavigationServesShell(t *testing.T) {
	f := newTrashPageFixture(t)

	code, body := f.get(t, nil, false)
	if code != 200 {
		t.Fatalf("điều hướng đầy đủ phải là 200, nhận %d", code)
	}
	if !strings.Contains(body, `id="main-area"`) {
		t.Fatalf("/trash phải trả khung, nhận: %.120s", body)
	}
}
