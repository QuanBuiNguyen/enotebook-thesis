package handlers

import (
	"strings"
	"testing"

	"cohere-stt-backend/internal/models"
)

// W12 (giao diện) — bảng cuộc họp lọc theo THƯ MỤC.
//
// Lớp chứng minh nối dây cho phần thư mục trên giao diện:
//   - `?folder=<id>` và `?folder=none` phải lọc Ở SQL, không lọc sau khi phân trang;
//   - `?folder_id=<id>` (tên tham số cũ) phải còn chạy — API cũ không được vỡ;
//   - dòng đếm phải nói "đang lọc" khi đang lọc theo thư mục;
//   - mỗi dòng phải mang TÊN thư mục, nếu không người dùng không biết cuộc họp đang ở đâu.
func TestMeetingsTable_FolderFilterAndTag(t *testing.T) {
	f := newTablePagingFixture(t, "completed", "completed", "completed")
	db := f.svc.GetDB()

	var meetings []models.Meeting
	if err := db.Where("user_id = ?", f.owner.ID).Order("id ASC").Find(&meetings).Error; err != nil {
		t.Fatalf("đọc cuộc họp: %v", err)
	}
	if len(meetings) != 3 {
		t.Fatalf("cần 3 cuộc họp, nhận %d", len(meetings))
	}

	folderA, err := f.svc.CreateFolder(f.owner.ID, f.owner.OrgID, "Thư mục A")
	if err != nil {
		t.Fatalf("tạo thư mục A: %v", err)
	}
	folderB, err := f.svc.CreateFolder(f.owner.ID, f.owner.OrgID, "Thư mục B")
	if err != nil {
		t.Fatalf("tạo thư mục B: %v", err)
	}

	if _, err := f.svc.AssignMeetingsToFolder([]uint{meetings[0].ID, meetings[1].ID}, &folderA.ID,
		f.owner.ID, f.owner.OrgID, f.owner.Role); err != nil {
		t.Fatalf("xếp hai cuộc họp vào thư mục A: %v", err)
	}
	if _, err := f.svc.AssignMeetingsToFolder([]uint{meetings[2].ID}, &folderB.ID,
		f.owner.ID, f.owner.OrgID, f.owner.Role); err != nil {
		t.Fatalf("xếp cuộc họp vào thư mục B: %v", err)
	}

	// 1. Lọc theo thư mục A: đúng hai dòng, có tên thư mục, và dòng đếm nói đang lọc.
	code, body := f.get(t, "?folder="+itoa(folderA.ID))
	if code != 200 {
		t.Fatalf("lọc theo thư mục phải là 200, nhận %d", code)
	}
	if !strings.Contains(body, meetings[0].Title) || !strings.Contains(body, meetings[1].Title) {
		t.Fatalf("thư mục A phải có cả hai cuộc họp đã xếp")
	}
	if strings.Contains(body, meetings[2].Title) {
		t.Fatalf("cuộc họp thuộc thư mục B không được xuất hiện khi lọc thư mục A")
	}
	if !strings.Contains(body, "Thư mục A") || !strings.Contains(body, "tag-folder") {
		t.Fatalf("mỗi dòng phải mang tên thư mục, nhận: %s", firstChars(body, 400))
	}
	if !strings.Contains(body, "2 cuộc họp khớp bộ lọc") || !strings.Contains(body, "đang lọc") {
		t.Fatalf("dòng đếm phải nói rõ đang lọc, nhận: %s", firstChars(body, 400))
	}

	// 2. "Chưa xếp thư mục": không cuộc họp nào — cả ba đều đã được xếp.
	code, body = f.get(t, "?folder=none")
	if code != 200 {
		t.Fatalf("folder=none phải là 200, nhận %d", code)
	}
	if !strings.Contains(body, "Không có cuộc họp nào khớp bộ lọc") {
		t.Fatalf("khi mọi cuộc họp đã xếp thư mục thì 'chưa xếp' phải rỗng, nhận: %s", firstChars(body, 300))
	}

	// 3. Tên tham số cũ `folder_id` vẫn phải chạy (API đã phát hành không được vỡ).
	code, body = f.get(t, "?folder_id="+itoa(folderB.ID))
	if code != 200 {
		t.Fatalf("folder_id phải là 200, nhận %d", code)
	}
	if !strings.Contains(body, meetings[2].Title) {
		t.Fatalf("folder_id (tên cũ) phải lọc đúng như folder")
	}

	// 4. Bỏ khỏi thư mục: xếp về "none" rồi lọc lại "chưa xếp" phải thấy cuộc họp đó.
	if _, err := f.svc.AssignMeetingsToFolder([]uint{meetings[2].ID}, nil,
		f.owner.ID, f.owner.OrgID, f.owner.Role); err != nil {
		t.Fatalf("bỏ cuộc họp khỏi thư mục: %v", err)
	}
	code, body = f.get(t, "?folder=none")
	if code != 200 {
		t.Fatalf("folder=none phải là 200, nhận %d", code)
	}
	if !strings.Contains(body, meetings[2].Title) {
		t.Fatalf("cuộc họp vừa bỏ khỏi thư mục phải xuất hiện ở 'chưa xếp thư mục'")
	}

	// 5. Thư mục không tồn tại: rỗng, không lỗi.
	code, body = f.get(t, "?folder=999999")
	if code != 200 {
		t.Fatalf("thư mục không tồn tại phải trả về rỗng chứ không lỗi, nhận %d", code)
	}
	if strings.Contains(body, meetings[0].Title) {
		t.Fatalf("thư mục không tồn tại không được trả về cuộc họp nào")
	}
}

// Lọc theo thư mục phải KẾT HỢP được với bộ lọc trạng thái (người dùng lọc nhiều thứ cùng lúc).
func TestMeetingsTable_FolderCombinesWithStatus(t *testing.T) {
	f := newTablePagingFixture(t, "completed", "failed")
	db := f.svc.GetDB()

	var meetings []models.Meeting
	if err := db.Where("user_id = ?", f.owner.ID).Order("id ASC").Find(&meetings).Error; err != nil {
		t.Fatalf("đọc cuộc họp: %v", err)
	}
	folder, err := f.svc.CreateFolder(f.owner.ID, f.owner.OrgID, "Thư mục kết hợp")
	if err != nil {
		t.Fatalf("tạo thư mục: %v", err)
	}
	if _, err := f.svc.AssignMeetingsToFolder([]uint{meetings[0].ID, meetings[1].ID}, &folder.ID,
		f.owner.ID, f.owner.OrgID, f.owner.Role); err != nil {
		t.Fatalf("xếp cuộc họp: %v", err)
	}

	code, body := f.get(t, "?folder="+itoa(folder.ID)+"&status=failed")
	if code != 200 {
		t.Fatalf("phải là 200, nhận %d", code)
	}
	if !strings.Contains(body, "1 cuộc họp khớp bộ lọc") {
		t.Fatalf("thư mục + trạng thái phải lọc cùng nhau (còn 1), nhận: %s", firstChars(body, 400))
	}
	if !strings.Contains(body, meetings[1].Title) {
		t.Fatalf("phải còn cuộc họp trạng thái 'failed' trong thư mục")
	}
	if strings.Contains(body, meetings[0].Title) {
		t.Fatalf("cuộc họp trạng thái 'completed' phải bị loại khi lọc status=failed")
	}
}

func itoa(value uint) string {
	if value == 0 {
		return "0"
	}
	digits := ""
	for value > 0 {
		digits = string(rune('0'+value%10)) + digits
		value /= 10
	}
	return digits
}

func firstChars(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	return text[:limit]
}
