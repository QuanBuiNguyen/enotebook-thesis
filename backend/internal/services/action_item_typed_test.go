package services

import (
	"errors"
	"testing"
	"time"

	"cohere-stt-backend/internal/database"
	"cohere-stt-backend/internal/models"

	"gorm.io/gorm"
)

// W12 — việc được giao: người phụ trách liên kết user thật, hạn có kiểu kèm múi giờ,
// dữ liệu chữ cũ ở trạng thái legacy và KHÔNG bị máy ghi đè khi người dùng đã sửa.

func setupActionItems(t *testing.T) (*MeetingService, *models.Meeting, *models.ActionItem) {
	t.Helper()
	db := setupMeetingTestDB(t)
	svc := NewMeetingService(db)
	meeting, err := svc.CreateMeeting("họp có việc", "", time.Now(), time.Now(), 1)
	if err != nil {
		t.Fatalf("tạo cuộc họp: %v", err)
	}
	item := models.ActionItem{
		MeetingID: meeting.ID,
		UserID:    1,
		Text:      "nộp báo cáo quý",
		Assignee:  "Anh Nam",
		Due:       "trước 30/9",
	}
	if err := db.Create(&item).Error; err != nil {
		t.Fatalf("tạo việc: %v", err)
	}
	// Chạy di trú như lúc khởi động thật: dữ liệu chữ cũ được đánh dấu nguồn legacy.
	EnsureActionItemTypedFieldsForTest(db)
	return svc, meeting, &item
}

func TestUpdateActionItemFields_DueTypedKeepsWallClockAndZone(t *testing.T) {
	svc, _, item := setupActionItems(t)
	local := time.Date(2026, 9, 30, 17, 0, 0, 0, time.UTC) // giờ tường người dùng nhập

	got, err := svc.UpdateActionItemFields(item.ID, 1, 1, "member", ActionItemPatch{
		DueAt:       &local,
		DueTimezone: "Asia/Ho_Chi_Minh",
	})
	if err != nil {
		t.Fatalf("đặt hạn: %v", err)
	}
	if got.DueSource != models.ActionSourceHuman {
		t.Fatalf("nguồn phải là human, nhận %q", got.DueSource)
	}
	wantUTC := time.Date(2026, 9, 30, 10, 0, 0, 0, time.UTC) // 17:00 +07
	if got.DueAt == nil || !got.DueAt.UTC().Equal(wantUTC) {
		t.Fatalf("hạn lưu phải là %s, nhận %v", wantUTC, got.DueAt)
	}
	// Hiển thị lại phải đúng giờ tường người dùng đã nhập.
	due, location, ok := ActionItemDueAt(*got)
	if !ok {
		t.Fatal("phải có hạn")
	}
	rendered := due.In(location)
	if rendered.Hour() != 17 || rendered.Day() != 30 {
		t.Fatalf("phải hiển thị lại 17:00 ngày 30, nhận %s", rendered)
	}
	// Chuỗi cũ vẫn được giữ nguyên văn, không bị diễn giải.
	if got.DueLegacy != "trước 30/9" || got.Due != "trước 30/9" {
		t.Fatalf("chuỗi hạn cũ phải còn nguyên: legacy=%q due=%q", got.DueLegacy, got.Due)
	}
}

func TestUpdateActionItemFields_RejectsBadTimezone(t *testing.T) {
	svc, _, item := setupActionItems(t)
	local := time.Date(2026, 9, 30, 17, 0, 0, 0, time.UTC)

	if _, err := svc.UpdateActionItemFields(item.ID, 1, 1, "member", ActionItemPatch{
		DueAt: &local, DueTimezone: "Giờ Việt Nam",
	}); !errors.Is(err, ErrActionItemBadTimezone) {
		t.Fatalf("múi giờ sai phải bị từ chối, nhận %v", err)
	}
	// Thiếu múi giờ cũng bị từ chối: hạn có kiểu luôn phải kèm vùng.
	if _, err := svc.UpdateActionItemFields(item.ID, 1, 1, "member", ActionItemPatch{DueAt: &local}); !errors.Is(err, ErrActionItemBadTimezone) {
		t.Fatalf("thiếu múi giờ phải bị từ chối, nhận %v", err)
	}
	var reloaded models.ActionItem
	if err := svc.GetDB().First(&reloaded, item.ID).Error; err != nil {
		t.Fatal(err)
	}
	if reloaded.DueAt != nil || reloaded.DueSource == models.ActionSourceHuman {
		t.Fatalf("bị từ chối thì không được ghi gì: %+v", reloaded)
	}
}

func TestUpdateActionItemFields_AssigneeMustBeInSameOrg(t *testing.T) {
	svc, _, item := setupActionItems(t)
	db := svc.GetDB()
	if err := db.Create(&models.User{Username: "dongnghiep", FullName: "Nguyễn Văn A", OrgID: 1, Role: "member"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.User{Username: "ngoaiorg", FullName: "Người ngoài", OrgID: 7, Role: "member"}).Error; err != nil {
		t.Fatal(err)
	}
	var sameOrg, otherOrg models.User
	db.Where("username = ?", "dongnghiep").First(&sameOrg)
	db.Where("username = ?", "ngoaiorg").First(&otherOrg)

	if _, err := svc.UpdateActionItemFields(item.ID, 1, 1, "member", ActionItemPatch{AssigneeID: &otherOrg.ID}); !errors.Is(err, ErrActionItemAssigneeOutsideOrg) {
		t.Fatalf("người phụ trách khác tổ chức phải bị từ chối, nhận %v", err)
	}

	got, err := svc.UpdateActionItemFields(item.ID, 1, 1, "member", ActionItemPatch{AssigneeID: &sameOrg.ID})
	if err != nil {
		t.Fatalf("gán người phụ trách: %v", err)
	}
	if got.AssigneeID == nil || *got.AssigneeID != sameOrg.ID {
		t.Fatalf("phải gắn user thật, nhận %v", got.AssigneeID)
	}
	if got.Assignee != "Nguyễn Văn A" || got.AssigneeSource != models.ActionSourceHuman {
		t.Fatalf("tên hiển thị và nguồn sai: %q %q", got.Assignee, got.AssigneeSource)
	}

	// Bỏ gán: về trạng thái chưa xác định, không còn dính user cũ.
	cleared, err := svc.UpdateActionItemFields(item.ID, 1, 1, "member", ActionItemPatch{ClearAssignee: true})
	if err != nil {
		t.Fatalf("bỏ người phụ trách: %v", err)
	}
	if cleared.AssigneeID != nil || cleared.Assignee != "" || cleared.AssigneeSource != models.ActionSourceUnknown {
		t.Fatalf("bỏ gán sai: %+v", cleared)
	}
}

func TestUpdateActionItemFields_DueUnknownIsExplicit(t *testing.T) {
	svc, _, item := setupActionItems(t)
	local := time.Date(2026, 9, 30, 17, 0, 0, 0, time.UTC)
	if _, err := svc.UpdateActionItemFields(item.ID, 1, 1, "member", ActionItemPatch{DueAt: &local, DueTimezone: "Asia/Ho_Chi_Minh"}); err != nil {
		t.Fatal(err)
	}
	got, err := svc.UpdateActionItemFields(item.ID, 1, 1, "member", ActionItemPatch{DueUnknown: true})
	if err != nil {
		t.Fatalf("xác nhận chưa có hạn: %v", err)
	}
	if got.DueAt != nil || got.DueTimezone != "" || got.DueSource != models.ActionSourceUnknown {
		t.Fatalf("phải về trạng thái chưa xác định: %+v", got)
	}
	if _, _, ok := ActionItemDueAt(*got); ok {
		t.Fatal("chưa xác định thì không được trả về hạn")
	}
}

func TestUpdateActionItemFields_ScopeIsEnforced(t *testing.T) {
	svc, _, item := setupActionItems(t)
	local := time.Date(2026, 9, 30, 17, 0, 0, 0, time.UTC)
	if _, err := svc.UpdateActionItemFields(item.ID, 2, 9, "member", ActionItemPatch{DueAt: &local, DueTimezone: "Asia/Ho_Chi_Minh"}); err == nil {
		t.Fatal("người khác không được sửa việc của cuộc họp không thuộc phạm vi")
	}
}

func TestSyncActionItems_DoesNotOverwriteHumanEdits(t *testing.T) {
	svc, meeting, item := setupActionItems(t)
	db := svc.GetDB()
	// 17:00 giờ tường theo Asia/Ho_Chi_Minh ⇒ 10:00 UTC.
	local := time.Date(2026, 9, 30, 17, 0, 0, 0, time.UTC)
	wantUTC := time.Date(2026, 9, 30, 10, 0, 0, 0, time.UTC)
	human, err := svc.UpdateActionItemFields(item.ID, 1, 1, "member", ActionItemPatch{
		DueAt: &local, DueTimezone: "Asia/Ho_Chi_Minh", AssigneeID: func() *uint { id := uint(1); return &id }(),
	})
	if err != nil {
		t.Fatalf("người dùng sửa: %v", err)
	}

	// Máy trích xuất lại cùng việc với người phụ trách/hạn khác hẳn.
	if _, err := svc.SyncActionItems(meeting.ID, 1, []string{"Việc: nộp báo cáo quý | Người phụ trách: Chị Lan | Hạn: 15/10"}); err != nil {
		t.Fatalf("đồng bộ: %v", err)
	}

	var reloaded models.ActionItem
	if err := db.First(&reloaded, item.ID).Error; err != nil {
		t.Fatalf("việc phải còn: %v", err)
	}
	if reloaded.AssigneeSource != models.ActionSourceHuman || reloaded.Assignee != human.Assignee {
		t.Fatalf("người phụ trách do người dùng đặt không được bị ghi đè: %+v", reloaded)
	}
	if reloaded.DueSource != models.ActionSourceHuman || reloaded.DueAt == nil || !reloaded.DueAt.UTC().Equal(wantUTC) {
		t.Fatalf("hạn do người dùng đặt không được bị ghi đè: %+v", reloaded)
	}
	if reloaded.Due != "trước 30/9" {
		t.Fatalf("chuỗi hạn cũ phải giữ nguyên, nhận %q", reloaded.Due)
	}
}

func TestSyncActionItems_KeepsHumanEditedItemNoLongerMentioned(t *testing.T) {
	svc, meeting, item := setupActionItems(t)
	db := svc.GetDB()
	local := time.Date(2026, 9, 30, 17, 0, 0, 0, time.UTC)
	if _, err := svc.UpdateActionItemFields(item.ID, 1, 1, "member", ActionItemPatch{DueAt: &local, DueTimezone: "Asia/Ho_Chi_Minh"}); err != nil {
		t.Fatal(err)
	}
	// Một việc khác do máy tạo, sẽ bị coi là cũ.
	ai := models.ActionItem{MeetingID: meeting.ID, UserID: 1, Text: "việc máy tạo", DueSource: models.ActionSourceAI, AssigneeSource: models.ActionSourceAI}
	if err := db.Create(&ai).Error; err != nil {
		t.Fatal(err)
	}

	if _, err := svc.SyncActionItems(meeting.ID, 1, []string{"một việc hoàn toàn mới"}); err != nil {
		t.Fatalf("đồng bộ: %v", err)
	}

	var kept models.ActionItem
	if err := db.First(&kept, item.ID).Error; err != nil {
		t.Fatal("việc người dùng đã sửa không được bị xoá khi máy không nhắc tới nữa")
	}
	var gone int64
	db.Model(&models.ActionItem{}).Where("id = ?", ai.ID).Count(&gone)
	if gone != 0 {
		t.Fatal("việc chỉ do máy tạo và không còn trong danh sách mới thì phải bị dọn")
	}
}

func TestSyncActionItems_StillUpdatesMachineItems(t *testing.T) {
	svc, meeting, item := setupActionItems(t)
	db := svc.GetDB()
	// Việc gốc chưa ai sửa tay: máy được phép cập nhật.
	if _, err := svc.SyncActionItems(meeting.ID, 1, []string{"Việc: nộp báo cáo quý | Người phụ trách: Chị Lan | Hạn: 15/10"}); err != nil {
		t.Fatalf("đồng bộ: %v", err)
	}
	var reloaded models.ActionItem
	if err := db.First(&reloaded, item.ID).Error; err != nil {
		t.Fatal(err)
	}
	if reloaded.Assignee != "Chị Lan" {
		t.Fatalf("việc chưa ai sửa thì máy được cập nhật, nhận %q", reloaded.Assignee)
	}
	if reloaded.AssigneeSource != models.ActionSourceAI || reloaded.DueSource != models.ActionSourceAI {
		t.Fatalf("nguồn phải là ai (chờ người xác nhận): %q %q", reloaded.AssigneeSource, reloaded.DueSource)
	}
	if reloaded.DueAt != nil {
		t.Fatal("máy không được tự quy đổi '15/10' thành hạn có kiểu")
	}
}

func TestSyncActionItems_UnknownAssigneeStaysUnknown(t *testing.T) {
	svc, meeting, item := setupActionItems(t)
	db := svc.GetDB()
	if _, err := svc.SyncActionItems(meeting.ID, 1, []string{"nộp báo cáo quý"}); err != nil {
		t.Fatalf("đồng bộ: %v", err)
	}
	var reloaded models.ActionItem
	if err := db.First(&reloaded, item.ID).Error; err != nil {
		t.Fatal(err)
	}
	if reloaded.AssigneeSource != models.ActionSourceUnknown || reloaded.DueSource != models.ActionSourceUnknown {
		t.Fatalf("thiếu thông tin thì phải là chưa xác định, không phải 'ai': %q %q", reloaded.AssigneeSource, reloaded.DueSource)
	}
}

// EnsureActionItemTypedFieldsForTest — bọc lời gọi di trú để fixture chạy đúng như
// lúc khởi động thật (đánh dấu nguồn cho dữ liệu chữ cũ).
func EnsureActionItemTypedFieldsForTest(db *gorm.DB) {
	database.EnsureActionItemTypedFields(db)
}
