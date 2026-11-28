package services

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cohere-stt-backend/internal/database"
	"cohere-stt-backend/internal/models"
	"gorm.io/gorm"
)

// W03 — vòng đời xoá cuộc họp.
//
// Bản gốc (ffefd64) chỉ xoá Meeting/Transcript/Correction/Speaker/Summary/File,
// bỏ lại note, action item, attendee, turn record, secretary insight → orphan
// (finding DATA-01). Test dưới đây phải FAIL trên bản gốc và PASS sau khi sửa.

func setupDeleteLifecycleDB(t *testing.T) *gorm.DB {
	t.Helper()
	db := setupMeetingTestDB(t)
	if err := database.EnsureTranscriptFTS(db); err != nil {
		t.Fatalf("ensure transcript fts: %v", err)
	}
	return db
}

type deleteFixture struct {
	db        *gorm.DB
	svc       *MeetingService
	user      models.User
	meetingID uint
	filePath  string
	profileID uint
}

// Bơm đủ mọi loại dữ liệu con cho một cuộc họp.
func seedMeetingWithChildren(t *testing.T, db *gorm.DB, suffix string) deleteFixture {
	t.Helper()
	user := models.User{Username: "w03-owner-" + suffix, Role: "member", OrgID: 1}
	if err := db.Create(&user).Error; err != nil {
		t.Fatalf("tạo user: %v", err)
	}
	meeting := models.Meeting{UserID: user.ID, Title: "w03 " + suffix, Status: "completed", StartTime: time.Now()}
	if err := db.Create(&meeting).Error; err != nil {
		t.Fatalf("tạo meeting: %v", err)
	}

	transcript := models.Transcript{MeetingID: meeting.ID, Text: "nội dung bí mật của cuộc họp " + suffix}
	if err := db.Create(&transcript).Error; err != nil {
		t.Fatalf("tạo transcript: %v", err)
	}
	if err := db.Create(&models.Correction{TranscriptID: transcript.ID, OriginalText: "gốc", CorrectedText: "sửa lại"}).Error; err != nil {
		t.Fatalf("tạo correction: %v", err)
	}

	dir := t.TempDir()
	filePath := filepath.Join(dir, "audio-"+suffix+".wav")
	if err := os.WriteFile(filePath, []byte("audio"), 0o600); err != nil {
		t.Fatalf("ghi file audio: %v", err)
	}

	profile := models.SpeakerProfile{OrgID: 1, CreatedBy: user.ID, DisplayName: "Người nói dùng chung " + suffix}
	if err := db.Create(&profile).Error; err != nil {
		t.Fatalf("tạo speaker profile: %v", err)
	}

	rows := []any{
		&models.Speaker{MeetingID: meeting.ID, Label: "SPEAKER_00", Name: "A"},
		&models.SpeakerEmbedding{ProfileID: profile.ID, OrgID: 1, SourceMeetingID: meeting.ID, VectorJSON: "0.1,0.2", Dimensions: 2},
		&models.MeetingAISummary{MeetingID: meeting.ID, UserID: user.ID, Overview: "tóm tắt"},
		&models.File{MeetingID: meeting.ID, Path: filePath, Filename: "audio.wav"},
		&models.MeetingNote{MeetingID: meeting.ID, UserID: user.ID, Content: "ghi chú"},
		&models.ActionItem{MeetingID: meeting.ID, UserID: user.ID, Text: "làm việc A", Done: true},
		&models.MeetingAttendee{MeetingID: meeting.ID, DisplayName: "Khách mời"},
		&models.TurnRecord{MeetingID: meeting.ID, AttendeeName: "A", TextSnapshot: "xin chào"},
		&models.SecretaryInsight{MeetingID: meeting.ID, Kind: "risk", Text: "rủi ro tiến độ"},
	}
	for _, row := range rows {
		if err := db.Create(row).Error; err != nil {
			t.Fatalf("tạo %T: %v", row, err)
		}
	}

	return deleteFixture{
		db: db, svc: NewMeetingServiceWithStorage(db, dir), user: user,
		meetingID: meeting.ID, filePath: filePath, profileID: profile.ID,
	}
}

// countMeetingRows đếm số dòng còn lại của một bảng theo meeting_id.
func countMeetingRows(t *testing.T, db *gorm.DB, model any, meetingID uint) int64 {
	t.Helper()
	var n int64
	if err := db.Model(model).Where("meeting_id = ?", meetingID).Count(&n).Error; err != nil {
		t.Fatalf("đếm %T: %v", model, err)
	}
	return n
}

func TestDeleteMeeting_RemovesEveryChildRow(t *testing.T) {
	f := seedMeetingWithChildren(t, setupDeleteLifecycleDB(t), "all")

	if err := f.svc.DeleteMeeting(f.meetingID); err != nil {
		t.Fatalf("DeleteMeeting: %v", err)
	}

	children := []struct {
		name  string
		model any
	}{
		{"transcript", &models.Transcript{}},
		{"speaker", &models.Speaker{}},
		{"meeting_ai_summary", &models.MeetingAISummary{}},
		{"file", &models.File{}},
		{"meeting_note", &models.MeetingNote{}},
		{"action_item", &models.ActionItem{}},
		{"meeting_attendee", &models.MeetingAttendee{}},
		{"turn_record", &models.TurnRecord{}},
		{"secretary_insight", &models.SecretaryInsight{}},
	}
	for _, child := range children {
		if n := countMeetingRows(t, f.db, child.model, f.meetingID); n != 0 {
			t.Errorf("còn %d dòng orphan ở bảng %s sau khi xoá cuộc họp", n, child.name)
		}
	}

	var meetingCount int64
	f.db.Model(&models.Meeting{}).Where("id = ?", f.meetingID).Count(&meetingCount)
	if meetingCount != 0 {
		t.Errorf("cuộc họp vẫn còn trong bảng meetings")
	}

	var ftsCount int64
	if err := f.db.Table("transcripts_fts").Where("meeting_id = ?", f.meetingID).Count(&ftsCount).Error; err != nil {
		t.Fatalf("đếm transcripts_fts: %v", err)
	}
	if ftsCount != 0 {
		t.Errorf("còn %d dòng trong transcripts_fts (chỉ mục tìm kiếm chưa được dọn)", ftsCount)
	}
}

func TestDeleteMeeting_KeepsSharedSpeakerMemory(t *testing.T) {
	f := seedMeetingWithChildren(t, setupDeleteLifecycleDB(t), "shared")

	if err := f.svc.DeleteMeeting(f.meetingID); err != nil {
		t.Fatalf("DeleteMeeting: %v", err)
	}

	// Hồ sơ giọng nói là dữ liệu dùng chung giữa các cuộc họp: xoá một cuộc họp
	// không được làm mất danh bạ người nói.
	var profileCount int64
	f.db.Model(&models.SpeakerProfile{}).Where("id = ?", f.profileID).Count(&profileCount)
	if profileCount != 1 {
		t.Errorf("hồ sơ người nói dùng chung bị xoá (còn %d dòng)", profileCount)
	}
	var embeddingCount int64
	f.db.Model(&models.SpeakerEmbedding{}).Where("profile_id = ?", f.profileID).Count(&embeddingCount)
	if embeddingCount != 1 {
		t.Errorf("embedding giọng nói bị xoá (còn %d dòng)", embeddingCount)
	}
}

func TestBulkDeleteScoped_RefusedBatchLeavesNoTrace(t *testing.T) {
	db := setupDeleteLifecycleDB(t)
	own := seedMeetingWithChildren(t, db, "bulkown")
	foreign := seedMeetingWithChildren(t, db, "bulkforeign")

	if _, err := own.svc.BulkDeleteMeetingsScoped([]uint{own.meetingID, foreign.meetingID},
		own.user.ID, 1, "member"); err == nil {
		t.Fatal("batch trộn phải bị từ chối")
	}

	if n := countMeetingRows(t, db, &models.MeetingNote{}, own.meetingID); n != 1 {
		t.Errorf("batch bị từ chối nhưng ghi chú của cuộc họp hợp lệ đã bị xoá (còn %d)", n)
	}
	if _, err := os.Stat(own.filePath); err != nil {
		t.Errorf("batch bị từ chối nhưng file của cuộc họp hợp lệ đã bị xoá: %v", err)
	}
	var queued int64
	db.Model(&models.CleanupTask{}).
		Where("meeting_id IN ?", []uint{own.meetingID, foreign.meetingID}).
		Count(&queued)
	if queued != 0 {
		t.Errorf("batch bị từ chối vẫn tạo %d công việc dọn file", queued)
	}
}

func TestDeleteMeeting_CleansFilesThroughQueue(t *testing.T) {
	db := setupDeleteLifecycleDB(t)
	f := seedMeetingWithChildren(t, db, "queue")

	if err := f.svc.DeleteMeeting(f.meetingID); err != nil {
		t.Fatalf("DeleteMeeting: %v", err)
	}

	if _, err := os.Stat(f.filePath); !os.IsNotExist(err) {
		t.Errorf("file phải bị xoá qua hàng đợi, stat err = %v", err)
	}
	var task models.CleanupTask
	if err := db.Where("meeting_id = ?", f.meetingID).First(&task).Error; err != nil {
		t.Fatalf("không thấy công việc dọn file: %v", err)
	}
	if task.CompletedAt == nil {
		t.Errorf("công việc dọn file phải được đánh dấu hoàn thành, last_error=%q", task.LastError)
	}
	if task.LastError != "" {
		t.Errorf("không được có lỗi khi xoá file thành công: %q", task.LastError)
	}
}

func TestCleanupQueue_TolerantWhenFileAlreadyMissing(t *testing.T) {
	db := setupDeleteLifecycleDB(t)
	f := seedMeetingWithChildren(t, db, "missing")

	// File biến mất trước khi hàng đợi chạy: đây là trạng thái bình thường
	// (xoá tay, dọn dẹp trước đó), không phải lỗi.
	if err := os.Remove(f.filePath); err != nil {
		t.Fatalf("xoá file trước: %v", err)
	}
	if err := f.svc.DeleteMeeting(f.meetingID); err != nil {
		t.Fatalf("DeleteMeeting không được lỗi khi file đã mất: %v", err)
	}

	var task models.CleanupTask
	if err := db.Where("meeting_id = ?", f.meetingID).First(&task).Error; err != nil {
		t.Fatalf("không thấy công việc dọn file: %v", err)
	}
	if task.CompletedAt == nil {
		t.Errorf("file đã mất phải được coi là xong, last_error=%q", task.LastError)
	}
}

func TestCleanupQueue_RefusesPathOutsideStorageRoot(t *testing.T) {
	db := setupDeleteLifecycleDB(t)
	f := seedMeetingWithChildren(t, db, "escape")

	// Dòng File trỏ ra ngoài gốc lưu trữ (DB bị sửa tay, dữ liệu cũ): hàng đợi
	// phải từ chối, tuyệt đối không xoá file nằm ngoài phạm vi.
	outsideDir := t.TempDir()
	outsideFile := filepath.Join(outsideDir, "quan-trong.txt")
	if err := os.WriteFile(outsideFile, []byte("dữ liệu khác"), 0o600); err != nil {
		t.Fatalf("ghi file ngoài gốc: %v", err)
	}
	if err := db.Create(&models.File{MeetingID: f.meetingID, Path: outsideFile, Filename: "quan-trong.txt"}).Error; err != nil {
		t.Fatalf("tạo File ngoài gốc: %v", err)
	}

	if err := f.svc.DeleteMeeting(f.meetingID); err != nil {
		t.Fatalf("DeleteMeeting: %v", err)
	}

	if _, err := os.Stat(outsideFile); err != nil {
		t.Errorf("file NGOÀI gốc lưu trữ đã bị xoá: %v", err)
	}
	var task models.CleanupTask
	if err := db.Where("meeting_id = ? AND path = ?", f.meetingID, outsideFile).First(&task).Error; err != nil {
		t.Fatalf("không thấy công việc bị từ chối: %v", err)
	}
	if task.CompletedAt != nil {
		t.Errorf("công việc bị từ chối không được đánh dấu hoàn thành")
	}
	if task.Attempts == 0 {
		t.Errorf("phải ghi nhận số lần thử")
	}
	if !strings.Contains(task.LastError, "ngoài gốc lưu trữ") {
		t.Errorf("last_error phải nói rõ lý do từ chối, nhận được %q", task.LastError)
	}
}

func TestProcessCleanupTasks_RetriesWithBackoff(t *testing.T) {
	db := setupDeleteLifecycleDB(t)
	f := seedMeetingWithChildren(t, db, "backoff")

	outsideDir := t.TempDir()
	outsideFile := filepath.Join(outsideDir, "khong-xoa-duoc.txt")
	if err := os.WriteFile(outsideFile, []byte("x"), 0o600); err != nil {
		t.Fatalf("ghi file ngoài gốc: %v", err)
	}
	if err := db.Create(&models.CleanupTask{Kind: "file", Path: outsideFile, MeetingID: f.meetingID,
		NextRunAt: time.Now().Add(-time.Minute)}).Error; err != nil {
		t.Fatalf("tạo công việc: %v", err)
	}

	processed, completed, err := f.svc.ProcessCleanupTasks(10)
	if err != nil {
		t.Fatalf("ProcessCleanupTasks: %v", err)
	}
	if processed != 1 || completed != 0 {
		t.Fatalf("mong đợi processed=1 completed=0, nhận %d/%d", processed, completed)
	}
	var task models.CleanupTask
	db.Where("path = ?", outsideFile).First(&task)
	if task.Attempts != 1 {
		t.Errorf("Attempts phải là 1, nhận %d", task.Attempts)
	}
	if !task.NextRunAt.After(time.Now()) {
		t.Errorf("lần thử tiếp theo phải được đẩy về tương lai, nhận %v", task.NextRunAt)
	}

	// Gọi lại ngay: chưa đến hạn nên không xử lý lại (không spam thử liên tục).
	processed, _, err = f.svc.ProcessCleanupTasks(10)
	if err != nil {
		t.Fatalf("ProcessCleanupTasks lần 2: %v", err)
	}
	if processed != 0 {
		t.Errorf("công việc chưa đến hạn không được xử lý lại, nhận processed=%d", processed)
	}
}

func TestPurgeCompletedCleanupTasks(t *testing.T) {
	db := setupDeleteLifecycleDB(t)
	f := seedMeetingWithChildren(t, db, "purge")

	old := time.Now().Add(-10 * 24 * time.Hour)
	done := time.Now().Add(-9 * 24 * time.Hour)
	if err := db.Create(&models.CleanupTask{Kind: "file", Path: "/tmp/cu.txt", CompletedAt: &done,
		NextRunAt: old}).Error; err != nil {
		t.Fatalf("tạo công việc cũ: %v", err)
	}
	fresh := time.Now()
	if err := db.Create(&models.CleanupTask{Kind: "file", Path: "/tmp/moi.txt", CompletedAt: &fresh,
		NextRunAt: time.Now()}).Error; err != nil {
		t.Fatalf("tạo công việc mới: %v", err)
	}

	removed, err := f.svc.PurgeCompletedCleanupTasks(7 * 24 * time.Hour)
	if err != nil {
		t.Fatalf("PurgeCompletedCleanupTasks: %v", err)
	}
	if removed != 1 {
		t.Errorf("mong đợi xoá 1 dòng đã xong quá hạn, nhận %d", removed)
	}
	var remaining int64
	db.Model(&models.CleanupTask{}).Where("path = ?", "/tmp/moi.txt").Count(&remaining)
	if remaining != 1 {
		t.Errorf("dòng còn hạn không được xoá")
	}
}
