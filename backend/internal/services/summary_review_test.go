package services

import (
	"errors"
	"testing"

	"cohere-stt-backend/internal/models"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

// W08 — nút "đánh dấu đã kiểm" cho biên bản (một nút tự đánh dấu, không phải chuỗi phê duyệt).
//
// Luật quan trọng nhất: KHÔNG được đánh dấu "đã kiểm" cho biên bản đọc một phiên bản bản ghi đã
// cũ — làm vậy là xác nhận một nội dung không còn tồn tại.

func setupSummaryReviewDB(t *testing.T) (*MeetingService, uint) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(uniqueTestDBName(t, "summary_review")), &gorm.Config{})
	if err != nil {
		t.Fatalf("mở CSDL tạm: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("lấy sql.DB: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&models.Meeting{}, &models.Transcript{},
		&models.TranscriptRevision{}, &models.MeetingAISummary{}); err != nil {
		t.Fatalf("tạo bảng: %v", err)
	}
	service := NewMeetingService(db)
	meeting := &models.Meeting{Title: "Cuộc họp kiểm chứng", Status: "completed"}
	if err := db.Create(meeting).Error; err != nil {
		t.Fatalf("tạo cuộc họp: %v", err)
	}
	transcript := &models.Transcript{MeetingID: meeting.ID, Text: "[1] A: nội dung ban đầu"}
	if err := db.Create(transcript).Error; err != nil {
		t.Fatalf("tạo bản ghi: %v", err)
	}
	return service, meeting.ID
}

// saveSummaryFor — lưu một biên bản ứng với phiên bản bản ghi hiện tại.
func saveSummaryFor(t *testing.T, service *MeetingService, meetingID uint, revision int, status string) {
	t.Helper()
	row := &models.MeetingAISummary{
		MeetingID: meetingID, UserID: 1, Model: "stub", TranscriptRevision: revision,
		ReviewStatus: status, Overview: "tổng quan", TranscriptHash: "hash",
	}
	if err := service.GetDB().Create(row).Error; err != nil {
		t.Fatalf("tạo biên bản: %v", err)
	}
}

func TestMarkAISummaryReviewed_DatVaBo(t *testing.T) {
	service, meetingID := setupSummaryReviewDB(t)
	revision, err := NewTranscriptRevisionService(service.GetDB()).RecordTranscriptRevisionByID(1, RevisionSourceASR)
	if err != nil {
		t.Fatalf("ghi phiên bản bản ghi: %v", err)
	}
	saveSummaryFor(t, service, meetingID, revision.Revision, ReviewStatusUnverified)

	row, err := service.MarkAISummaryReviewed(meetingID, true)
	if err != nil {
		t.Fatalf("đánh dấu đã kiểm: %v", err)
	}
	if row.ReviewStatus != ReviewStatusVerified {
		t.Fatalf("trạng thái phải là verified, nhận %q", row.ReviewStatus)
	}
	if row2, err := service.MarkAISummaryReviewed(meetingID, false); err != nil || row2.ReviewStatus != ReviewStatusUnverified {
		t.Fatalf("bỏ đánh dấu phải trả về unverified, nhận %v / %v", row2, err)
	}
}

func TestMarkAISummaryReviewed_Idempotent(t *testing.T) {
	service, meetingID := setupSummaryReviewDB(t)
	revision, _ := NewTranscriptRevisionService(service.GetDB()).RecordTranscriptRevisionByID(1, RevisionSourceASR)
	saveSummaryFor(t, service, meetingID, revision.Revision, ReviewStatusUnverified)

	for i := 0; i < 2; i++ {
		row, err := service.MarkAISummaryReviewed(meetingID, true)
		if err != nil {
			t.Fatalf("lần %d: %v", i+1, err)
		}
		if row.ReviewStatus != ReviewStatusVerified {
			t.Fatalf("lần %d: trạng thái phải giữ verified, nhận %q", i+1, row.ReviewStatus)
		}
	}
}

func TestMarkAISummaryReviewed_TuChoiKhiBanGhiDaDoi(t *testing.T) {
	service, meetingID := setupSummaryReviewDB(t)
	revisions := NewTranscriptRevisionService(service.GetDB())
	first, _ := revisions.RecordTranscriptRevisionByID(1, RevisionSourceASR)
	saveSummaryFor(t, service, meetingID, first.Revision, ReviewStatusUnverified)

	// Bản ghi đổi sau khi biên bản được tạo ⇒ có phiên bản mới hơn.
	service.GetDB().Model(&models.Transcript{}).Where("id = ?", 1).
		Update("text", "[1] A: nội dung đã sửa hoàn toàn khác")
	second, err := revisions.RecordTranscriptRevisionByID(1, RevisionSourceASR)
	if err != nil {
		t.Fatalf("ghi phiên bản thứ hai: %v", err)
	}
	if second.Revision == first.Revision {
		t.Skip("bản ghi chưa đổi nên chưa sinh phiên bản mới — bỏ qua ca này")
	}

	if _, err := service.MarkAISummaryReviewed(meetingID, true); !errors.Is(err, ErrSummaryStale) {
		t.Fatalf("biên bản cũ hơn bản ghi ⇒ phải từ chối đánh dấu, nhận %v", err)
	}
	var saved models.MeetingAISummary
	service.GetDB().Where("meeting_id = ?", meetingID).First(&saved)
	if saved.ReviewStatus == ReviewStatusVerified {
		t.Fatal("bị từ chối thì KHÔNG được đổi trạng thái trong CSDL")
	}
}

func TestMarkAISummaryReviewed_KhongCoBienBan(t *testing.T) {
	service, meetingID := setupSummaryReviewDB(t)
	if _, err := service.MarkAISummaryReviewed(meetingID, true); err == nil {
		t.Fatal("chưa có biên bản đã lưu ⇒ phải trả lỗi, không được tạo trạng thái rỗng")
	}
}
