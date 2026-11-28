package handlers

import (
	"fmt"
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

// W01 — bulk-delete authorization.
//
// Hợp đồng (master plan W01):
//   - member chỉ thao tác cuộc họp của mình; admin trong phạm vi tổ chức.
//   - ID trùng được dedupe; request rỗng/ID không hợp lệ trả 400.
//   - Không tìm thấy hoặc ngoài quyền trả cùng một 404 (không phân biệt tồn tại).
//   - Batch có một ID ngoài phạm vi thì KHÔNG xoá bất kỳ cuộc họp nào.
//   - Không xoá file trước khi toàn batch hợp lệ.
//
// Fixture dùng đúng hình dạng của probe audit 27/09 (hai tổ chức, hai member),
// nhưng khẳng định HÀNH VI ĐÚNG, không phải hành vi lỗi đã quan sát.

type bulkDeleteFixture struct {
	app    *fiber.App
	auth   *services.AuthService
	svc    *services.MeetingService
	ownerA models.User // org 1
	ownerB models.User // org 2
	adminA models.User // org 1, role admin
	mA     *models.Meeting
	mB     *models.Meeting
	fileA  string
	fileB  string
}

func newBulkDeleteFixture(t *testing.T) *bulkDeleteFixture {
	t.Helper()
	db := setupHandlerTestDB(t)
	if err := db.AutoMigrate(&models.ActionItem{}); err != nil {
		t.Fatalf("migrate ActionItem: %v", err)
	}

	f := &bulkDeleteFixture{}
	f.ownerA = models.User{Username: "w01-owner-a", Role: "member", OrgID: 1}
	f.ownerB = models.User{Username: "w01-owner-b", Role: "member", OrgID: 2}
	f.adminA = models.User{Username: "w01-admin-a", Role: "admin", OrgID: 1}
	for _, u := range []*models.User{&f.ownerA, &f.ownerB, &f.adminA} {
		if err := db.Create(u).Error; err != nil {
			t.Fatalf("create user: %v", err)
		}
	}

	f.svc = services.NewMeetingService(db)
	var err error
	if f.mA, err = f.svc.CreateMeeting("w01 meeting A", "", time.Now(), time.Now(), f.ownerA.ID); err != nil {
		t.Fatalf("create meeting A: %v", err)
	}
	if f.mB, err = f.svc.CreateMeeting("w01 meeting B", "", time.Now(), time.Now(), f.ownerB.ID); err != nil {
		t.Fatalf("create meeting B: %v", err)
	}

	dir := t.TempDir()
	f.fileA = filepath.Join(dir, "a.wav")
	f.fileB = filepath.Join(dir, "b.wav")
	for _, p := range []string{f.fileA, f.fileB} {
		if err := os.WriteFile(p, []byte("synthetic audio"), 0o600); err != nil {
			t.Fatalf("write fixture audio: %v", err)
		}
	}
	db.Create(&models.File{Path: f.fileA, MeetingID: f.mA.ID})
	db.Create(&models.File{Path: f.fileB, MeetingID: f.mB.ID})
	db.Create(&models.MeetingNote{MeetingID: f.mA.ID, UserID: f.ownerA.ID, Content: "synthetic A"})
	db.Create(&models.MeetingNote{MeetingID: f.mB.ID, UserID: f.ownerB.ID, Content: "synthetic B"})
	db.Create(&models.ActionItem{MeetingID: f.mA.ID, UserID: f.ownerA.ID, Text: "task A"})
	db.Create(&models.ActionItem{MeetingID: f.mB.ID, UserID: f.ownerB.ID, Text: "task B"})

	f.auth = services.NewAuthService("w01-local-only")
	h := NewMeetingHandler(f.svc, nil, nil, nil, nil, nil)
	f.app = fiber.New()
	f.app.Post("/meetings/bulk-delete", AuthMiddleware(f.auth), h.BulkDeleteMeetings)
	f.app.Delete("/meetings/:id", AuthMiddleware(f.auth), h.DeleteMeeting)
	// W12: xoá thường vào thùng rác; restore/purge là đường riêng.
	f.app.Post("/meetings/restore", AuthMiddleware(f.auth), h.RestoreMeetings)
	f.app.Post("/meetings/purge", AuthMiddleware(f.auth), h.PurgeMeetings)
	f.app.Get("/meetings/trash", AuthMiddleware(f.auth), h.ListTrashedMeetings)
	return f
}

func (f *bulkDeleteFixture) token(t *testing.T, u models.User) string {
	t.Helper()
	token, err := f.auth.GenerateToken(u.ID, u.Username, u.Role, u.OrgID)
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	return token
}

func (f *bulkDeleteFixture) bulkDelete(t *testing.T, u models.User, body string) (int, string) {
	t.Helper()
	resp := doReq(t, f.app, "POST", "/meetings/bulk-delete", f.token(t, u), body)
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, strings.TrimSpace(string(raw))
}

func (f *bulkDeleteFixture) trashAction(t *testing.T, u models.User, path, body string) (int, string) {
	t.Helper()
	resp := doReq(t, f.app, "POST", path, f.token(t, u), body)
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw)
}

func (f *bulkDeleteFixture) countMeeting(t *testing.T, id uint) int64 {
	t.Helper()
	var n int64
	f.svc.GetDB().Model(&models.Meeting{}).Where("id = ?", id).Count(&n)
	return n
}

func (f *bulkDeleteFixture) countFiles(t *testing.T, id uint) int64 {
	t.Helper()
	var n int64
	f.svc.GetDB().Model(&models.File{}).Where("meeting_id = ?", id).Count(&n)
	return n
}

func (f *bulkDeleteFixture) assertUntouched(t *testing.T, meetingID uint, path string, why string) {
	t.Helper()
	if n := f.countMeeting(t, meetingID); n != 1 {
		t.Fatalf("%s: meeting %d phải còn nguyên, đếm được %d", why, meetingID, n)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("%s: file %s phải còn, lỗi: %v", why, path, err)
	}
}

// 401 — route nằm sau AuthMiddleware.
func TestBulkDelete_RequiresAuthentication(t *testing.T) {
	f := newBulkDeleteFixture(t)
	resp := doReq(t, f.app, "POST", "/meetings/bulk-delete", "", fmt.Sprintf(`{"ids":[%d]}`, f.mA.ID))
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("khách chưa đăng nhập phải 401, nhận %d", resp.StatusCode)
	}
	f.assertUntouched(t, f.mA.ID, f.fileA, "401")
}

// Member không được xoá cuộc họp của member khác (kể cả cùng tổ chức).
func TestBulkDelete_MemberCannotDeleteAnotherMembersMeeting(t *testing.T) {
	f := newBulkDeleteFixture(t)
	status, body := f.bulkDelete(t, f.ownerA, fmt.Sprintf(`{"ids":[%d]}`, f.mB.ID))
	if status != http.StatusNotFound {
		t.Fatalf("xoá cuộc họp của người khác phải 404, nhận %d %s", status, body)
	}
	f.assertUntouched(t, f.mB.ID, f.fileB, "member-same-org")
}

// Khác tổ chức — đúng ca đã tái hiện trong audit (SEC-01).
func TestBulkDelete_CrossOrg(t *testing.T) {
	f := newBulkDeleteFixture(t)
	status, body := f.bulkDelete(t, f.ownerA, fmt.Sprintf(`{"ids":[%d]}`, f.mB.ID))
	if status != http.StatusNotFound {
		t.Fatalf("khác tổ chức phải 404, nhận %d %s", status, body)
	}
	f.assertUntouched(t, f.mB.ID, f.fileB, "cross-org")
}

// Không tìm thấy và ngoài quyền phải trả cùng một 404, không lộ sự tồn tại.
func TestBulkDelete_NotFoundIndistinguishableFromOutOfScope(t *testing.T) {
	f := newBulkDeleteFixture(t)
	_, outOfScope := f.bulkDelete(t, f.ownerA, fmt.Sprintf(`{"ids":[%d]}`, f.mB.ID))
	_, missing := f.bulkDelete(t, f.ownerA, `{"ids":[9876543]}`)
	if outOfScope != missing {
		t.Fatalf("phản hồi phải giống nhau để không lộ tồn tại:\n out-of-scope=%q\n not-found   =%q", outOfScope, missing)
	}
}

// Batch trộn ID hợp lệ và ngoài phạm vi: không xoá một phần.
func TestBulkDelete_MixedBatchDeletesNothing(t *testing.T) {
	f := newBulkDeleteFixture(t)
	status, body := f.bulkDelete(t, f.ownerA, fmt.Sprintf(`{"ids":[%d,%d]}`, f.mA.ID, f.mB.ID))
	if status != http.StatusNotFound {
		t.Fatalf("batch trộn phải bị từ chối 404, nhận %d %s", status, body)
	}
	f.assertUntouched(t, f.mA.ID, f.fileA, "mixed-batch")
	f.assertUntouched(t, f.mB.ID, f.fileB, "mixed-batch")
}

// ID không tồn tại trong batch: không xoá gì cả.
func TestBulkDelete_NonexistentIdAbortsWholeBatch(t *testing.T) {
	f := newBulkDeleteFixture(t)
	status, body := f.bulkDelete(t, f.ownerA, fmt.Sprintf(`{"ids":[%d,9876543]}`, f.mA.ID))
	if status != http.StatusNotFound {
		t.Fatalf("ID không tồn tại phải huỷ cả batch (404), nhận %d %s", status, body)
	}
	f.assertUntouched(t, f.mA.ID, f.fileA, "nonexistent-id")
}

// Request rỗng / ID không hợp lệ phải 400, không phải 500.
func TestBulkDelete_EmptyAndInvalidPayload(t *testing.T) {
	f := newBulkDeleteFixture(t)
	cases := map[string]string{
		"ids rỗng":          `{"ids":[]}`,
		"thiếu ids":         `{}`,
		"ids null":          `{"ids":null}`,
		"JSON hỏng":         `{"ids":[1,`,
		"body rỗng":         ``,
		"ID 0 không hợp lệ": `{"ids":[0]}`,
	}
	for name, payload := range cases {
		status, body := f.bulkDelete(t, f.ownerA, payload)
		if status != http.StatusBadRequest {
			t.Fatalf("%s: phải 400, nhận %d %s", name, status, body)
		}
	}
	f.assertUntouched(t, f.mA.ID, f.fileA, "invalid-payload")
}

// ID trùng: dedupe, số xoá là số cuộc họp thật sự bị xoá.
func TestBulkDelete_DuplicateIdsAreDeduped(t *testing.T) {
	f := newBulkDeleteFixture(t)
	status, body := f.bulkDelete(t, f.ownerA, fmt.Sprintf(`{"ids":[%d,%d,%d]}`, f.mA.ID, f.mA.ID, f.mA.ID))
	if status != http.StatusOK {
		t.Fatalf("batch hợp lệ phải 200, nhận %d %s", status, body)
	}
	if !strings.Contains(body, `"deleted":1`) {
		t.Fatalf("ID trùng phải được dedupe, 'deleted' phải là 1: %s", body)
	}
	if n := f.countMeeting(t, f.mA.ID); n != 0 {
		t.Fatalf("cuộc họp của chính mình phải bị xoá, còn %d", n)
	}
	f.assertUntouched(t, f.mB.ID, f.fileB, "dedupe")
}

// Admin: được xoá trong tổ chức của mình, không được vượt tổ chức.
func TestBulkDelete_AdminScopeIsOrganisationBounded(t *testing.T) {
	f := newBulkDeleteFixture(t)

	status, body := f.bulkDelete(t, f.adminA, fmt.Sprintf(`{"ids":[%d]}`, f.mB.ID))
	if status != http.StatusNotFound {
		t.Fatalf("admin khác tổ chức phải 404, nhận %d %s", status, body)
	}
	f.assertUntouched(t, f.mB.ID, f.fileB, "admin-cross-org")

	status, body = f.bulkDelete(t, f.adminA, fmt.Sprintf(`{"ids":[%d]}`, f.mA.ID))
	if status != http.StatusOK {
		t.Fatalf("admin cùng tổ chức phải xoá được (200), nhận %d %s", status, body)
	}
	if n := f.countMeeting(t, f.mA.ID); n != 0 {
		t.Fatalf("cuộc họp trong tổ chức phải bị xoá, còn %d", n)
	}
	// W12: vào thùng rác KHÔNG xoá file — thùng rác phải khôi phục được; file chỉ
	// bị dọn khi purge.
	if n := f.countFiles(t, f.mA.ID); n == 0 {
		t.Fatal("file của cuộc họp trong thùng rác phải còn để khôi phục, nhưng đã bị xoá")
	}
	status, body = f.trashAction(t, f.adminA, "/meetings/restore", fmt.Sprintf(`{"ids":[%d]}`, f.mA.ID))
	if status != http.StatusOK {
		t.Fatalf("khôi phục phải 200, nhận %d %s", status, body)
	}
	if n := f.countMeeting(t, f.mA.ID); n != 1 {
		t.Fatalf("sau khôi phục cuộc họp phải hiện lại, đếm được %d", n)
	}
	status, body = f.trashAction(t, f.adminA, "/meetings/purge", fmt.Sprintf(`{"ids":[%d]}`, f.mA.ID))
	if status != http.StatusOK {
		t.Fatalf("purge phải 200, nhận %d %s", status, body)
	}
	if n := f.countFiles(t, f.mA.ID); n != 0 {
		t.Fatalf("sau purge, bản ghi File phải được dọn, còn %d", n)
	}
	if _, err := os.Stat(f.fileA); !os.IsNotExist(err) {
		t.Fatalf("file trên đĩa của cuộc họp đã xoá phải bị xoá, stat err = %v", err)
	}
}

// Xoá đơn vẫn phải kiểm tra phạm vi (không hồi quy khi refactor).
func TestDeleteMeeting_SingleKeepsScopeCheck(t *testing.T) {
	f := newBulkDeleteFixture(t)
	resp := doReq(t, f.app, "DELETE", fmt.Sprintf("/meetings/%d", f.mB.ID), f.token(t, f.ownerA), "")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("xoá đơn ngoài phạm vi phải 404, nhận %d", resp.StatusCode)
	}
	f.assertUntouched(t, f.mB.ID, f.fileB, "single-delete")
}
