package handlers

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"cohere-stt-backend/internal/models"
	"cohere-stt-backend/internal/services"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// W12 (giao diện, bước 4) — màn chia sẻ thư mục.
//
// Vì sao cần lớp này: backend W12p4 đã có API chia sẻ, nhưng không có màn để dùng và không có
// đường nói "thư mục này được chia sẻ cho tôi". Ba điều phải khoá bằng test:
//   - chủ thư mục cấp/thu hồi được NGAY TRÊN GIAO DIỆN, và mức quyền hiện đúng;
//   - người KHÔNG phải chủ thư mục bị chặn ở CẢ đường đọc lẫn đường ghi, cùng một thông báo
//     (không tiết lộ thư mục có tồn tại hay không);
//   - người được chia sẻ thấy thư mục trong danh sách "được chia sẻ với tôi", chủ thư mục thì không.

type folderShareFixture struct {
	db     *gorm.DB
	app    *fiber.App
	auth   *services.AuthService
	svc    *services.MeetingService
	owner  models.User
	viewer models.User
	other  models.User
	folder models.Folder
}

func newFolderSharePanelFixture(t *testing.T) *folderShareFixture {
	t.Helper()
	db := setupHandlerTestDB(t)
	svc := services.NewMeetingService(db)
	auth := services.NewAuthService("w12j-panel-local")
	suffix := strings.TrimPrefix(t.Name(), "Test")

	f := &folderShareFixture{db: db, svc: svc, auth: auth}
	f.owner = models.User{Username: "w12j-owner-" + suffix, Role: "member", OrgID: 9602}
	f.viewer = models.User{Username: "w12j-viewer-" + suffix, Role: "member", OrgID: 9602}
	f.other = models.User{Username: "w12j-other-" + suffix, Role: "member", OrgID: 9603}
	for _, user := range []*models.User{&f.owner, &f.viewer, &f.other} {
		if err := db.Create(user).Error; err != nil {
			t.Fatalf("tạo người dùng: %v", err)
		}
	}

	folder, err := svc.CreateFolder(f.owner.ID, f.owner.OrgID, "Thư mục chia sẻ UI")
	if err != nil {
		t.Fatalf("tạo thư mục: %v", err)
	}
	f.folder = *folder

	h := NewFolderHandler(svc)
	f.app = fiber.New()
	f.app.Get("/folders/shared", AuthMiddleware(auth), h.ListSharedFolders)
	f.app.Get("/folders/:id/shares/page", AuthMiddleware(auth), h.GetFolderSharesPage)
	f.app.Post("/folders/:id/shares/form", AuthMiddleware(auth), h.GrantFolderShareForm)
	f.app.Post("/folders/:id/shares/:userId/revoke", AuthMiddleware(auth), h.RevokeFolderShareForm)
	return f
}

func (f *folderShareFixture) token(t *testing.T, user models.User) string {
	t.Helper()
	token, err := f.auth.GenerateToken(user.ID, user.Username, user.Role, user.OrgID)
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	return token
}

func (f *folderShareFixture) get(t *testing.T, user models.User, path string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+f.token(t, user))
	req.Header.Set("HX-Request", "true")
	resp, err := f.app.Test(req, -1)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body := make([]byte, 0, 4096)
	buf := make([]byte, 2048)
	for {
		n, readErr := resp.Body.Read(buf)
		body = append(body, buf[:n]...)
		if readErr != nil {
			break
		}
	}
	return resp.StatusCode, string(body)
}

func (f *folderShareFixture) postForm(t *testing.T, user models.User, path string, form url.Values) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+f.token(t, user))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	resp, err := f.app.Test(req, -1)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body := make([]byte, 0, 4096)
	buf := make([]byte, 2048)
	for {
		n, readErr := resp.Body.Read(buf)
		body = append(body, buf[:n]...)
		if readErr != nil {
			break
		}
	}
	return resp.StatusCode, string(body)
}

func (f *folderShareFixture) shareCount(t *testing.T) int64 {
	t.Helper()
	var count int64
	if err := f.db.Model(&models.FolderShare{}).Where("folder_id = ?", f.folder.ID).Count(&count).Error; err != nil {
		t.Fatalf("đếm dòng chia sẻ: %v", err)
	}
	return count
}

// Panel của chủ thư mục: có ô chọn người, ba mức quyền, và KHÔNG mời chọn chính mình.
func TestSharesPanel_OwnerSeesGrantForm(t *testing.T) {
	f := newFolderSharePanelFixture(t)

	code, body := f.get(t, f.owner, "/folders/"+itoa(f.folder.ID)+"/shares/page")
	if code != http.StatusOK {
		t.Fatalf("panel phải trả 200, nhận %d", code)
	}
	if !strings.Contains(body, "folder-shares-panel") {
		t.Fatalf("panel phải tự bọc trong #folder-shares-panel để biểu mẫu bên trong hoán đổi được:\n%s", body)
	}
	if !strings.Contains(body, f.viewer.Username) {
		t.Fatalf("thiếu người cùng tổ chức %q trong ô chọn", f.viewer.Username)
	}
	if strings.Contains(body, ">"+f.owner.Username+" (") || strings.Contains(body, ">"+f.owner.Username+"<") {
		t.Fatalf("không được mời chọn chính mình trong ô chọn chia sẻ")
	}
	if strings.Contains(body, f.other.Username) {
		t.Fatalf("không được có người NGOÀI tổ chức trong ô chọn chia sẻ")
	}
	for _, label := range []string{"Chỉ xem", "Xem và bình luận", "Được sửa"} {
		if !strings.Contains(body, label) {
			t.Fatalf("thiếu mức quyền %q trong ô chọn", label)
		}
	}
	if !strings.Contains(body, "Chưa chia sẻ cho ai") {
		t.Fatalf("thư mục chưa chia sẻ phải nói rõ là chưa chia sẻ cho ai")
	}
}

// Người không phải chủ: đọc cũng bị che, ghi cũng không tạo được dòng nào.
func TestSharesPanel_NonOwnerIsBlockedOnReadAndWrite(t *testing.T) {
	f := newFolderSharePanelFixture(t)

	code, body := f.get(t, f.viewer, "/folders/"+itoa(f.folder.ID)+"/shares/page")
	if code != http.StatusOK {
		t.Fatalf("panel trả 200 kèm thẻ báo lỗi (HTMX không hoán đổi khi mã lỗi), nhận %d", code)
	}
	if !strings.Contains(body, "không phải chủ thư mục") {
		t.Fatalf("phải báo không có quyền chia sẻ, nhận:\n%s", body)
	}
	if strings.Contains(body, f.viewer.Username) && strings.Contains(body, "grantee_id") {
		t.Fatalf("người không phải chủ không được thấy biểu mẫu cấp quyền")
	}

	code, body = f.postForm(t, f.viewer, "/folders/"+itoa(f.folder.ID)+"/shares/form",
		url.Values{"grantee_id": {itoa(f.owner.ID)}, "permission": {"edit"}})
	if code != http.StatusOK {
		t.Fatalf("đường ghi của người không phải chủ phải trả 200 kèm thẻ lỗi, nhận %d", code)
	}
	if strings.Contains(body, "Đã cập nhật quyền chia sẻ") {
		t.Fatalf("người không phải chủ KHÔNG được nhận thông báo thành công")
	}
	if got := f.shareCount(t); got != 0 {
		t.Fatalf("người không phải chủ tạo được %d dòng chia sẻ — đây là lỗi phạm vi", got)
	}
}

// Cấp quyền qua biểu mẫu: tạo dòng thật, và panel hiện lại đúng người + đúng mức quyền.
func TestGrantFolderShareForm_CreatesShareAndRendersBadge(t *testing.T) {
	f := newFolderSharePanelFixture(t)

	code, body := f.postForm(t, f.owner, "/folders/"+itoa(f.folder.ID)+"/shares/form",
		url.Values{"grantee_id": {itoa(f.viewer.ID)}, "permission": {"edit"}})
	if code != http.StatusOK {
		t.Fatalf("cấp quyền phải trả 200, nhận %d", code)
	}
	if !strings.Contains(body, "Đã cập nhật quyền chia sẻ") {
		t.Fatalf("thiếu thông báo thành công:\n%s", body)
	}
	if !strings.Contains(body, "Được sửa") {
		t.Fatalf("phải hiện mức quyền 'Được sửa' cho mức edit")
	}
	if !strings.Contains(body, "/shares/"+itoa(f.viewer.ID)+"/revoke") {
		t.Fatalf("thiếu nút thu hồi trỏ đúng người được chia sẻ")
	}
	if got := f.shareCount(t); got != 1 {
		t.Fatalf("phải có đúng 1 dòng chia sẻ, nhận %d", got)
	}
	// Cấp lại cùng người với mức khác = ĐỔI mức, không sinh dòng thứ hai.
	if code, _ := f.postForm(t, f.owner, "/folders/"+itoa(f.folder.ID)+"/shares/form",
		url.Values{"grantee_id": {itoa(f.viewer.ID)}, "permission": {"view"}}); code != http.StatusOK {
		t.Fatalf("đổi mức quyền phải trả 200, nhận %d", code)
	}
	if got := f.shareCount(t); got != 1 {
		t.Fatalf("đổi mức quyền không được sinh dòng thứ hai, nhận %d dòng", got)
	}
}

// Thu hồi qua biểu mẫu: xoá dòng thật và panel trở về trạng thái "chưa chia sẻ cho ai".
func TestRevokeFolderShareForm_RemovesShare(t *testing.T) {
	f := newFolderSharePanelFixture(t)

	if code, _ := f.postForm(t, f.owner, "/folders/"+itoa(f.folder.ID)+"/shares/form",
		url.Values{"grantee_id": {itoa(f.viewer.ID)}, "permission": {"comment"}}); code != http.StatusOK {
		t.Fatalf("điều kiện đầu: cấp quyền phải thành công")
	}

	code, body := f.postForm(t, f.owner, "/folders/"+itoa(f.folder.ID)+"/shares/"+itoa(f.viewer.ID)+"/revoke",
		url.Values{})
	if code != http.StatusOK {
		t.Fatalf("thu hồi phải trả 200, nhận %d", code)
	}
	if !strings.Contains(body, "Đã thu hồi quyền") {
		t.Fatalf("thiếu thông báo thu hồi:\n%s", body)
	}
	if !strings.Contains(body, "Chưa chia sẻ cho ai") {
		t.Fatalf("sau khi thu hồi phải trở về trạng thái chưa chia sẻ:\n%s", body)
	}
	if got := f.shareCount(t); got != 0 {
		t.Fatalf("thu hồi phải xoá dòng (hiệu lực ngay), còn %d dòng", got)
	}
}

// Chặn ở đường GHI: người ngoài tổ chức và chính mình.
func TestGrantFolderShareForm_RejectsForeignOrgAndSelf(t *testing.T) {
	f := newFolderSharePanelFixture(t)

	_, body := f.postForm(t, f.owner, "/folders/"+itoa(f.folder.ID)+"/shares/form",
		url.Values{"grantee_id": {itoa(f.other.ID)}, "permission": {"view"}})
	if !strings.Contains(body, "cùng tổ chức") {
		t.Fatalf("chia sẻ ra ngoài tổ chức phải bị chặn kèm giải thích, nhận:\n%s", body)
	}
	if got := f.shareCount(t); got != 0 {
		t.Fatalf("chia sẻ ra ngoài tổ chức không được tạo dòng, nhận %d", got)
	}

	_, body = f.postForm(t, f.owner, "/folders/"+itoa(f.folder.ID)+"/shares/form",
		url.Values{"grantee_id": {itoa(f.owner.ID)}, "permission": {"view"}})
	if !strings.Contains(body, "chính mình") {
		t.Fatalf("chia sẻ cho chính mình phải bị chặn kèm giải thích, nhận:\n%s", body)
	}
	if got := f.shareCount(t); got != 0 {
		t.Fatalf("chia sẻ cho chính mình không được tạo dòng, nhận %d", got)
	}

	_, body = f.postForm(t, f.owner, "/folders/"+itoa(f.folder.ID)+"/shares/form",
		url.Values{"grantee_id": {itoa(f.viewer.ID)}, "permission": {"toan-quyen"}})
	if !strings.Contains(body, "Mức quyền không hợp lệ") {
		t.Fatalf("mức quyền rác phải bị chặn kèm giải thích, nhận:\n%s", body)
	}
	if got := f.shareCount(t); got != 0 {
		t.Fatalf("mức quyền rác không được tạo dòng, nhận %d", got)
	}
}

// Danh sách "được chia sẻ với tôi": người được chia sẻ thấy, chủ thư mục không thấy.
func TestListSharedFolders_JSONScope(t *testing.T) {
	f := newFolderSharePanelFixture(t)

	if code, _ := f.postForm(t, f.owner, "/folders/"+itoa(f.folder.ID)+"/shares/form",
		url.Values{"grantee_id": {itoa(f.viewer.ID)}, "permission": {"view"}}); code != http.StatusOK {
		t.Fatalf("điều kiện đầu: cấp quyền phải thành công")
	}

	code, body := f.get(t, f.viewer, "/folders/shared")
	if code != http.StatusOK {
		t.Fatalf("danh sách thư mục được chia sẻ phải trả 200, nhận %d", code)
	}
	var payload struct {
		Count   int `json:"count"`
		Folders []struct {
			ID            uint   `json:"id"`
			Name          string `json:"name"`
			Permission    string `json:"permission"`
			OwnerUsername string `json:"owner_username"`
		} `json:"folders"`
	}
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatalf("JSON không đọc được: %v — %s", err, body)
	}
	if payload.Count != 1 || len(payload.Folders) != 1 {
		t.Fatalf("người được chia sẻ phải thấy đúng 1 thư mục, nhận %d", payload.Count)
	}
	if payload.Folders[0].ID != f.folder.ID || payload.Folders[0].Permission != "view" {
		t.Fatalf("sai thư mục hoặc mức quyền: %+v", payload.Folders[0])
	}
	if payload.Folders[0].OwnerUsername != f.owner.Username {
		t.Fatalf("phải nói rõ chủ thư mục, nhận %q", payload.Folders[0].OwnerUsername)
	}

	_, ownerBody := f.get(t, f.owner, "/folders/shared")
	var ownerPayload struct {
		Count int `json:"count"`
	}
	if err := json.Unmarshal([]byte(ownerBody), &ownerPayload); err != nil {
		t.Fatalf("JSON của chủ thư mục không đọc được: %v", err)
	}
	if ownerPayload.Count != 0 {
		t.Fatalf("chủ thư mục không được thấy thư mục của mình ở mục 'được chia sẻ', nhận %d", ownerPayload.Count)
	}
}
