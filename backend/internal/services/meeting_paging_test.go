package services

import (
	"fmt"
	"testing"
	"time"

	"cohere-stt-backend/internal/models"
)

// W09 — bộ lọc trạng thái phải chạy Ở SQL, TRƯỚC khi phân trang.
//
// Bẫy cụ thể: nếu lấy một trang rồi mới lọc trạng thái thì "trang 1 / 2 dòng" của bộ lọc
// sẽ là "20 dòng đầu của toàn bộ danh sách, rồi lọc" — thiếu dữ liệu và tổng số sai.
// Test này khoá đúng thứ tự đó.
func TestMeetingPaging_StatusFilterRunsBeforePaging(t *testing.T) {
	db := setupMeetingTestDB(t)
	svc := NewMeetingService(db)

	copied := t.Name()
	owner := models.User{Username: "w09-" + copied, Role: "member", OrgID: 9491}
	if err := db.Create(&owner).Error; err != nil {
		t.Fatalf("tạo người dùng: %v", err)
	}

	// 5 hoàn thành + 2 lỗi: đủ để phân trang trong lòng một bộ lọc.
	for i := 0; i < 5; i++ {
		m, err := svc.CreateMeeting(fmt.Sprintf("w09 xong %d %s", i, copied), "", time.Now(), time.Now(), owner.ID)
		if err != nil {
			t.Fatalf("tạo cuộc họp: %v", err)
		}
		if err := db.Model(&models.Meeting{}).Where("id = ?", m.ID).Update("status", "completed").Error; err != nil {
			t.Fatalf("đặt trạng thái: %v", err)
		}
	}
	for i := 0; i < 2; i++ {
		m, err := svc.CreateMeeting(fmt.Sprintf("w09 loi %d %s", i, copied), "", time.Now(), time.Now(), owner.ID)
		if err != nil {
			t.Fatalf("tạo cuộc họp: %v", err)
		}
		if err := db.Model(&models.Meeting{}).Where("id = ?", m.ID).Update("status", "failed").Error; err != nil {
			t.Fatalf("đặt trạng thái: %v", err)
		}
	}

	filter := MeetingListFilter{Statuses: []string{"completed"}}

	page1, total1, err := svc.GetMeetingsPaginatedInScope(owner.ID, owner.OrgID, "member", 1, 2, "", "", filter)
	if err != nil {
		t.Fatal(err)
	}
	if total1 != 5 {
		t.Fatalf("tổng theo bộ lọc phải là 5 (không phải 7), nhận %d", total1)
	}
	if len(page1) != 2 {
		t.Fatalf("trang 1 phải có 2 dòng, nhận %d", len(page1))
	}

	page3, _, err := svc.GetMeetingsPaginatedInScope(owner.ID, owner.OrgID, "member", 3, 2, "", "", filter)
	if err != nil {
		t.Fatal(err)
	}
	if len(page3) != 1 {
		t.Fatalf("trang 3 phải có 1 dòng (5 dòng / 2 mỗi trang), nhận %d", len(page3))
	}

	page4, total4, err := svc.GetMeetingsPaginatedInScope(owner.ID, owner.OrgID, "member", 4, 2, "", "", filter)
	if err != nil {
		t.Fatal(err)
	}
	if len(page4) != 0 || total4 != 5 {
		t.Fatalf("trang 4 phải rỗng nhưng tổng vẫn 5, nhận %d dòng / tổng %d", len(page4), total4)
	}

	// Không lọc: thấy cả 7.
	_, totalAll, err := svc.GetMeetingsPaginatedInScope(owner.ID, owner.OrgID, "member", 1, 100, "", "", MeetingListFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if totalAll != 7 {
		t.Fatalf("không lọc phải thấy 7 cuộc họp, nhận %d", totalAll)
	}

	// Bộ lọc trạng thái lỗi độc lập.
	failed, totalFailed, err := svc.GetMeetingsPaginatedInScope(owner.ID, owner.OrgID, "member", 1, 100, "", "", MeetingListFilter{Statuses: []string{"failed"}})
	if err != nil {
		t.Fatal(err)
	}
	if totalFailed != 2 || len(failed) != 2 {
		t.Fatalf("lọc trạng thái lỗi phải là 2, nhận %d/%d", len(failed), totalFailed)
	}
	for _, m := range failed {
		if m.Status != "failed" {
			t.Fatalf("kết quả lọc phải toàn trạng thái lỗi, nhận %q", m.Status)
		}
	}
}
