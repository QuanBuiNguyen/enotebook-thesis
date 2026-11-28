package services

import (
	"errors"
	"testing"
	"time"

	"cohere-stt-backend/internal/models"
	"gorm.io/gorm"
)

// W04 — đồng bộ action item (finding DATA-02).
//
// Bản gốc xoá sạch rồi tạo lại toàn bộ: người dùng đã tick "xong" sẽ mất dấu
// ngay khi AI diễn đạt lại việc đó bằng câu khác, ID đổi (client đang giữ ID cũ
// sẽ trỏ sai), và không có transaction nên lỗi giữa đường để lại trạng thái nửa
// vời. Các test dưới đây phải FAIL trên bản gốc và PASS sau khi sửa.

func syncFixture(t *testing.T, suffix string) (*MeetingService, *gorm.DB, uint, uint) {
	t.Helper()
	db := setupMeetingTestDB(t)
	user := models.User{Username: "w04-" + suffix, Role: "member", OrgID: 1}
	if err := db.Create(&user).Error; err != nil {
		t.Fatalf("tạo user: %v", err)
	}
	meeting := models.Meeting{UserID: user.ID, Title: "w04 " + suffix, Status: "completed", StartTime: time.Now()}
	if err := db.Create(&meeting).Error; err != nil {
		t.Fatalf("tạo meeting: %v", err)
	}
	return NewMeetingService(db), db, meeting.ID, user.ID
}

func TestNormalizeActionItemKey(t *testing.T) {
	cases := []struct{ a, b string }{
		{"Nộp báo cáo", "nộp báo cáo"},
		{"Nộp báo cáo", "  Nộp   báo cáo  "},
		{"Nộp báo cáo.", "Nộp báo cáo"},
		{"Nộp báo cáo!", "Nộp báo cáo"},
	}
	for _, c := range cases {
		if NormalizeActionItemKey(c.a) != NormalizeActionItemKey(c.b) {
			t.Errorf("khoá phải giống nhau: %q vs %q", c.a, c.b)
		}
	}
	if NormalizeActionItemKey("Nộp báo cáo tháng 9") == NormalizeActionItemKey("Nộp báo cáo tháng 10") {
		t.Errorf("hai việc khác nhau không được trùng khoá")
	}
	if NormalizeActionItemKey("   ") != "" {
		t.Errorf("nội dung rỗng phải cho khoá rỗng")
	}
}

func TestSyncActionItems_KeepsDoneAndIDOnResync(t *testing.T) {
	svc, db, meetingID, userID := syncFixture(t, "resync")
	input := []string{"Việc: Nộp báo cáo quý | Người phụ trách: A | Hạn: 30/09"}

	first, err := svc.SyncActionItems(meetingID, userID, input)
	if err != nil {
		t.Fatalf("sync lần 1: %v", err)
	}
	if len(first) != 1 {
		t.Fatalf("mong đợi 1 việc, nhận %d", len(first))
	}
	if err := svc.ToggleActionItemDone(first[0].ID, userID, 1, "member", true); err != nil {
		t.Fatalf("tick hoàn thành: %v", err)
	}

	second, err := svc.SyncActionItems(meetingID, userID, input)
	if err != nil {
		t.Fatalf("sync lần 2: %v", err)
	}
	if len(second) != 1 {
		t.Fatalf("mong đợi 1 việc sau đồng bộ lại, nhận %d", len(second))
	}
	if second[0].ID != first[0].ID {
		t.Errorf("ID việc phải ổn định qua các lần đồng bộ: %d -> %d", first[0].ID, second[0].ID)
	}
	if !second[0].Done {
		t.Errorf("trạng thái đã hoàn thành bị mất sau khi đồng bộ lại")
	}
	var rows int64
	db.Model(&models.ActionItem{}).Where("meeting_id = ?", meetingID).Count(&rows)
	if rows != 1 {
		t.Errorf("phải còn đúng 1 dòng, nhận %d", rows)
	}
}

func TestSyncActionItems_KeepsDoneWhenWordingChanges(t *testing.T) {
	svc, _, meetingID, userID := syncFixture(t, "wording")

	first, err := svc.SyncActionItems(meetingID, userID, []string{"Việc: Nộp báo cáo quý | Người phụ trách: A"})
	if err != nil {
		t.Fatalf("sync lần 1: %v", err)
	}
	if err := svc.ToggleActionItemDone(first[0].ID, userID, 1, "member", true); err != nil {
		t.Fatalf("tick hoàn thành: %v", err)
	}

	// AI diễn đạt lại: khác hoa/thường, khoảng trắng và dấu câu cuối câu.
	second, err := svc.SyncActionItems(meetingID, userID, []string{"việc:   nộp báo cáo quý .  | Người phụ trách: A"})
	if err != nil {
		t.Fatalf("sync lần 2: %v", err)
	}
	if len(second) != 1 {
		t.Fatalf("mong đợi 1 việc, nhận %d", len(second))
	}
	if second[0].ID != first[0].ID {
		t.Errorf("việc được nhận ra là cùng một việc: ID phải giữ nguyên (%d -> %d)", first[0].ID, second[0].ID)
	}
	if !second[0].Done {
		t.Errorf("trạng thái đã hoàn thành bị mất khi AI diễn đạt lại")
	}
}

func TestSyncActionItems_RemovesDisappearedAndAddsNew(t *testing.T) {
	svc, db, meetingID, userID := syncFixture(t, "delta")

	first, err := svc.SyncActionItems(meetingID, userID, []string{
		"Việc: Nộp báo cáo quý | Người phụ trách: A",
		"Việc: Họp nhóm tháng 10 | Người phụ trách: B",
	})
	if err != nil {
		t.Fatalf("sync lần 1: %v", err)
	}
	if err := svc.ToggleActionItemDone(first[0].ID, userID, 1, "member", true); err != nil {
		t.Fatalf("tick hoàn thành: %v", err)
	}

	second, err := svc.SyncActionItems(meetingID, userID, []string{
		"Nộp báo cáo quý",
		"Việc: Chuẩn bị tài liệu họp | Người phụ trách: C",
	})
	if err != nil {
		t.Fatalf("sync lần 2: %v", err)
	}
	if len(second) != 2 {
		t.Fatalf("mong đợi 2 việc, nhận %d", len(second))
	}
	if second[0].ID != first[0].ID || !second[0].Done {
		t.Errorf("việc còn lại phải giữ ID và trạng thái hoàn thành (id %d->%d done=%v)",
			first[0].ID, second[0].ID, second[0].Done)
	}
	if second[1].Done {
		t.Errorf("việc mới không được mặc định là đã xong")
	}
	var gone int64
	db.Model(&models.ActionItem{}).Where("id = ?", first[1].ID).Count(&gone)
	if gone != 0 {
		t.Errorf("việc đã biến mất khỏi danh sách phải bị xoá")
	}
}

func TestSyncActionItems_RollsBackOnFailure(t *testing.T) {
	svc, db, meetingID, userID := syncFixture(t, "atomic")

	first, err := svc.SyncActionItems(meetingID, userID, []string{"Việc: Nộp báo cáo quý | Người phụ trách: A"})
	if err != nil {
		t.Fatalf("sync lần 1: %v", err)
	}
	if err := svc.ToggleActionItemDone(first[0].ID, userID, 1, "member", true); err != nil {
		t.Fatalf("tick hoàn thành: %v", err)
	}

	// Giả lập lỗi khi ghi action item: lần đồng bộ phải thất bại NGUYÊN TỬ,
	// không được để lại trạng thái nửa vời (việc cũ mất, việc mới không có).
	fail := false
	if err := db.Callback().Create().Before("gorm:create").Register("w04_fail_create", func(tx *gorm.DB) {
		if fail && tx.Statement != nil && tx.Statement.Schema != nil && tx.Statement.Schema.Name == "ActionItem" {
			tx.AddError(errors.New("lỗi giả lập khi ghi action item"))
		}
	}); err != nil {
		t.Fatalf("đăng ký callback: %v", err)
	}
	fail = true
	if _, err := svc.SyncActionItems(meetingID, userID, []string{
		"Nộp báo cáo quý",
		"Việc: Việc mới sẽ gây lỗi | Người phụ trách: B",
	}); err == nil {
		t.Fatal("đồng bộ phải trả lỗi khi không ghi được")
	}
	fail = false

	var items []models.ActionItem
	db.Where("meeting_id = ?", meetingID).Order("id ASC").Find(&items)
	if len(items) != 1 || items[0].ID != first[0].ID || !items[0].Done {
		t.Errorf("lỗi giữa đường phải được rollback, dữ liệu cũ giữ nguyên; nhận %+v", items)
	}
}

func TestSyncActionItems_EmptyListClearsItems(t *testing.T) {
	svc, db, meetingID, userID := syncFixture(t, "empty")

	if _, err := svc.SyncActionItems(meetingID, userID, []string{"Việc: Nộp báo cáo quý"}); err != nil {
		t.Fatalf("sync lần 1: %v", err)
	}
	got, err := svc.SyncActionItems(meetingID, userID, nil)
	if err != nil {
		t.Fatalf("sync rỗng: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("danh sách rỗng phải xoá hết việc, nhận %d", len(got))
	}
	var rows int64
	db.Model(&models.ActionItem{}).Where("meeting_id = ?", meetingID).Count(&rows)
	if rows != 0 {
		t.Errorf("phải xoá hết việc khi tóm tắt không còn việc nào, còn %d dòng", rows)
	}
}

func TestSyncActionItems_DedupesDuplicateLines(t *testing.T) {
	svc, db, meetingID, userID := syncFixture(t, "dupe")

	got, err := svc.SyncActionItems(meetingID, userID, []string{
		"Nộp báo cáo quý",
		"nộp báo cáo quý.",
		"Việc: Nộp báo cáo quý | Người phụ trách: A",
	})
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if len(got) != 1 {
		t.Errorf("ba dòng cùng một việc phải gộp thành một, nhận %d", len(got))
	}
	var rows int64
	db.Model(&models.ActionItem{}).Where("meeting_id = ?", meetingID).Count(&rows)
	if rows != 1 {
		t.Errorf("chỉ được ghi 1 dòng, nhận %d", rows)
	}
}
