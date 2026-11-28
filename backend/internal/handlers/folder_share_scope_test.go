package handlers

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"cohere-stt-backend/internal/models"
	"cohere-stt-backend/internal/services"

	"github.com/gofiber/fiber/v2"
)

// W12 (phần chia sẻ) — kiểm ở tầng API: người được chia sẻ ở mức `view` đọc được
// nhưng mọi đường GHI trả 404 như ngoài phạm vi; lên `edit` thì ghi được; thu hồi
// có hiệu lực ngay ở request kế tiếp.
//
// Đây là lớp chứng minh nối dây: quy tắc nằm trong service, nhưng nếu handler quên
// dùng đường "cần quyền sửa" thì lỗ hổng sẽ nằm ở đây.

type shareScopeFixture struct {
	app      *fiber.App
	auth     *services.AuthService
	svc      *services.MeetingService
	owner    models.User
	viewer   models.User
	other    models.User
	folder   *models.Folder
	folderID uint
	meeting  *models.Meeting
}

func newShareScopeFixture(t *testing.T) *shareScopeFixture {
	t.Helper()
	db := setupHandlerTestDB(t)
	if err := db.AutoMigrate(&models.Folder{}, &models.FolderShare{}, &models.ActionItem{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	svc := services.NewMeetingService(db)

	f := &shareScopeFixture{svc: svc}
	suffix := strings.TrimPrefix(t.Name(), "Test")
	f.owner = models.User{Username: "w12-owner-" + suffix, Role: "member", OrgID: 1}
	f.viewer = models.User{Username: "w12-viewer-" + suffix, Role: "member", OrgID: 1}
	f.other = models.User{Username: "w12-other-" + suffix, Role: "member", OrgID: 2}
	for _, u := range []*models.User{&f.owner, &f.viewer, &f.other} {
		if err := db.Create(u).Error; err != nil {
			t.Fatalf("tạo người dùng: %v", err)
		}
	}

	folder, err := svc.CreateFolder(f.owner.ID, f.owner.OrgID, "thư mục chia sẻ")
	if err != nil {
		t.Fatal(err)
	}
	f.folder = folder
	f.folderID = folder.ID

	f.meeting, err = svc.CreateMeeting("họp chia sẻ", "", time.Now(), time.Now(), f.owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AssignMeetingsToFolder([]uint{f.meeting.ID}, &folder.ID, f.owner.ID, f.owner.OrgID, "member"); err != nil {
		t.Fatal(err)
	}

	f.auth = services.NewAuthService("w12-local-only")
	h := NewMeetingHandler(svc, nil, nil, nil, nil, nil)
	fh := NewFolderHandler(svc)
	f.app = fiber.New()
	f.app.Get("/meetings/:id", AuthMiddleware(f.auth), h.GetMeeting)
	f.app.Delete("/meetings/:id", AuthMiddleware(f.auth), h.DeleteMeeting)
	f.app.Post("/meetings/bulk-delete", AuthMiddleware(f.auth), h.BulkDeleteMeetings)
	f.app.Post("/meetings/restore", AuthMiddleware(f.auth), h.RestoreMeetings)
	f.app.Post("/meetings/purge", AuthMiddleware(f.auth), h.PurgeMeetings)
	f.app.Put("/folders/:id/meetings", AuthMiddleware(f.auth), fh.AssignMeetings)
	f.app.Get("/folders/:id/shares", AuthMiddleware(f.auth), fh.ListFolderShares)
	f.app.Post("/folders/:id/shares", AuthMiddleware(f.auth), fh.ShareFolder)
	f.app.Delete("/folders/:id/shares/:userId", AuthMiddleware(f.auth), fh.RevokeFolderShare)
	return f
}

// numStr — đổi ID sang chuỗi cho URL/JSON của fixture.
func numStr(value uint) string { return strconv.FormatUint(uint64(value), 10) }

func (f *shareScopeFixture) do(t *testing.T, method, path string, u models.User, body string) (int, string) {
	t.Helper()
	token, err := f.auth.GenerateToken(u.ID, u.Username, u.Role, u.OrgID)
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, path, reader)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := f.app.Test(req, -1)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, strings.TrimSpace(string(raw))
}

func (f *shareScopeFixture) trashed(t *testing.T) bool {
	t.Helper()
	var meeting models.Meeting
	f.svc.GetDB().Unscoped().First(&meeting, f.meeting.ID)
	return meeting.DeletedAt.Valid
}

func (f *shareScopeFixture) exists(t *testing.T) bool {
	t.Helper()
	var n int64
	f.svc.GetDB().Unscoped().Model(&models.Meeting{}).Where("id = ?", f.meeting.ID).Count(&n)
	return n == 1
}

func TestFolderShareScope_ViewCanReadButNotWriteThroughAPI(t *testing.T) {
	f := newShareScopeFixture(t)

	// Chưa chia sẻ: không thấy gì.
	if code, _ := f.do(t, "GET", "/meetings/"+numStr(f.meeting.ID), f.viewer, ""); code != 404 {
		t.Fatalf("chưa chia sẻ, đọc phải là 404, nhận %d", code)
	}

	id := numStr(f.folderID)
	body := `{"user_id":` + numStr(f.viewer.ID) + `,"permission":"view"}`
	if code, msg := f.do(t, "POST", "/folders/"+id+"/shares", f.owner, body); code != 200 {
		t.Fatalf("chia sẻ mức view: %d %s", code, msg)
	}

	// Đọc được...
	if code, _ := f.do(t, "GET", "/meetings/"+numStr(f.meeting.ID), f.viewer, ""); code != 200 {
		t.Fatalf("mức view phải đọc được, nhận %d", code)
	}
	// ...nhưng mọi đường ghi đều 404 và không đụng dữ liệu.
	for _, tc := range []struct {
		method, path, body, label string
	}{
		{"DELETE", "/meetings/" + numStr(f.meeting.ID), "", "xoá thường"},
		{"POST", "/meetings/bulk-delete", `{"ids":[` + numStr(f.meeting.ID) + `]}`, "xoá hàng loạt"},
		{"POST", "/meetings/purge", `{"ids":[` + numStr(f.meeting.ID) + `]}`, "xoá vĩnh viễn"},
		{"POST", "/meetings/restore", `{"ids":[` + numStr(f.meeting.ID) + `]}`, "khôi phục"},
		{"PUT", "/folders/" + id + "/meetings", `{"ids":[` + numStr(f.meeting.ID) + `]}`, "xếp thư mục"},
		{"POST", "/folders/" + id + "/shares", `{"user_id":` + numStr(f.other.ID) + `,"permission":"view"}`, "tự chia sẻ tiếp"},
	} {
		code, msg := f.do(t, tc.method, tc.path, f.viewer, tc.body)
		if code != 404 {
			t.Fatalf("%s: mức view phải bị từ chối 404, nhận %d %s", tc.label, code, msg)
		}
	}
	if f.trashed(t) || !f.exists(t) {
		t.Fatal("các lần bị từ chối không được thay đổi cuộc họp")
	}
	var items int64
	f.svc.GetDB().Model(&models.ActionItem{}).Where("meeting_id = ?", f.meeting.ID).Count(&items)

	// Chỉ chủ thư mục được chia sẻ, và không chia sẻ ra ngoài tổ chức.
	if code, _ := f.do(t, "GET", "/folders/"+id+"/shares", f.viewer, ""); code != 404 {
		t.Fatalf("người không phải chủ xem danh sách chia sẻ phải 404, nhận %d", code)
	}
	if code, msg := f.do(t, "POST", "/folders/"+id+"/shares", f.owner,
		`{"user_id":`+numStr(f.other.ID)+`,"permission":"view"}`); code != 403 {
		t.Fatalf("chia sẻ ra ngoài tổ chức phải 403, nhận %d %s", code, msg)
	}
	// Mức quyền lạ bị từ chối.
	if code, _ := f.do(t, "POST", "/folders/"+id+"/shares", f.owner,
		`{"user_id":`+numStr(f.viewer.ID)+`,"permission":"owner"}`); code != 400 {
		t.Fatalf("mức quyền lạ phải 400, nhận %d", code)
	}

	// Nâng lên edit: ghi được (vào thùng rác), rồi chủ khôi phục lại.
	if code, msg := f.do(t, "POST", "/folders/"+id+"/shares", f.owner,
		`{"user_id":`+numStr(f.viewer.ID)+`,"permission":"edit"}`); code != 200 {
		t.Fatalf("nâng lên edit: %d %s", code, msg)
	}
	if code, msg := f.do(t, "DELETE", "/meetings/"+numStr(f.meeting.ID), f.viewer, ""); code != 204 {
		t.Fatalf("mức edit phải xoá được, nhận %d %s", code, msg)
	}
	if !f.trashed(t) {
		t.Fatal("mức edit xoá thì cuộc họp phải vào thùng rác")
	}
	if code, msg := f.do(t, "POST", "/meetings/restore", f.owner, `{"ids":[`+numStr(f.meeting.ID)+`]}`); code != 200 {
		t.Fatalf("chủ khôi phục: %d %s", code, msg)
	}

	// Danh sách chia sẻ hiển thị đúng người và mức quyền.
	code, msg := f.do(t, "GET", "/folders/"+id+"/shares", f.owner, "")
	if code != 200 {
		t.Fatalf("danh sách chia sẻ: %d %s", code, msg)
	}
	var payload struct {
		Shares []struct {
			UserID     uint   `json:"user_id"`
			Permission string `json:"permission"`
			Username   string `json:"username"`
		} `json:"shares"`
	}
	if err := json.Unmarshal([]byte(msg), &payload); err != nil {
		t.Fatalf("đọc JSON chia sẻ: %v (%s)", err, msg)
	}
	if len(payload.Shares) != 1 || payload.Shares[0].UserID != f.viewer.ID || payload.Shares[0].Permission != "edit" {
		t.Fatalf("danh sách chia sẻ sai: %s", msg)
	}

	// Thu hồi: mất quyền ngay ở request kế tiếp.
	if code, msg := f.do(t, "DELETE", "/folders/"+id+"/shares/"+numStr(f.viewer.ID), f.owner, ""); code != 200 {
		t.Fatalf("thu hồi: %d %s", code, msg)
	}
	if code, _ := f.do(t, "GET", "/meetings/"+numStr(f.meeting.ID), f.viewer, ""); code != 404 {
		t.Fatalf("sau khi thu hồi, đọc phải 404, nhận %d", code)
	}
	// Chủ vẫn nguyên quyền; cuộc họp không bị đụng.
	if code, _ := f.do(t, "GET", "/meetings/"+numStr(f.meeting.ID), f.owner, ""); code != 200 {
		t.Fatalf("chủ phải vẫn đọc được, nhận %d", code)
	}
	if f.trashed(t) || !f.exists(t) {
		t.Fatal("cuộc họp phải còn nguyên sau toàn bộ chuỗi")
	}
}
