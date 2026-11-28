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

// W10 — khối "cần xử lý" trên trang chủ (mảnh HTML).
//
// Ba điều khoá bằng test:
//   - có việc: hiện cuộc họp cần xử lý và việc quá hạn kèm tên cuộc họp để bấm tới;
//   - rỗng: nói rõ "không có gì cần xử lý" chứ không để khối trắng;
//   - phạm vi: người chưa được chia sẻ KHÔNG thấy việc của người khác (đây là danh sách đọc đầu
//     tiên trên trang chủ nên sai phạm vi ở đây là rò dữ liệu ngay khi đăng nhập).

type attentionFixture struct {
	app    *fiber.App
	auth   *services.AuthService
	svc    *services.MeetingService
	owner  models.User
	viewer models.User
	folder models.Folder
	meet   models.Meeting
}

func newAttentionFixture(t *testing.T) *attentionFixture {
	t.Helper()
	db := setupHandlerTestDB(t)
	svc := services.NewMeetingService(db)
	auth := services.NewAuthService("w10-attention-local")
	suffix := strings.TrimPrefix(t.Name(), "Test")

	f := &attentionFixture{svc: svc, auth: auth}
	f.owner = models.User{Username: "w10-owner-" + suffix, Role: "member", OrgID: 9631}
	f.viewer = models.User{Username: "w10-viewer-" + suffix, Role: "member", OrgID: 9631}
	for _, user := range []*models.User{&f.owner, &f.viewer} {
		if err := db.Create(user).Error; err != nil {
			t.Fatalf("tạo người dùng: %v", err)
		}
	}

	folder, err := svc.CreateFolder(f.owner.ID, f.owner.OrgID, "w10 thư mục "+suffix)
	if err != nil {
		t.Fatalf("tạo thư mục: %v", err)
	}
	f.folder = *folder

	meeting, err := svc.CreateMeeting("w10 cuộc họp lỗi "+suffix, "", time.Now(), time.Now(), f.owner.ID)
	if err != nil {
		t.Fatalf("tạo cuộc họp: %v", err)
	}
	f.meet = *meeting
	if err := db.Model(&models.Meeting{}).Where("id = ?", f.meet.ID).Update("status", "failed").Error; err != nil {
		t.Fatalf("đặt trạng thái lỗi: %v", err)
	}
	if _, err := svc.AssignMeetingsToFolder([]uint{f.meet.ID}, &f.folder.ID, f.owner.ID, f.owner.OrgID, f.owner.Role); err != nil {
		t.Fatalf("xếp cuộc họp vào thư mục: %v", err)
	}

	items, err := svc.SyncActionItems(f.meet.ID, f.owner.ID, []string{"w10 việc quá hạn " + suffix})
	if err != nil {
		t.Fatalf("tạo việc được giao: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("cần 1 việc, nhận %d", len(items))
	}
	overdue := time.Now().UTC().AddDate(0, 0, -3)
	if _, err := svc.UpdateActionItemFields(items[0].ID, f.owner.ID, f.owner.OrgID, f.owner.Role,
		services.ActionItemPatch{DueAt: &overdue, DueTimezone: "Asia/Ho_Chi_Minh"}); err != nil {
		t.Fatalf("đặt hạn: %v", err)
	}

	h := NewMeetingHandler(svc, nil, nil, nil, nil, nil)
	f.app = fiber.New()
	f.app.Get("/meetings/attention", AuthMiddleware(auth), h.GetAttentionPanel)
	return f
}

func (f *attentionFixture) get(t *testing.T, user models.User) string {
	t.Helper()
	token, err := f.auth.GenerateToken(user.ID, user.Username, user.Role, user.OrgID)
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	req, err := http.NewRequest("GET", "/meetings/attention", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("HX-Request", "true")
	resp, err := f.app.Test(req, -1)
	if err != nil {
		t.Fatalf("gọi khối cần xử lý: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		// Trạng thái lỗi phải trả 200 kèm thẻ báo lỗi, vì HTMX không hoán đổi khi gặp mã lỗi.
		t.Fatalf("khối cần xử lý phải trả 200, nhận %d", resp.StatusCode)
	}
	return string(raw)
}

func TestAttentionPanel_ShowsMeetingsAndOverdueItems(t *testing.T) {
	f := newAttentionFixture(t)

	body := f.get(t, f.owner)
	if !strings.Contains(body, "Cần xử lý") {
		t.Fatalf("thiếu khối cuộc họp cần xử lý:\n%.400s", body)
	}
	if !strings.Contains(body, f.meet.Title) {
		t.Fatalf("thiếu tên cuộc họp cần xử lý")
	}
	if !strings.Contains(body, "Lỗi") {
		t.Fatalf("cuộc họp lỗi phải hiện nhãn Lỗi")
	}
	if !strings.Contains(body, "Quá hạn") {
		t.Fatalf("việc quá hạn phải hiện nhãn quá hạn:\n%.600s", body)
	}
	if !strings.Contains(body, "Việc sắp tới hạn") {
		t.Fatalf("thiếu khối việc sắp tới hạn")
	}
	// Dòng việc phải kèm TÊN CUỘC HỌP, nếu không người dùng biết mình quá hạn nhưng không biết
	// mở cuộc họp nào.
	dueBlock := body[strings.Index(body, "Việc sắp tới hạn"):]
	if !strings.Contains(dueBlock, f.meet.Title) {
		t.Fatalf("dòng việc phải kèm tên cuộc họp, nhận:\n%.600s", dueBlock)
	}
	if !strings.Contains(body, `hx-get="/api/meetings/`+itoa(f.meet.ID)+`/detail"`) {
		t.Fatalf("mỗi dòng phải bấm tới được chi tiết cuộc họp")
	}
	if !strings.Contains(body, `aria-live="polite"`) {
		t.Fatalf("khối nạp muộn phải là vùng sống để trình đọc màn hình đọc nội dung mới")
	}
	if !strings.Contains(body, "Còn ") && !strings.Contains(body, "Quá hạn 3 ngày") {
		t.Fatalf("phải nói rõ còn bao nhiêu ngày / quá hạn bao nhiêu ngày:\n%.600s", body)
	}
}

// Người chưa được chia sẻ: KHÔNG thấy việc của người khác, và nhận trạng thái rỗng rõ ràng.
func TestAttentionPanel_ScopeAndEmptyState(t *testing.T) {
	f := newAttentionFixture(t)

	body := f.get(t, f.viewer)
	if strings.Contains(body, f.meet.Title) {
		t.Fatalf("người chưa được chia sẻ không được thấy cuộc họp của người khác")
	}
	if !strings.Contains(body, "Không có gì cần xử lý") || !strings.Contains(body, "empty-message") {
		t.Fatalf("khi không có việc phải hiện trạng thái rỗng rõ ràng, nhận:\n%.400s", body)
	}

	// Được chia sẻ thư mục (mức xem): thấy đúng việc/cuộc họp trong thư mục đó.
	if _, err := f.svc.ShareFolder(f.folder.ID, f.owner.ID, f.owner.OrgID, f.owner.Role, f.viewer.ID, "view"); err != nil {
		t.Fatalf("chia sẻ thư mục: %v", err)
	}
	shared := f.get(t, f.viewer)
	if !strings.Contains(shared, f.meet.Title) || !strings.Contains(shared, "Quá hạn") {
		t.Fatalf("người được chia sẻ phải thấy cuộc họp và việc quá hạn trong thư mục:\n%.600s", shared)
	}
}
