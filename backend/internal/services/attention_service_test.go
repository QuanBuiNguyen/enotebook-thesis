package services

import (
	"testing"
	"time"

	"cohere-stt-backend/internal/models"
)

// W10 — ưu tiên nội dung trang chủ: việc cần xử lý và việc gần hạn.
//
// Vì sao cần lớp này: đây là hai danh sách người dùng nhìn ĐẦU TIÊN, và cả hai đều đọc dữ liệu
// cuộc họp. Nếu phạm vi sai ở đây thì hoặc người dùng thấy việc của người khác (rò dữ liệu), hoặc
// không thấy việc của chính mình trong thư mục được chia sẻ (mất việc — nguy hiểm hơn vì im lặng).
//
// Dùng lại fixture W12: chủ (tổ chức 1), người cùng tổ chức, người NGOÀI tổ chức (tổ chức 2),
// admin, một thư mục và một cuộc họp trong thư mục đó.

func TestListMeetingsNeedingAttention_ScopeAndOrder(t *testing.T) {
	f := newShareFixture(t)
	db := f.svc.GetDB()

	// Cuộc họp trong thư mục: chờ xử lý → đang xử lý → lỗi (ba mức ưu tiên khác nhau).
	second, err := f.svc.CreateMeeting("cuộc họp thứ hai cần xử lý", "", time.Now(), time.Now(), f.owner.ID)
	if err != nil {
		t.Fatalf("tạo cuộc họp: %v", err)
	}
	if err := db.Model(&models.Meeting{}).Where("id = ?", f.meetingID).Update("status", "pending").Error; err != nil {
		t.Fatalf("đặt trạng thái: %v", err)
	}
	if err := db.Model(&models.Meeting{}).Where("id = ?", second.ID).Update("status", "failed").Error; err != nil {
		t.Fatalf("đặt trạng thái: %v", err)
	}
	// Một cuộc họp đã xong: KHÔNG được coi là cần xử lý.
	done, err := f.svc.CreateMeeting("cuộc họp đã xong", "", time.Now(), time.Now(), f.owner.ID)
	if err != nil {
		t.Fatalf("tạo cuộc họp: %v", err)
	}
	if err := db.Model(&models.Meeting{}).Where("id = ?", done.ID).Update("status", "completed").Error; err != nil {
		t.Fatalf("đặt trạng thái: %v", err)
	}

	meetings, err := f.svc.ListMeetingsNeedingAttention(f.owner.ID, f.owner.OrgID, f.owner.Role, 10)
	if err != nil {
		t.Fatalf("liệt kê cuộc họp cần xử lý: %v", err)
	}
	if len(meetings) != 2 {
		t.Fatalf("chỉ hai cuộc họp đang chờ xử lý, nhận %d", len(meetings))
	}
	if meetings[0].ID != second.ID || meetings[0].Status != "failed" {
		t.Fatalf("cuộc họp LỖI phải đứng đầu, nhận id=%d trạng thái=%q", meetings[0].ID, meetings[0].Status)
	}
	for _, m := range meetings {
		if m.ID == done.ID {
			t.Fatal("cuộc họp đã hoàn thành không được nằm trong 'cần xử lý'")
		}
	}

	// Người cùng tổ chức nhưng chưa được chia sẻ: không thấy gì.
	if got, err := f.svc.ListMeetingsNeedingAttention(f.viewer.ID, f.viewer.OrgID, f.viewer.Role, 10); err != nil || len(got) != 0 {
		t.Fatalf("người chưa được chia sẻ phải thấy 0, nhận %d (err=%v)", len(got), err)
	}
	// Người NGOÀI tổ chức: không thấy gì.
	if got, err := f.svc.ListMeetingsNeedingAttention(f.other.ID, f.other.OrgID, f.other.Role, 10); err != nil || len(got) != 0 {
		t.Fatalf("người ngoài tổ chức phải thấy 0, nhận %d (err=%v)", len(got), err)
	}

	// Được chia sẻ thư mục (mức xem): thấy đúng cuộc họp trong thư mục — việc của cuộc họp khác
	// (không chia sẻ) vẫn không thấy.
	if _, err := f.svc.ShareFolder(f.folder.ID, f.owner.ID, f.owner.OrgID, "member", f.viewer.ID, "view"); err != nil {
		t.Fatalf("chia sẻ thư mục: %v", err)
	}
	shared, err := f.svc.ListMeetingsNeedingAttention(f.viewer.ID, f.viewer.OrgID, f.viewer.Role, 10)
	if err != nil {
		t.Fatalf("liệt kê cho người được chia sẻ: %v", err)
	}
	if len(shared) != 1 || shared[0].ID != f.meetingID {
		t.Fatalf("người được chia sẻ phải thấy đúng cuộc họp trong thư mục, nhận %d", len(shared))
	}
}

func TestListActionItemsDueSoon_ScopeWindowAndOrder(t *testing.T) {
	f := newShareFixture(t)

	items, err := f.svc.SyncActionItems(f.meetingID, f.owner.ID,
		[]string{"việc quá hạn", "việc sắp tới hạn", "việc còn xa", "việc đã xong"})
	if err != nil {
		t.Fatalf("tạo việc được giao: %v", err)
	}
	if len(items) != 4 {
		t.Fatalf("cần 4 việc, nhận %d", len(items))
	}

	setDue := func(index int, when time.Time) {
		t.Helper()
		if _, err := f.svc.UpdateActionItemFields(items[index].ID, f.owner.ID, f.owner.OrgID, f.owner.Role,
			ActionItemPatch{DueAt: &when, DueTimezone: "Asia/Ho_Chi_Minh"}); err != nil {
			t.Fatalf("đặt hạn cho việc %d: %v", index, err)
		}
	}
	now := time.Now().UTC()
	setDue(0, now.AddDate(0, 0, -2)) // quá hạn 2 ngày
	setDue(1, now.AddDate(0, 0, 2))  // còn 2 ngày
	setDue(2, now.AddDate(0, 0, 30)) // còn 30 ngày — ngoài cửa sổ 7 ngày
	setDue(3, now.AddDate(0, 0, 1))  // còn 1 ngày nhưng ĐÃ XONG

	if err := f.svc.ToggleActionItemDone(items[3].ID, f.owner.ID, f.owner.OrgID, f.owner.Role, true); err != nil {
		t.Fatalf("đánh dấu xong: %v", err)
	}

	// Việc dữ liệu CŨ (hạn dạng chuỗi, DueAt nil) không được suy đoán thành ngày.
	legacy := models.ActionItem{MeetingID: f.meetingID, UserID: f.owner.ID, Text: "việc dữ liệu cũ",
		Due: "cuối tháng sau", DueLegacy: "cuối tháng sau", DueSource: models.ActionSourceLegacy}
	if err := f.svc.GetDB().Create(&legacy).Error; err != nil {
		t.Fatalf("tạo việc dữ liệu cũ: %v", err)
	}

	due, err := f.svc.ListActionItemsDueSoon(f.owner.ID, f.owner.OrgID, f.owner.Role, 7, 10)
	if err != nil {
		t.Fatalf("liệt kê việc gần hạn: %v", err)
	}
	if len(due) != 2 {
		t.Fatalf("chỉ việc quá hạn và việc còn 2 ngày là trong cửa sổ, nhận %d", len(due))
	}
	if !due[0].Overdue {
		t.Fatal("việc quá hạn phải đứng đầu và được đánh dấu quá hạn")
	}
	if due[0].ID != items[0].ID || due[1].ID != items[1].ID {
		t.Fatalf("thứ tự phải theo hạn tăng dần, nhận %d rồi %d", due[0].ID, due[1].ID)
	}
	if due[0].DaysLeft >= 0 {
		t.Fatalf("việc quá hạn phải có DaysLeft âm (số ngày còn lại), nhận %d", due[0].DaysLeft)
	}
	if due[1].DaysLeft < 1 {
		t.Fatalf("việc còn 2 ngày phải có DaysLeft ≥ 1, nhận %d", due[1].DaysLeft)
	}
	if due[0].MeetingTitle != "họp trong thư mục chia sẻ" {
		t.Fatalf("phải kèm tên cuộc họp để bấm tới, nhận %q", due[0].MeetingTitle)
	}
	if due[0].DueTimezone != "Asia/Ho_Chi_Minh" {
		t.Fatalf("phải giữ vùng giờ để hiển thị đúng, nhận %q", due[0].DueTimezone)
	}

	// Phạm vi: người chưa được chia sẻ không thấy việc nào…
	if got, err := f.svc.ListActionItemsDueSoon(f.viewer.ID, f.viewer.OrgID, f.viewer.Role, 7, 10); err != nil || len(got) != 0 {
		t.Fatalf("người chưa được chia sẻ phải thấy 0 việc, nhận %d (err=%v)", len(got), err)
	}
	// …và người NGOÀI tổ chức cũng vậy.
	if got, err := f.svc.ListActionItemsDueSoon(f.other.ID, f.other.OrgID, f.other.Role, 7, 10); err != nil || len(got) != 0 {
		t.Fatalf("người ngoài tổ chức phải thấy 0 việc, nhận %d (err=%v)", len(got), err)
	}
	// …còn người được chia sẻ thì thấy (cùng một quy tắc phạm vi với danh sách/tìm kiếm).
	if _, err := f.svc.ShareFolder(f.folder.ID, f.owner.ID, f.owner.OrgID, "member", f.viewer.ID, "view"); err != nil {
		t.Fatalf("chia sẻ thư mục: %v", err)
	}
	if got, err := f.svc.ListActionItemsDueSoon(f.viewer.ID, f.viewer.OrgID, f.viewer.Role, 7, 10); err != nil || len(got) != 2 {
		t.Fatalf("người được chia sẻ phải thấy 2 việc, nhận %d (err=%v)", len(got), err)
	}
}
