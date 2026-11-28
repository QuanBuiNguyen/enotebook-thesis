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

// W12 (bước 5, phần a) — bảng cuộc họp phải NÓI RÕ cuộc họp nào đến từ thư mục được chia sẻ, và
// chỉ mời bấm những gì người dùng thực sự được làm.
//
// Vì sao: máy chủ đã chặn ghi trong thư mục chỉ-được-xem, nhưng giao diện vẫn hiện y như cuộc họp
// của chính mình (cùng nhãn thư mục, cùng nút Sửa/Xóa, cùng ô chọn hàng loạt). Mời bấm rồi báo lỗi
// là nói dối người dùng về quyền của họ — và ở chế độ hàng loạt thì họ chỉ biết sau khi đã chọn.

type sharedTableFixture struct {
	app    *fiber.App
	auth   *services.AuthService
	svc    *services.MeetingService
	owner  models.User
	viewer models.User
	folder models.Folder
	inside models.Meeting
	own    models.Meeting
}

func newSharedTableFixture(t *testing.T) *sharedTableFixture {
	t.Helper()
	db := setupHandlerTestDB(t)
	svc := services.NewMeetingService(db)
	auth := services.NewAuthService("w12k-table-local")
	suffix := strings.TrimPrefix(t.Name(), "Test")

	f := &sharedTableFixture{svc: svc, auth: auth}
	f.owner = models.User{Username: "w12k-owner-" + suffix, Role: "member", OrgID: 9611}
	f.viewer = models.User{Username: "w12k-viewer-" + suffix, Role: "member", OrgID: 9611}
	for _, user := range []*models.User{&f.owner, &f.viewer} {
		if err := db.Create(user).Error; err != nil {
			t.Fatalf("tạo người dùng: %v", err)
		}
	}

	folder, err := svc.CreateFolder(f.owner.ID, f.owner.OrgID, "Thư mục của chủ "+suffix)
	if err != nil {
		t.Fatalf("tạo thư mục: %v", err)
	}
	f.folder = *folder

	inside, err := svc.CreateMeeting("w12k trong thư mục "+suffix, "", time.Now(), time.Now(), f.owner.ID)
	if err != nil {
		t.Fatalf("tạo cuộc họp trong thư mục: %v", err)
	}
	f.inside = *inside
	if _, err := svc.AssignMeetingsToFolder([]uint{f.inside.ID}, &f.folder.ID, f.owner.ID, f.owner.OrgID, f.owner.Role); err != nil {
		t.Fatalf("xếp cuộc họp vào thư mục: %v", err)
	}

	own, err := svc.CreateMeeting("w12k của người xem "+suffix, "", time.Now(), time.Now(), f.viewer.ID)
	if err != nil {
		t.Fatalf("tạo cuộc họp của người xem: %v", err)
	}
	f.own = *own

	h := NewMeetingHandler(svc, nil, nil, nil, nil, nil)
	f.app = fiber.New()
	f.app.Get("/meetings/table", AuthMiddleware(auth), h.GetMeetingsTable)
	return f
}

func (f *sharedTableFixture) getAs(t *testing.T, user models.User, query string) string {
	t.Helper()
	token, err := f.auth.GenerateToken(user.ID, user.Username, user.Role, user.OrgID)
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	req, err := http.NewRequest("GET", "/meetings/table"+query, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("HX-Request", "true")
	resp, err := f.app.Test(req, -1)
	if err != nil {
		t.Fatalf("GET %s: %v", query, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		t.Fatalf("bảng cuộc họp phải trả 200, nhận %d", resp.StatusCode)
	}
	return string(raw)
}

func (f *sharedTableFixture) rowOf(t *testing.T, body, title string) string {
	t.Helper()
	for _, row := range strings.Split(body, "<tr>") {
		if strings.Contains(row, title) {
			return row
		}
	}
	t.Fatalf("không thấy dòng của %q trong bảng", title)
	return ""
}

// Thư mục của chính mình: nhãn thư mục thường, vẫn đủ nút Sửa/Xóa.
func TestMeetingsTable_OwnFolderRowKeepsWriteActions(t *testing.T) {
	f := newSharedTableFixture(t)

	body := f.getAs(t, f.owner, "")
	row := f.rowOf(t, body, f.inside.Title)
	if !strings.Contains(row, "tag-folder") || strings.Contains(row, "tag-folder-shared") {
		t.Fatalf("cuộc họp trong thư mục CỦA MÌNH phải mang nhãn thư mục thường, nhận: %s", row)
	}
	if !strings.Contains(row, "/edit") || !strings.Contains(row, "hx-delete") {
		t.Fatalf("chủ thư mục vẫn phải có nút Sửa và Xóa, nhận: %s", row)
	}
	if strings.Contains(row, "disabled") {
		t.Fatalf("ô chọn hàng loạt của chủ thư mục không được khoá, nhận: %s", row)
	}
}

// Quyền chỉ xem: nhãn nói "chia sẻ" + tên chủ + mức quyền, KHÔNG mời Sửa/Xóa, ô chọn bị khoá.
func TestMeetingsTable_SharedFolderViewPermissionHidesWriteActions(t *testing.T) {
	f := newSharedTableFixture(t)
	if _, err := f.svc.ShareFolder(f.folder.ID, f.owner.ID, f.owner.OrgID, f.owner.Role, f.viewer.ID, "view"); err != nil {
		t.Fatalf("chia sẻ quyền xem: %v", err)
	}

	body := f.getAs(t, f.viewer, "")
	row := f.rowOf(t, body, f.inside.Title)
	if !strings.Contains(row, "tag-folder-shared") {
		t.Fatalf("cuộc họp trong thư mục được chia sẻ phải mang nhãn riêng, nhận: %s", row)
	}
	if !strings.Contains(row, f.folder.Name) {
		t.Fatalf("nhãn phải nêu tên thư mục, nhận: %s", row)
	}
	if !strings.Contains(row, "chỉ xem") {
		t.Fatalf("nhãn phải nói rõ mức quyền 'chỉ xem', nhận: %s", row)
	}
	if !strings.Contains(row, f.owner.Username) {
		t.Fatalf("nhắc nổi phải nêu chủ thư mục (%s), nhận: %s", f.owner.Username, row)
	}
	if strings.Contains(row, "/edit") || strings.Contains(row, "hx-delete") {
		t.Fatalf("chỉ được xem thì KHÔNG được mời Sửa/Xóa (máy chủ vẫn chặn, nhưng giao diện không được hứa), nhận: %s", row)
	}
	if !strings.Contains(row, "/detail") {
		t.Fatalf("vẫn phải xem được biên bản, nhận: %s", row)
	}
	if !strings.Contains(row, "disabled") {
		t.Fatalf("ô chọn hàng loạt phải bị khoá với cuộc họp chỉ được xem, nhận: %s", row)
	}

	// Cuộc họp của chính người xem thì vẫn bình thường — không được khoá lây.
	ownRow := f.rowOf(t, body, f.own.Title)
	if strings.Contains(ownRow, "disabled") {
		t.Fatalf("cuộc họp của chính người xem không được khoá, nhận: %s", ownRow)
	}
}

// Quyền được sửa: có lại đủ nút, nhưng nhãn vẫn phải nói đây là thư mục được chia sẻ của ai.
func TestMeetingsTable_SharedFolderEditPermissionKeepsWriteActions(t *testing.T) {
	f := newSharedTableFixture(t)
	if _, err := f.svc.ShareFolder(f.folder.ID, f.owner.ID, f.owner.OrgID, f.owner.Role, f.viewer.ID, "edit"); err != nil {
		t.Fatalf("chia sẻ quyền sửa: %v", err)
	}

	body := f.getAs(t, f.viewer, "")
	row := f.rowOf(t, body, f.inside.Title)
	if !strings.Contains(row, "tag-folder-shared") || !strings.Contains(row, "được sửa") {
		t.Fatalf("nhãn phải nói đây là thư mục được chia sẻ ở mức 'được sửa', nhận: %s", row)
	}
	if !strings.Contains(row, "/edit") || !strings.Contains(row, "hx-delete") {
		t.Fatalf("được sửa thì phải có nút Sửa/Xóa, nhận: %s", row)
	}
	if strings.Contains(row, "disabled") {
		t.Fatalf("được sửa thì ô chọn hàng loạt không được khoá, nhận: %s", row)
	}
}

// Sau khi thu hồi: nhãn chia sẻ biến mất ngay, và cuộc họp cũng không còn trong bảng của người nhận.
func TestMeetingsTable_SharedFolderTagDisappearsAfterRevoke(t *testing.T) {
	f := newSharedTableFixture(t)
	if _, err := f.svc.ShareFolder(f.folder.ID, f.owner.ID, f.owner.OrgID, f.owner.Role, f.viewer.ID, "view"); err != nil {
		t.Fatalf("chia sẻ: %v", err)
	}
	if body := f.getAs(t, f.viewer, ""); !strings.Contains(body, "tag-folder-shared") {
		t.Fatalf("điều kiện đầu: phải thấy nhãn chia sẻ")
	}

	if _, err := f.svc.RevokeFolderShare(f.folder.ID, f.owner.ID, f.owner.OrgID, f.owner.Role, f.viewer.ID); err != nil {
		t.Fatalf("thu hồi: %v", err)
	}
	body := f.getAs(t, f.viewer, "")
	if strings.Contains(body, "tag-folder-shared") {
		t.Fatalf("thu hồi rồi thì nhãn chia sẻ phải biến mất")
	}
	if strings.Contains(body, f.inside.Title) {
		t.Fatalf("thu hồi rồi thì cuộc họp trong thư mục đó không được còn trong bảng")
	}
}
