package services

import (
	"context"
	"encoding/json"
	"testing"

	"cohere-stt-backend/internal/models"
	"gorm.io/gorm"
)

// W08 — phiên bản transcript và trạng thái biên bản.
//
// Gate của kế hoạch: thêm/xoá/đảo đoạn, câu lặp, đổi người nói, gộp đoạn, trích
// dẫn giả, và sửa transcript cùng lúc với sinh biên bản — tất cả phải để lại dấu
// vết đúng: phiên bản mới khi nội dung đổi, biên bản cũ bị coi là cũ, và KHÔNG
// được tự nhận là đã duyệt.

func setupW08(t *testing.T) (*gorm.DB, *MeetingService) {
	t.Helper()
	db := setupMeetingTestDB(t)
	if err := db.AutoMigrate(&models.TranscriptRevision{}, &models.MeetingAISummary{}, &models.ActionItem{}, &models.Transcript{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db, NewMeetingServiceWithStorage(db, t.TempDir())
}

func createTranscriptRow(t *testing.T, db *gorm.DB, meetingID uint, segments []models.Segment, text string) *models.Transcript {
	t.Helper()
	raw, err := json.Marshal(segments)
	if err != nil {
		t.Fatalf("marshal segments: %v", err)
	}
	transcript := &models.Transcript{MeetingID: meetingID, Text: text, Segments: string(raw)}
	if err := db.Create(transcript).Error; err != nil {
		t.Fatalf("tạo transcript: %v", err)
	}
	return transcript
}

func segFixture() []models.Segment {
	return []models.Segment{
		{Text: "Ngân sách dự kiến cho quý bốn là năm trăm triệu đồng.", Start: 5, End: 12, Speaker: "Kế toán"},
		{Text: "Chúng tôi sẽ hoàn thành báo cáo trước ngày ba mươi tháng mười hai.", Start: 12, End: 20, Speaker: "Kế toán"},
	}
}

func TestTranscriptRevision_NewRevisionOnlyWhenContentChanges(t *testing.T) {
	db, _ := setupW08(t)
	revisions := NewTranscriptRevisionService(db)
	transcript := createTranscriptRow(t, db, 101, segFixture(), "nội dung gốc")

	first, err := revisions.RecordRevision(transcript, RevisionSourceASR)
	if err != nil || first.Revision != 1 || first.Source != RevisionSourceASR {
		t.Fatalf("phiên bản đầu phải là 1/asr: %+v (%v)", first, err)
	}
	if first.SegmentCount != 2 {
		t.Fatalf("phải đếm 2 đoạn, nhận %d", first.SegmentCount)
	}

	same, err := revisions.RecordRevision(transcript, RevisionSourceASR)
	if err != nil {
		t.Fatalf("ghi lại: %v", err)
	}
	if same.ID != first.ID {
		t.Fatalf("nội dung không đổi thì KHÔNG được tạo phiên bản mới (%d vs %d)", same.ID, first.ID)
	}
	if numbers, _ := revisions.SortedRevisionsForTest(101); len(numbers) != 1 {
		t.Fatalf("chỉ được có một phiên bản, nhận %v", numbers)
	}

	// Sửa nội dung một đoạn → phiên bản 2.
	edited := *transcript
	segs := segFixture()
	segs[0].Text = "Ngân sách dự kiến cho quý bốn là sáu trăm triệu đồng."
	raw, _ := json.Marshal(segs)
	edited.Segments = string(raw)
	second, _ := revisions.RecordRevision(&edited, RevisionSourceCorrection)
	if second.Revision != 2 || second.Source != RevisionSourceCorrection {
		t.Fatalf("sửa câu phải tạo phiên bản 2/correction: %+v", second)
	}

	// Đảo thứ tự đoạn → phiên bản 3 (nội dung đổi dù chữ y nguyên).
	segs[0], segs[1] = segs[1], segs[0]
	raw, _ = json.Marshal(segs)
	edited.Segments = string(raw)
	third, _ := revisions.RecordRevision(&edited, RevisionSourceDocument)
	if third.Revision != 3 {
		t.Fatalf("đảo đoạn phải tạo phiên bản mới: %+v", third)
	}

	// Chèn thêm đoạn → phiên bản 4.
	segs = append(segs, models.Segment{Text: "Xin cảm ơn các anh chị.", Start: 20, End: 22, Speaker: "Chủ trì"})
	raw, _ = json.Marshal(segs)
	edited.Segments = string(raw)
	fourth, _ := revisions.RecordRevision(&edited, RevisionSourceDocument)
	if fourth.Revision != 4 {
		t.Fatalf("chèn đoạn phải tạo phiên bản mới: %+v", fourth)
	}

	// Xoá một đoạn → phiên bản 5.
	segs = segs[:2]
	raw, _ = json.Marshal(segs)
	edited.Segments = string(raw)
	fifth, _ := revisions.RecordRevision(&edited, RevisionSourceDocument)
	if fifth.Revision != 5 {
		t.Fatalf("xoá đoạn phải tạo phiên bản mới: %+v", fifth)
	}

	// Đổi người nói → phiên bản 6.
	segs[0].Speaker = "Thư ký"
	raw, _ = json.Marshal(segs)
	edited.Segments = string(raw)
	sixth, _ := revisions.RecordRevision(&edited, RevisionSourceCorrection)
	if sixth.Revision != 6 {
		t.Fatalf("đổi người nói phải tạo phiên bản mới: %+v", sixth)
	}

	// Gộp hai đoạn thành một (chunk merge) → phiên bản 7.
	merged := []models.Segment{{Text: segs[0].Text + " " + segs[1].Text, Start: segs[0].Start, End: segs[1].End, Speaker: segs[0].Speaker}}
	raw, _ = json.Marshal(merged)
	edited.Segments = string(raw)
	seventh, _ := revisions.RecordRevision(&edited, RevisionSourceDocument)
	if seventh.Revision != 7 {
		t.Fatalf("gộp đoạn phải tạo phiên bản mới: %+v", seventh)
	}

	if numbers, _ := revisions.SortedRevisionsForTest(101); len(numbers) != 7 {
		t.Fatalf("phải có 7 phiên bản, nhận %v", numbers)
	}
}

func TestTranscriptRevision_HooksRecordSourceOfChange(t *testing.T) {
	db, meetings := setupW08(t)
	meeting := models.Meeting{UserID: 1, Title: "Họp W08"}
	if err := db.Create(&meeting).Error; err != nil {
		t.Fatalf("tạo cuộc họp: %v", err)
	}
	transcript := createTranscriptRow(t, db, meeting.ID, segFixture(), "nội dung gốc")
	revisions := NewTranscriptRevisionService(db)
	baseline, err := revisions.RecordRevision(transcript, RevisionSourceASR)
	if err != nil {
		t.Fatalf("phiên bản gốc: %v", err)
	}

	// Sửa một đoạn qua service → hook phải ghi phiên bản nguồn "correction".
	if err := meetings.UpdateSegment(transcript.ID, 0, "Ngân sách quý bốn là sáu trăm triệu đồng."); err != nil {
		t.Fatalf("sửa đoạn: %v", err)
	}
	latest, err := revisions.LatestRevision(meeting.ID)
	if err != nil {
		t.Fatalf("đọc phiên bản: %v", err)
	}
	if latest.Revision != baseline.Revision+1 || latest.Source != RevisionSourceCorrection {
		t.Fatalf("sửa đoạn phải tạo phiên bản correction kế tiếp: %+v", latest)
	}

	// Sửa tài liệu → hook nguồn "document".
	if err := meetings.UpdateTranscriptDocument(transcript.ID, "văn bản đã sửa tay", "<p>văn bản đã sửa tay</p>"); err != nil {
		t.Fatalf("sửa tài liệu: %v", err)
	}
	doc, err := revisions.LatestRevision(meeting.ID)
	if err != nil || doc.Source != RevisionSourceDocument {
		t.Fatalf("sửa tài liệu phải tạo phiên bản document: %+v (%v)", doc, err)
	}
}

func TestSaveAISummary_VerifiesCitationsAndMarksStale(t *testing.T) {
	db, meetings := setupW08(t)
	meeting := models.Meeting{UserID: 1, Title: "Họp biên bản"}
	if err := db.Create(&meeting).Error; err != nil {
		t.Fatalf("tạo cuộc họp: %v", err)
	}
	transcript := createTranscriptRow(t, db, meeting.ID, segFixture(), "nội dung gốc")

	summary := &MeetingAISummary{
		Overview: "Ngân sách quý bốn đã được chốt.",
		Citations: []SummaryCitation{
			{Claim: "Ngân sách quý bốn", SegmentIndex: 0, Quote: "Ngân sách dự kiến cho quý bốn là năm trăm triệu đồng"},
			{Claim: "Bịa", SegmentIndex: 1, Quote: "Hội đồng đã phê duyệt ngân sách tám trăm triệu đồng"},
		},
	}
	saved, err := meetings.SaveAISummary(meeting.ID, 1, "enotebook-local", transcript.Text, summary)
	if err != nil {
		t.Fatalf("lưu biên bản: %v", err)
	}
	if saved.TranscriptRevision != 1 {
		t.Fatalf("biên bản phải ghi lại phiên bản transcript đã đọc (1), nhận %d", saved.TranscriptRevision)
	}
	if saved.RejectedCitations != 1 {
		t.Fatalf("phải từ chối đúng 1 trích dẫn bịa, nhận %d", saved.RejectedCitations)
	}
	if saved.ReviewStatus != ReviewStatusUnverified {
		t.Fatalf("biên bản mới phải là unverified (job xong ≠ đã duyệt), nhận %q", saved.ReviewStatus)
	}
	var cites []SummaryCitation
	if err := json.Unmarshal([]byte(saved.CitationsJSON), &cites); err != nil {
		t.Fatalf("đọc citations: %v", err)
	}
	if len(cites) != 1 || !cites[0].Verified || cites[0].Corrected {
		t.Fatalf("chỉ giữ trích dẫn thật và đánh dấu đã kiểm chứng: %+v", cites)
	}
	if cites[0].Start != 5 || cites[0].End != 12 {
		t.Fatalf("trích dẫn phải có mốc thời gian để nhảy tới audio: %+v", cites[0])
	}

	// Sửa transcript trong lúc biên bản đã lưu → biên bản trở thành cũ, nhưng
	// bản ghi lịch sử của nó không đổi.
	revisions := NewTranscriptRevisionService(db)
	if err := meetings.UpdateSegment(transcript.ID, 1, "Chúng tôi sẽ hoàn thành báo cáo trước ngày mười lăm tháng mười hai."); err != nil {
		t.Fatalf("sửa đoạn: %v", err)
	}
	status, err := revisions.AISummaryStatus(meeting.ID)
	if err != nil || status == nil {
		t.Fatalf("đọc trạng thái: %v", err)
	}
	if !status.Stale || status.CurrentRevision != 2 || status.SummaryRevision != 1 {
		t.Fatalf("biên bản phải bị coi là cũ sau khi transcript đổi: %+v", status)
	}
	var reloaded models.MeetingAISummary
	db.First(&reloaded, saved.ID)
	if reloaded.TranscriptRevision != 1 {
		t.Fatalf("số phiên bản đã lưu không được sửa theo: %d", reloaded.TranscriptRevision)
	}
}

func TestSaveAISummary_KeepsVerifiedOnlyForSameRevision(t *testing.T) {
	db, meetings := setupW08(t)
	meeting := models.Meeting{UserID: 1, Title: "Họp duyệt"}
	if err := db.Create(&meeting).Error; err != nil {
		t.Fatalf("tạo cuộc họp: %v", err)
	}
	transcript := createTranscriptRow(t, db, meeting.ID, segFixture(), "nội dung gốc")
	summary := &MeetingAISummary{Overview: "Nội dung", Citations: []SummaryCitation{
		{Claim: "Ngân sách", SegmentIndex: 0, Quote: "Ngân sách dự kiến cho quý bốn là năm trăm triệu đồng"},
	}}
	saved, err := meetings.SaveAISummary(meeting.ID, 1, "m", transcript.Text, summary)
	if err != nil {
		t.Fatalf("lưu: %v", err)
	}
	if err := db.Model(&models.MeetingAISummary{}).Where("id = ?", saved.ID).Update("review_status", ReviewStatusVerified).Error; err != nil {
		t.Fatalf("đánh dấu đã duyệt: %v", err)
	}

	// Cùng phiên bản transcript: giữ nguyên "đã duyệt".
	again, err := meetings.SaveAISummary(meeting.ID, 1, "m", transcript.Text, summary)
	if err != nil {
		t.Fatalf("lưu lại: %v", err)
	}
	if again.ReviewStatus != ReviewStatusVerified {
		t.Fatalf("cùng phiên bản thì không được hạ trạng thái duyệt: %q", again.ReviewStatus)
	}

	// Transcript đổi → phải duyệt lại.
	if err := meetings.UpdateSegment(transcript.ID, 0, "Ngân sách quý bốn là bảy trăm triệu đồng."); err != nil {
		t.Fatalf("sửa đoạn: %v", err)
	}
	afterEdit, err := meetings.SaveAISummary(meeting.ID, 1, "m", transcript.Text, summary)
	if err != nil {
		t.Fatalf("lưu sau khi sửa: %v", err)
	}
	if afterEdit.ReviewStatus != ReviewStatusUnverified {
		t.Fatalf("nội dung đổi thì phải duyệt lại (unverified), nhận %q", afterEdit.ReviewStatus)
	}
	if afterEdit.TranscriptRevision != 2 {
		t.Fatalf("biên bản phải trỏ tới phiên bản mới: %d", afterEdit.TranscriptRevision)
	}
}

func TestAISummaryStatus_NoneWhenNoSummary(t *testing.T) {
	db, _ := setupW08(t)
	status, err := NewTranscriptRevisionService(db).AISummaryStatus(999)
	if err != nil {
		t.Fatalf("lỗi ngoài dự kiến: %v", err)
	}
	if status != nil {
		t.Fatalf("chưa có biên bản thì trả nil: %+v", status)
	}
	_ = context.Background()
}
