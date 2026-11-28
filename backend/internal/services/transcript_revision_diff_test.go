package services

import (
	"fmt"
	"strings"
	"testing"

	"cohere-stt-backend/internal/models"
	"gorm.io/gorm"
)

// W08 — lịch sử và so sánh phiên bản bản ghi.
//
// Gate: ảnh chụp phải đúng tại thời điểm ghi phiên bản; thiếu ảnh chụp thì NÓI
// THẲNG là thiếu, tuyệt đối không dựng diff từ nội dung hiện tại; thay đổi lớn quá
// ngưỡng thì phải báo là "thay cả khối", không giả vờ so được từng dòng.

func insertRevision(t *testing.T, db *gorm.DB, meetingID uint, number int, source, snapshot string, truncated bool) {
	t.Helper()
	row := &models.TranscriptRevision{
		MeetingID:         meetingID,
		Revision:          number,
		Source:            source,
		SegmentsHash:      fmt.Sprintf("hash-%d-%d", meetingID, number),
		SnapshotText:      snapshot,
		SnapshotTruncated: truncated,
	}
	if err := db.Create(row).Error; err != nil {
		t.Fatalf("tạo phiên bản: %v", err)
	}
}

func TestW08Snapshot_RecordedAtRevisionTime(t *testing.T) {
	db, _ := setupW08(t)
	// Văn bản đọc được trùng với phần dựng từ đoạn ⇒ ảnh chụp chỉ có phần đoạn (gọn).
	plain := "Ngân sách dự kiến cho quý bốn là năm trăm triệu đồng.\n" +
		"Chúng tôi sẽ hoàn thành báo cáo trước ngày ba mươi tháng mười hai."
	transcript := createTranscriptRow(t, db, 501, segFixture(), plain)

	revision, err := NewTranscriptRevisionService(db).RecordRevision(transcript, RevisionSourceASR)
	if err != nil {
		t.Fatalf("ghi phiên bản: %v", err)
	}
	if revision == nil {
		t.Fatal("phải có phiên bản")
	}
	want := "Kế toán: Ngân sách dự kiến cho quý bốn là năm trăm triệu đồng.\n" +
		"Kế toán: Chúng tôi sẽ hoàn thành báo cáo trước ngày ba mươi tháng mười hai."
	if revision.SnapshotText != want {
		t.Fatalf("ảnh chụp sai.\nmuốn: %q\nnhận: %q", want, revision.SnapshotText)
	}
	if revision.SnapshotTruncated {
		t.Fatal("ảnh chụp ngắn không được đánh dấu là bị cắt")
	}
}

// Bài học từ phép kiểm sống: sửa nội dung bằng đường tài liệu (SaveTranscriptDocument)
// đổi transcript.Text mà KHÔNG đổi segments — ảnh chụp chỉ lấy đoạn thì diff báo "không đổi"
// trong khi nội dung đã đổi. Test này chặn đúng lỗi đó.
func TestW08Snapshot_DocumentEditIsVisibleInDiff(t *testing.T) {
	db, _ := setupW08(t)
	plain := "Ngân sách dự kiến cho quý bốn là năm trăm triệu đồng.\n" +
		"Chúng tôi sẽ hoàn thành báo cáo trước ngày ba mươi tháng mười hai."
	transcript := createTranscriptRow(t, db, 503, segFixture(), plain)
	service := NewTranscriptRevisionService(db)
	if _, err := service.RecordRevision(transcript, RevisionSourceASR); err != nil {
		t.Fatalf("ghi phiên bản #1: %v", err)
	}

	// Người dùng sửa văn bản tài liệu (đúng đường SaveTranscriptDocument: chỉ đổi Text).
	transcript.Text = plain + "\nCâu thêm khi sửa tài liệu."
	if err := db.Save(transcript).Error; err != nil {
		t.Fatalf("lưu bản ghi: %v", err)
	}
	if _, err := service.RecordRevision(transcript, RevisionSourceDocument); err != nil {
		t.Fatalf("ghi phiên bản #2: %v", err)
	}

	diff, err := service.W08DiffFromTo(503, 1, 2)
	if err != nil {
		t.Fatalf("so sánh: %v", err)
	}
	if diff.MissingFrom || diff.MissingTo {
		t.Fatalf("cả hai phiên bản đều phải có ảnh chụp: %+v", diff)
	}
	if diff.AddedLines == 0 {
		t.Fatalf("sửa văn bản tài liệu PHẢI hiện ra trong diff, nhận +%d -%d",
			diff.AddedLines, diff.RemovedLines)
	}
	found := false
	for _, line := range diff.Lines {
		if line.Type == "add" && strings.Contains(line.Text, "Câu thêm khi sửa tài liệu") {
			found = true
		}
	}
	if !found {
		t.Fatalf("câu được thêm không xuất hiện trong diff: %+v", diff.Lines)
	}
}

func TestW08Snapshot_FallsBackToTranscriptText(t *testing.T) {
	db, _ := setupW08(t)
	transcript := createTranscriptRow(t, db, 502, nil, "dòng một\n\ndòng hai")

	revision, err := NewTranscriptRevisionService(db).RecordRevision(transcript, RevisionSourceDocument)
	if err != nil {
		t.Fatalf("ghi phiên bản: %v", err)
	}
	if revision.SnapshotText != "dòng một\ndòng hai" {
		t.Fatalf("phải lùi về văn bản bản ghi và bỏ dòng rỗng, nhận %q", revision.SnapshotText)
	}
}

func TestW08Snapshot_CappedAndFlagged(t *testing.T) {
	transcript := &models.Transcript{Text: strings.Repeat("a", revisionSnapshotMaxChars+500)}
	snapshot, truncated := buildRevisionSnapshot(transcript)
	if !truncated {
		t.Fatal("vượt trần thì phải đánh dấu là đã cắt")
	}
	if !strings.Contains(snapshot, "bị cắt bớt") {
		t.Fatalf("ảnh chụp bị cắt phải nói rõ, nhận %q", snapshot[len(snapshot)-40:])
	}
	if len([]rune(snapshot)) > revisionSnapshotMaxChars+64 {
		t.Fatalf("cắt không đúng trần: %d ký tự", len([]rune(snapshot)))
	}
}

func TestW08Diff_CountsAndWordHighlight(t *testing.T) {
	db, _ := setupW08(t)
	insertRevision(t, db, 601, 1, RevisionSourceASR, "một\nhai\nba", false)
	insertRevision(t, db, 601, 2, RevisionSourceCorrection, "một\nhai đổi\nba\nbốn", false)

	diff, err := NewTranscriptRevisionService(db).W08DiffFromTo(601, 1, 2)
	if err != nil {
		t.Fatalf("so sánh: %v", err)
	}
	if diff.AddedLines != 2 || diff.RemovedLines != 1 {
		t.Fatalf("đếm dòng sai: +%d -%d (muốn +2 -1)", diff.AddedLines, diff.RemovedLines)
	}
	if diff.MissingFrom || diff.MissingTo || diff.LargeChange || diff.Truncated {
		t.Fatalf("cờ sai: %+v", diff)
	}

	// Dòng bị thay thế: bản xoá giữ nguyên từ cũ, bản thêm tô sáng đúng từ mới.
	var delLine, addLine *DiffLine
	for i := range diff.Lines {
		if diff.Lines[i].Text == "hai" && diff.Lines[i].Type == "del" {
			delLine = &diff.Lines[i]
		}
		if diff.Lines[i].Text == "hai đổi" && diff.Lines[i].Type == "add" {
			addLine = &diff.Lines[i]
		}
	}
	if delLine == nil || addLine == nil {
		t.Fatalf("thiếu cặp dòng thay thế: %+v", diff.Lines)
	}
	highlighted := false
	for _, word := range addLine.Words {
		if word.Type == "add" && strings.Contains(word.Text, "đổi") {
			highlighted = true
		}
	}
	if !highlighted {
		t.Fatalf("từ mới phải được tô sáng ở mức từ: %+v", addLine.Words)
	}
	for _, word := range delLine.Words {
		if word.Type == "add" {
			t.Fatalf("dòng bị xoá không được chứa từ thêm: %+v", delLine.Words)
		}
	}
}

func TestW08Diff_MissingSnapshotIsNeverFabricated(t *testing.T) {
	db, _ := setupW08(t)
	insertRevision(t, db, 602, 1, RevisionSourceASR, "", false)
	insertRevision(t, db, 602, 2, RevisionSourceCorrection, "nội dung hiện tại", false)

	diff, err := NewTranscriptRevisionService(db).W08DiffFromTo(602, 1, 2)
	if err != nil {
		t.Fatalf("so sánh: %v", err)
	}
	if !diff.MissingFrom || diff.MissingTo {
		t.Fatalf("phải báo thiếu ảnh chụp ở phiên bản #1: %+v", diff)
	}
	if len(diff.Lines) != 0 {
		t.Fatalf("thiếu ảnh chụp thì KHÔNG được dựng diff, nhận %d dòng", len(diff.Lines))
	}
	if diff.AddedLines != 0 || diff.RemovedLines != 0 {
		t.Fatalf("không được đếm dòng khi thiếu ảnh chụp: +%d -%d", diff.AddedLines, diff.RemovedLines)
	}
}

func TestW08Diff_UnknownRevisionIsError(t *testing.T) {
	db, _ := setupW08(t)
	insertRevision(t, db, 603, 1, RevisionSourceASR, "một", false)
	if _, err := NewTranscriptRevisionService(db).W08DiffFromTo(603, 1, 99); err == nil {
		t.Fatal("phiên bản không tồn tại phải là lỗi, không phải diff rỗng")
	}
}

func TestW08Diff_TruncatedSnapshotIsFlagged(t *testing.T) {
	db, _ := setupW08(t)
	insertRevision(t, db, 604, 1, RevisionSourceASR, "một\nhai", true)
	insertRevision(t, db, 604, 2, RevisionSourceASR, "một\nhai\nba", false)

	diff, err := NewTranscriptRevisionService(db).W08DiffFromTo(604, 1, 2)
	if err != nil {
		t.Fatalf("so sánh: %v", err)
	}
	if !diff.Truncated {
		t.Fatal("ảnh chụp bị cắt phải được nêu rõ trong kết quả so sánh")
	}
}

func TestW08Diff_HugeCommonPartStillComparesLineByLine(t *testing.T) {
	db, _ := setupW08(t)
	common := make([]string, 3000)
	for i := range common {
		common[i] = fmt.Sprintf("đoạn số %d", i)
	}
	left := strings.Join(common, "\n")
	right := strings.Join(append(append([]string{}, common...), "đoạn mới"), "\n")
	insertRevision(t, db, 605, 1, RevisionSourceASR, left, false)
	insertRevision(t, db, 605, 2, RevisionSourceASR, right, false)

	diff, err := NewTranscriptRevisionService(db).W08DiffFromTo(605, 1, 2)
	if err != nil {
		t.Fatalf("so sánh: %v", err)
	}
	if diff.LargeChange {
		t.Fatal("phần giống nhau rất dài phải được cắt tiền tố/hậu tố rồi so từng dòng, không được lùi về 'thay cả khối'")
	}
	if diff.AddedLines != 1 || diff.RemovedLines != 0 {
		t.Fatalf("muốn +1 -0, nhận +%d -%d", diff.AddedLines, diff.RemovedLines)
	}
}

func TestListRevisions_MarksCurrentAndSnapshot(t *testing.T) {
	db, _ := setupW08(t)
	insertRevision(t, db, 606, 1, RevisionSourceASR, "", false)
	insertRevision(t, db, 606, 2, RevisionSourceCorrection, "nội dung", false)

	revisions, err := NewTranscriptRevisionService(db).ListRevisions(606)
	if err != nil {
		t.Fatalf("liệt kê: %v", err)
	}
	if len(revisions) != 2 || revisions[0].Revision != 2 || !revisions[0].IsCurrent {
		t.Fatalf("phải xếp mới nhất trước: %+v", revisions)
	}
	if revisions[0].HasSnapshot != true || revisions[1].HasSnapshot != false {
		t.Fatalf("cờ ảnh chụp sai: %+v", revisions)
	}
}
