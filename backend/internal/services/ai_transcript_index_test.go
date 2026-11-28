package services

import (
	"encoding/json"
	"strings"
	"testing"

	"cohere-stt-backend/internal/models"
)

// W08 — transcript đưa cho AI phải đánh số theo CHỈ SỐ ĐOẠN, để citations trỏ
// thẳng về đoạn (kèm mốc thời gian nghe lại) thay vì theo số dòng văn bản hiển
// thị (văn bản hiển thị gộp các đoạn ngắn, số dòng khác số đoạn).

func TestAITranscriptWithSegmentIndex_NumbersSegmentsNotDisplayedLines(t *testing.T) {
	db, meetings := setupW08(t)
	meeting := models.Meeting{UserID: 1, Title: "Họp đánh số"}
	if err := db.Create(&meeting).Error; err != nil {
		t.Fatalf("tạo cuộc họp: %v", err)
	}
	segments := []models.Segment{
		{Text: "Bước vào", Start: 0, End: 1, Speaker: "SPEAKER_00"},
		{Text: "trạng thái này trong", Start: 1, End: 2, Speaker: "SPEAKER_00"},
		{Text: "", Start: 2, End: 3, Speaker: "SPEAKER_00"},
		{Text: "Kết luận: giữ nguyên tiến độ.", Start: 3, End: 5, Speaker: "SPEAKER_01"},
	}
	if err := db.Create(&models.Speaker{MeetingID: meeting.ID, Label: "SPEAKER_01", Name: "Chủ trì"}).Error; err != nil {
		t.Fatalf("tạo người nói: %v", err)
	}

	text := meetings.AITranscriptWithSegmentIndex(meeting.ID, "văn bản dự phòng", mustJSON(segments))
	lines := strings.Split(text, "\n")
	if len(lines) != 3 {
		t.Fatalf("phải có 3 dòng cho 3 đoạn có nội dung: %q", text)
	}
	// Đoạn rỗng bị bỏ nhưng SỐ của các đoạn sau không đổi (đúng chỉ số đoạn).
	if !strings.HasPrefix(lines[0], "[0] ") || !strings.HasPrefix(lines[1], "[1] ") || !strings.HasPrefix(lines[2], "[3] ") {
		t.Fatalf("số ở đầu dòng phải là chỉ số đoạn: %q", lines)
	}
	if !strings.Contains(lines[2], "Chủ trì:") {
		t.Errorf("phải dùng tên người nói đã đặt: %q", lines[2])
	}

	// Không có đoạn nào → quay về văn bản dự phòng (đã chuẩn hoá câu).
	if got := meetings.AITranscriptWithSegmentIndex(meeting.ID, "văn bản dự phòng", ""); !strings.Contains(got, "dự phòng") {
		t.Errorf("không có đoạn thì dùng văn bản dự phòng: %q", got)
	}
}

func TestAITranscriptWithSegmentIndex_CitationsFromPromptVerify(t *testing.T) {
	db, meetings := setupW08(t)
	meeting := models.Meeting{UserID: 1, Title: "Họp trích dẫn"}
	if err := db.Create(&meeting).Error; err != nil {
		t.Fatalf("tạo cuộc họp: %v", err)
	}
	segments := []models.Segment{
		{Text: "Ngân sách dự kiến cho quý bốn là năm trăm triệu đồng.", Start: 5, End: 12, Speaker: "Kế toán"},
		{Text: "Chúng tôi sẽ hoàn thành báo cáo trước ngày ba mươi tháng mười hai.", Start: 12, End: 20, Speaker: "Kế toán"},
	}
	if err := db.Create(&models.Transcript{
		MeetingID: meeting.ID,
		Text:      "Ngân sách dự kiến cho quý bốn là năm trăm triệu đồng. Chúng tôi sẽ hoàn thành báo cáo trước ngày ba mươi tháng mười hai.",
		Segments:  mustJSON(segments),
	}).Error; err != nil {
		t.Fatalf("tạo transcript: %v", err)
	}
	transcript := models.Transcript{}
	db.Where("meeting_id = ?", meeting.ID).First(&transcript)

	// Đây là "cách model nhìn thấy transcript" — và chỉ số nó dùng phải đối
	// chiếu được với bảng đoạn.
	promptText := meetings.AITranscriptWithSegmentIndex(meeting.ID, transcript.Text, transcript.Segments)
	if !strings.HasPrefix(promptText, "[0] ") {
		t.Fatalf("transcript cho AI phải có số đoạn: %q", promptText)
	}
	cites := []SummaryCitation{
		{Claim: "Ngân sách quý bốn", SegmentIndex: 0, Quote: "Ngân sách dự kiến cho quý bốn là năm trăm triệu đồng"},
		{Claim: "Hạn báo cáo", SegmentIndex: 1, Quote: "Chúng tôi sẽ hoàn thành báo cáo trước ngày ba mươi tháng mười hai"},
		{Claim: "Sai chỉ số nhưng câu có thật", SegmentIndex: 0, Quote: "Chúng tôi sẽ hoàn thành báo cáo trước ngày ba mươi tháng mười hai"},
		{Claim: "Bịa hoàn toàn", SegmentIndex: 1, Quote: "Hội đồng đã phê duyệt ngân sách tám trăm triệu đồng"},
	}
	got := VerifyCitations(cites, segments)
	if len(got.Citations) != 3 || got.Rejected != 1 {
		t.Fatalf("3 trích dẫn thật (1 phải sửa chỉ số) và 1 bịa: %+v (từ chối %d)", got.Citations, got.Rejected)
	}
	if !got.Citations[2].Corrected || got.Citations[2].SegmentIndex != 1 {
		t.Errorf("trích dẫn lệch chỉ số phải được sửa về đoạn đúng: %+v", got.Citations[2])
	}
}

func TestNormalizeTranscriptLines_KeepsLineBreaks(t *testing.T) {
	got := normalizeTranscriptLines("  câu một   có   nhiều   khoảng trắng \n\n câu hai \r\n câu ba ")
	want := "câu một có nhiều khoảng trắng\ncâu hai\ncâu ba"
	if got != want {
		t.Fatalf("phải gộp khoảng trắng theo dòng và giữ xuống dòng:\n%q\n%q", got, want)
	}
}

func TestNumberedLines_DoesNotRenumberSegmentLines(t *testing.T) {
	got := numberedLines("[3] Kế toán: Ngân sách quý bốn là năm trăm triệu đồng.\n[4] Chủ trì: Thống nhất giữ tiến độ.")
	want := "[3] Kế toán: Ngân sách quý bốn là năm trăm triệu đồng.\n[4] Chủ trì: Thống nhất giữ tiến độ."
	if got != want {
		t.Fatalf("dòng đã có số đoạn không được đánh số lại:\n%q\n%q", got, want)
	}
	// Văn bản chưa đánh số vẫn được đánh số như trước.
	if got := numberedLines("a\nb"); got != "[0] a\n[1] b" {
		t.Fatalf("văn bản chưa có số phải được đánh số: %q", got)
	}
}

func mustJSON(v interface{}) string {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(raw)
}
