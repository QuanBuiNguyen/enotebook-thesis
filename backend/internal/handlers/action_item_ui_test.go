package handlers

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"cohere-stt-backend/internal/models"
	"cohere-stt-backend/internal/services"

	"github.com/gofiber/fiber/v2"
)

// W12 (giao diện) — việc được giao ở tầng HTTP + khối hiển thị có kiểu.
//
// Hai điều phải đứng vững:
//  1. Ô nhập hạn của trình duyệt (datetime-local) gửi GIỜ TREO TƯỜNG, không kèm offset.
//     Máy chủ phải diễn giải nó theo due_timezone rồi lưu UTC — nếu không, người dùng
//     Việt Nam đặt "17:00" sẽ thấy hạn lệch 7 tiếng.
//  2. Khối hiển thị phải cho thấy người phụ trách là tài khoản thật, hạn kèm múi giờ, và
//     NGUỒN (ai/human/legacy) để người dùng biết máy hay người đặt.

type actionItemUIFixture struct {
	app     *fiber.App
	auth    *services.AuthService
	svc     *services.MeetingService
	handler *MeetingHandler
	owner   models.User
	peer    models.User
	meeting *models.Meeting
	item    models.ActionItem
}

func newActionItemUIFixture(t *testing.T) *actionItemUIFixture {
	t.Helper()
	db := setupHandlerTestDB(t)
	svc := services.NewMeetingService(db)
	auth := services.NewAuthService("w12-action-ui-local")

	f := &actionItemUIFixture{svc: svc, auth: auth}
	suffix := strings.TrimPrefix(t.Name(), "Test")
	f.owner = models.User{Username: "w12-ai-owner-" + suffix, Role: "member", OrgID: 1}
	f.peer = models.User{Username: "w12-ai-peer-" + suffix, Role: "member", OrgID: 1}
	if err := db.Create(&f.owner).Error; err != nil {
		t.Fatalf("tạo người dùng: %v", err)
	}
	if err := db.Create(&f.peer).Error; err != nil {
		t.Fatalf("tạo người dùng: %v", err)
	}

	meeting, err := svc.CreateMeeting("w12 việc được giao "+suffix, "", time.Now(), time.Now(), f.owner.ID)
	if err != nil {
		t.Fatalf("tạo cuộc họp: %v", err)
	}
	f.meeting = meeting

	items, err := svc.SyncActionItems(meeting.ID, f.owner.ID, []string{"Việc: nộp báo cáo quý | Người phụ trách: Chị Lan | Hạn: 15/10"})
	if err != nil || len(items) == 0 {
		t.Fatalf("tạo việc: %v", err)
	}
	f.item = items[0]

	h := NewMeetingHandler(svc, nil, nil, nil, nil, nil)
	f.handler = h
	f.app = fiber.New()
	f.app.Put("/action-items/:id", AuthMiddleware(auth), h.UpdateActionItem)
	return f
}

func (f *actionItemUIFixture) put(t *testing.T, body string) (int, string) {
	t.Helper()
	token, err := f.auth.GenerateToken(f.owner.ID, f.owner.Username, f.owner.Role, f.owner.OrgID)
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	req, err := http.NewRequest("PUT", "/action-items/"+numStr(f.item.ID), strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := f.app.Test(req, -1)
	if err != nil {
		t.Fatalf("PUT: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, strings.TrimSpace(string(raw))
}

// Giờ treo tường + múi giờ → lưu đúng UTC.
func TestUpdateActionItem_WallClockDueWithTimezone(t *testing.T) {
	f := newActionItemUIFixture(t)

	body := `{"due_at":"2026-09-30T17:00","due_timezone":"Asia/Ho_Chi_Minh"}`
	code, text := f.put(t, body)
	if code != 200 {
		t.Fatalf("phải là 200, nhận %d: %s", code, text)
	}

	var stored models.ActionItem
	if err := f.svc.GetDB().First(&stored, f.item.ID).Error; err != nil {
		t.Fatalf("đọc lại việc: %v", err)
	}
	if stored.DueAt == nil {
		t.Fatal("hạn phải được lưu")
	}
	want := time.Date(2026, 9, 30, 10, 0, 0, 0, time.UTC)
	if !stored.DueAt.UTC().Equal(want) {
		t.Fatalf("17:00 giờ Việt Nam phải là %s UTC, nhận %s", want, stored.DueAt.UTC())
	}
	if stored.DueTimezone != "Asia/Ho_Chi_Minh" {
		t.Fatalf("múi giờ phải được giữ, nhận %q", stored.DueTimezone)
	}
	if stored.DueSource != "human" {
		t.Fatalf("hạn do người đặt phải có nguồn human, nhận %q", stored.DueSource)
	}
}

// Giờ treo tường mà THIẾU múi giờ → 400, không đoán thay người dùng.
func TestUpdateActionItem_WallClockWithoutTimezoneIsRejected(t *testing.T) {
	f := newActionItemUIFixture(t)

	code, text := f.put(t, `{"due_at":"2026-09-30T17:00"}`)
	if code != 400 {
		t.Fatalf("thiếu due_timezone phải là 400, nhận %d: %s", code, text)
	}
	if !strings.Contains(text, "due_timezone") {
		t.Fatalf("thông báo lỗi phải nêu due_timezone, nhận: %s", text)
	}
}

// Múi giờ rác → 400.
func TestUpdateActionItem_BadTimezoneIsRejected(t *testing.T) {
	f := newActionItemUIFixture(t)

	code, _ := f.put(t, `{"due_at":"2026-09-30T17:00","due_timezone":"Sai/Mui-Gio"}`)
	if code != 400 {
		t.Fatalf("múi giờ sai phải là 400, nhận %d", code)
	}
}

// Gán người phụ trách bằng tài khoản thật + bỏ gán.
func TestUpdateActionItem_AssignAndClearAssignee(t *testing.T) {
	f := newActionItemUIFixture(t)

	code, text := f.put(t, `{"assignee_id":`+numStr(f.peer.ID)+`}`)
	if code != 200 {
		t.Fatalf("gán người phụ trách phải là 200, nhận %d: %s", code, text)
	}
	var stored models.ActionItem
	f.svc.GetDB().First(&stored, f.item.ID)
	if stored.AssigneeID == nil || *stored.AssigneeID != f.peer.ID {
		t.Fatalf("người phụ trách phải là %d, nhận %v", f.peer.ID, stored.AssigneeID)
	}
	if stored.AssigneeSource != "human" {
		t.Fatalf("nguồn phải là human, nhận %q", stored.AssigneeSource)
	}

	code, _ = f.put(t, `{"clear_assignee":true}`)
	if code != 200 {
		t.Fatalf("bỏ người phụ trách phải là 200, nhận %d", code)
	}
	f.svc.GetDB().First(&stored, f.item.ID)
	if stored.AssigneeID != nil {
		t.Fatalf("sau khi bỏ, người phụ trách phải rỗng, nhận %v", stored.AssigneeID)
	}
}

// Khối hiển thị: có vùng #action-items-content (đích của nút gọi lại AI), có người phụ
// trách theo tên, hạn kèm múi giờ, nhãn nguồn và biểu mẫu đặt lại.
func TestRenderActionItems_ShowsTypedMetaAndForm(t *testing.T) {
	f := newActionItemUIFixture(t)

	assignee := f.peer.ID
	due := time.Date(2026, 9, 30, 10, 0, 0, 0, time.UTC)
	if err := f.svc.GetDB().Model(&models.ActionItem{}).Where("id = ?", f.item.ID).Updates(map[string]interface{}{
		"assignee_id":     assignee,
		"assignee_source": "human",
		"due_at":          due,
		"due_timezone":    "Asia/Ho_Chi_Minh",
		"due_source":      "human",
	}).Error; err != nil {
		t.Fatalf("chuẩn bị dữ liệu: %v", err)
	}
	tracked, err := f.svc.GetActionItems(f.meeting.ID, f.owner.ID, f.owner.OrgID, "member")
	if err != nil {
		t.Fatal(err)
	}

	summary := &services.MeetingAISummary{ActionItems: []string{"Việc: nộp báo cáo quý | Người phụ trách: Chị Lan | Hạn: 15/10"}}
	html := f.handler.renderActionItems(summary, int(f.meeting.ID), "qwen-local", tracked,
		f.handler.actionItemAssigneeNames(tracked), f.handler.actionItemCandidates(f.owner.OrgID))

	for _, want := range []string{
		`id="action-items-content"`,                      // đích của nút "GỌI LẠI AI"
		f.peer.Username,                                  // người phụ trách theo TÊN
		"do người đặt",                                   // nhãn nguồn
		`data-field="assignee"`,                          // ô chọn người phụ trách
		`data-field="due"`,                               // ô nhập hạn
		`data-field="tz"`,                                // ô chọn múi giờ
		`value="2026-09-30T17:00"`,                       // hạn quy về giờ Việt Nam cho ô datetime-local
		"enoteSaveActionItem(this)",                      // nút Lưu
		"enoteClearActionItemDue(this)",                  // nút "chưa xác định hạn"
		`data-meeting-id="` + numStr(f.meeting.ID) + `"`, // để tải lại đúng cuộc họp
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("khối hiển thị thiếu %q", want)
		}
	}

	// Dữ liệu cũ chỉ được HIỂN THỊ nguyên văn, không diễn giải thành ngày.
	if err := f.svc.GetDB().Model(&models.ActionItem{}).Where("id = ?", f.item.ID).Updates(map[string]interface{}{
		"due_at": nil, "due_legacy": "cuối tháng 10", "due_source": "legacy",
	}).Error; err != nil {
		t.Fatal(err)
	}
	tracked, _ = f.svc.GetActionItems(f.meeting.ID, f.owner.ID, f.owner.OrgID, "member")
	html = f.handler.renderActionItems(summary, int(f.meeting.ID), "qwen-local", tracked,
		f.handler.actionItemAssigneeNames(tracked), f.handler.actionItemCandidates(f.owner.OrgID))
	if !strings.Contains(html, "dữ liệu cũ: cuối tháng 10") {
		t.Fatalf("hạn dạng chuỗi cũ phải hiện nguyên văn ở trạng thái legacy")
	}
	if strings.Contains(html, "2026-") {
		t.Fatal("KHÔNG được tự diễn giải chuỗi hạn cũ thành ngày")
	}
	_ = json.Marshal
}

// Thời điểm TUYỆT ĐỐI (RFC3339) phải được hiểu đúng, không bị coi là giờ treo tường.
// 03:00Z chính là 10:00 giờ Việt Nam — kết quả lưu phải giống hệt cách nhập giờ treo tường
// "17:00" + Asia/Ho_Chi_Minh.
func TestUpdateActionItem_AbsoluteInstantIsConvertedToZone(t *testing.T) {
	f := newActionItemUIFixture(t)

	code, text := f.put(t, `{"due_at":"2026-09-30T03:00:00Z","due_timezone":"Asia/Ho_Chi_Minh"}`)
	if code != 200 {
		t.Fatalf("phải là 200, nhận %d: %s", code, text)
	}
	var stored models.ActionItem
	f.svc.GetDB().First(&stored, f.item.ID)
	if stored.DueAt == nil {
		t.Fatal("hạn phải được lưu")
	}
	// 03:00Z = 10:00 giờ Việt Nam, service lưu theo giờ treo tường 10:00 + 07 ⇒ 03:00Z.
	if got := stored.DueAt.UTC(); !got.Equal(time.Date(2026, 9, 30, 3, 0, 0, 0, time.UTC)) {
		t.Fatalf("03:00Z phải được giữ nguyên thời điểm, nhận %s", got)
	}
	// Và giá trị đó phải KHÁC với việc hiểu nhầm thành 03:00 giờ Việt Nam (20:00Z hôm trước).
	wrong := time.Date(2026, 9, 29, 20, 0, 0, 0, time.UTC)
	if stored.DueAt.UTC().Equal(wrong) {
		t.Fatal("đã hiểu nhầm thời điểm tuyệt đối thành giờ treo tường")
	}
}

// Nhập giờ treo tường trùng với nội dung đã có thì kết quả không đổi (không lệch múi giờ).
func TestUpdateActionItem_WallClockRoundTripStable(t *testing.T) {
	f := newActionItemUIFixture(t)

	if code, text := f.put(t, `{"due_at":"2026-09-30T17:00","due_timezone":"Asia/Ho_Chi_Minh"}`); code != 200 {
		t.Fatalf("lưu lần 1: %d %s", code, text)
	}
	var first models.ActionItem
	f.svc.GetDB().First(&first, f.item.ID)

	if code, text := f.put(t, `{"due_at":"2026-09-30T17:00","due_timezone":"Asia/Ho_Chi_Minh"}`); code != 200 {
		t.Fatalf("lưu lần 2: %d %s", code, text)
	}
	var second models.ActionItem
	f.svc.GetDB().First(&second, f.item.ID)

	if first.DueAt == nil || second.DueAt == nil || !first.DueAt.UTC().Equal(second.DueAt.UTC()) {
		t.Fatalf("lưu lại cùng giá trị không được làm lệch hạn: %v → %v", first.DueAt, second.DueAt)
	}
}
