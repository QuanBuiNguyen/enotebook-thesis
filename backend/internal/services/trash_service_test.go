package services

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"cohere-stt-backend/internal/models"
	"gorm.io/gorm"
)

// W12 — thùng rác: xoá mềm/khôi phục/purge có audit, và retention mặc định TẮT.
//
// Gate của W12: khôi phục được, purge có retry (file qua hàng đợi), không ghi đè
// dữ liệu người dùng, tôn trọng phạm vi, và **không tự áp retention** lên dữ liệu cũ.

func setupTrash(t *testing.T) (*gorm.DB, *MeetingService, *models.Meeting, *models.File, string) {
	t.Helper()
	db := setupMeetingTestDB(t)
	if err := db.AutoMigrate(&models.DeletionAudit{},
		&models.Folder{},
		// W12: chia sẻ thư mục (accessibleMeetingsQuery đọc bảng này).
		&models.FolderShare{}, &models.CleanupTask{}, &models.ActionItem{}, &models.Transcript{}, &models.MeetingNote{}, &models.File{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	svc := NewMeetingServiceWithStorage(db, t.TempDir())

	meeting, err := svc.CreateMeeting("họp W12", "", time.Now(), time.Now(), 1)
	if err != nil {
		t.Fatalf("tạo cuộc họp: %v", err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "ghi-am.wav")
	if err := os.WriteFile(path, []byte("synthetic audio"), 0o600); err != nil {
		t.Fatalf("ghi file giả: %v", err)
	}
	file := models.File{Path: path, MeetingID: meeting.ID}
	if err := db.Create(&file).Error; err != nil {
		t.Fatalf("tạo file: %v", err)
	}
	// Dữ liệu con do người dùng tạo — phải sống sót khi vào thùng rác.
	if err := db.Create(&models.ActionItem{MeetingID: meeting.ID, UserID: 1, Text: "việc người dùng tự nhập"}).Error; err != nil {
		t.Fatalf("tạo action item: %v", err)
	}
	if err := db.Create(&models.Transcript{MeetingID: meeting.ID, Text: "nội dung transcript"}).Error; err != nil {
		t.Fatalf("tạo transcript: %v", err)
	}
	return db, svc, meeting, &file, path
}

func auditCount(t *testing.T, db *gorm.DB, meetingID uint, action string) int64 {
	t.Helper()
	var n int64
	db.Model(&models.DeletionAudit{}).Where("meeting_id = ? AND action = ?", meetingID, action).Count(&n)
	return n
}

func TestTrashMeetingsScoped_HidesButKeepsChildrenAndFiles(t *testing.T) {
	db, svc, meeting, _, path := setupTrash(t)

	if n, err := svc.TrashMeetingsScoped([]uint{meeting.ID}, 1, 1, "member", "dọn dẹp"); err != nil || n != 1 {
		t.Fatalf("vào thùng rác: n=%d err=%v", n, err)
	}

	// Ẩn khỏi mọi truy vấn thường.
	if _, err := svc.GetMeeting(meeting.ID); err == nil {
		t.Fatal("cuộc họp trong thùng rác không được xuất hiện ở truy vấn thường")
	}
	var visible int64
	db.Model(&models.Meeting{}).Where("id = ?", meeting.ID).Count(&visible)
	if visible != 0 {
		t.Fatalf("truy vấn thường phải loại cuộc họp đã vào thùng rác, đếm được %d", visible)
	}

	// Hiện trong danh sách thùng rác, kèm lý do.
	trashed, err := svc.ListTrashedMeetings(1, 1, "member")
	if err != nil || len(trashed) != 1 {
		t.Fatalf("danh sách thùng rác: %v (%v)", trashed, err)
	}
	if trashed[0].DeleteReason != "dọn dẹp" || trashed[0].DeletedBy != 1 {
		t.Fatalf("phải ghi lại ai xoá và vì sao: %+v", trashed[0])
	}

	// Dữ liệu con và file PHẢI còn — đó là điều kiện để khôi phục.
	var items int64
	db.Model(&models.ActionItem{}).Where("meeting_id = ?", meeting.ID).Count(&items)
	if items != 1 {
		t.Fatalf("action item của người dùng phải còn, đếm được %d", items)
	}
	var transcripts int64
	db.Model(&models.Transcript{}).Where("meeting_id = ?", meeting.ID).Count(&transcripts)
	if transcripts != 1 {
		t.Fatalf("transcript phải còn để khôi phục, đếm được %d", transcripts)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("file ghi âm không được xoá khi mới vào thùng rác: %v", err)
	}
	var tasks int64
	db.Model(&models.CleanupTask{}).Where("meeting_id = ?", meeting.ID).Count(&tasks)
	if tasks != 0 {
		t.Fatalf("vào thùng rác không được đưa file vào hàng đợi xoá, thấy %d công việc", tasks)
	}
	if n := auditCount(t, db, meeting.ID, DeletionActionTrash); n != 1 {
		t.Fatalf("phải có 1 dòng audit trash, thấy %d", n)
	}
}

func TestRestoreMeetingsScoped_BringsBackEverything(t *testing.T) {
	db, svc, meeting, _, _ := setupTrash(t)
	if _, err := svc.TrashMeetingsScoped([]uint{meeting.ID}, 1, 1, "member", ""); err != nil {
		t.Fatalf("vào thùng rác: %v", err)
	}

	if n, err := svc.RestoreMeetingsScoped([]uint{meeting.ID}, 1, 1, "member"); err != nil || n != 1 {
		t.Fatalf("khôi phục: n=%d err=%v", n, err)
	}
	got, err := svc.GetMeeting(meeting.ID)
	if err != nil {
		t.Fatalf("cuộc họp phải hiện lại: %v", err)
	}
	if got.DeletedBy != 0 || got.DeleteReason != "" || !got.DeletedAt.Time.IsZero() {
		t.Fatalf("khôi phục phải xoá dấu vết thùng rác: %+v", got)
	}
	var items int64
	db.Model(&models.ActionItem{}).Where("meeting_id = ?", meeting.ID).Count(&items)
	if items != 1 {
		t.Fatalf("dữ liệu con phải còn nguyên sau khôi phục, đếm được %d", items)
	}
	if n := auditCount(t, db, meeting.ID, DeletionActionRestore); n != 1 {
		t.Fatalf("phải có 1 dòng audit restore, thấy %d", n)
	}
	// Fixture dùng chung một DB in-memory cho cả package, nên khẳng định theo
	// ĐÚNG cuộc họp này, không theo tổng số của thùng rác.
	for _, trashed := range mustTrash(t, svc, 1) {
		if trashed.ID == meeting.ID {
			t.Fatal("cuộc họp đã khôi phục không được còn trong thùng rác")
		}
	}
}

func TestRestoreMeetingsScoped_RejectsMeetingNotInTrash(t *testing.T) {
	_, svc, meeting, _, _ := setupTrash(t)
	if _, err := svc.RestoreMeetingsScoped([]uint{meeting.ID}, 1, 1, "member"); err == nil {
		t.Fatal("khôi phục cuộc họp không nằm trong thùng rác phải bị từ chối")
	}
}

func TestTrashMeetingsScoped_ScopeIsEnforcedForWholeBatch(t *testing.T) {
	db, svc, meeting, _, _ := setupTrash(t)
	// Người dùng khác (id 2) không được đụng vào cuộc họp của người dùng 1.
	if _, err := svc.TrashMeetingsScoped([]uint{meeting.ID}, 2, 9, "member", ""); err == nil {
		t.Fatal("member khác không được xoá cuộc họp của người khác")
	}
	if _, err := svc.GetMeeting(meeting.ID); err != nil {
		t.Fatalf("cuộc họp phải còn nguyên: %v", err)
	}
	if n := auditCount(t, db, meeting.ID, DeletionActionTrash); n != 0 {
		t.Fatalf("không được ghi audit khi bị từ chối, thấy %d", n)
	}
	// Batch trộn: một ID ngoài phạm vi thì không ID nào bị đụng.
	other, err := svc.CreateMeeting("họp khác", "", time.Now(), time.Now(), 1)
	if err != nil {
		t.Fatalf("tạo cuộc họp khác: %v", err)
	}
	if _, err := svc.TrashMeetingsScoped([]uint{other.ID, meeting.ID}, 2, 9, "member", ""); err == nil {
		t.Fatal("batch có ID ngoài phạm vi phải bị từ chối toàn bộ")
	}
	if _, err := svc.GetMeeting(other.ID); err != nil {
		t.Fatalf("batch bị từ chối thì không được xoá phần nào: %v", err)
	}
}

func TestPurgeMeetingsScoped_DeletesChildrenAndQueuesFiles(t *testing.T) {
	db, svc, meeting, _, path := setupTrash(t)
	if _, err := svc.TrashMeetingsScoped([]uint{meeting.ID}, 1, 1, "member", ""); err != nil {
		t.Fatalf("vào thùng rác: %v", err)
	}

	if n, err := svc.PurgeMeetingsScoped([]uint{meeting.ID}, 1, 1, "member", "dọn vĩnh viễn"); err != nil || n != 1 {
		t.Fatalf("purge: n=%d err=%v", n, err)
	}

	var meetings int64
	db.Unscoped().Model(&models.Meeting{}).Where("id = ?", meeting.ID).Count(&meetings)
	if meetings != 0 {
		t.Fatalf("purge phải xoá thật khỏi DB, còn %d dòng", meetings)
	}
	var items int64
	db.Unscoped().Model(&models.ActionItem{}).Where("meeting_id = ?", meeting.ID).Count(&items)
	if items != 0 {
		t.Fatalf("purge phải xoá dữ liệu con, còn %d", items)
	}
	var files int64
	db.Unscoped().Model(&models.File{}).Where("meeting_id = ?", meeting.ID).Count(&files)
	if files != 0 {
		t.Fatalf("purge phải xoá bản ghi File, còn %d", files)
	}
	// File trên đĩa do hàng đợi dọn (có retry) — không nhất thiết xong ngay.
	var tasks int64
	db.Model(&models.CleanupTask{}).Where("meeting_id = ?", meeting.ID).Count(&tasks)
	taskIt := tasks > 0
	if _, err := os.Stat(path); err != nil {
		taskIt = true // đã xoá xong ngay cũng là kết quả chấp nhận được
	}
	if !taskIt {
		t.Fatal("purge phải để lại công việc dọn file hoặc xoá file ngay")
	}
	if n := auditCount(t, db, meeting.ID, DeletionActionPurge); n != 1 {
		t.Fatalf("phải có 1 dòng audit purge, thấy %d", n)
	}
}

func TestPurgeExpiredTrash_DisabledByDefault(t *testing.T) {
	db, svc, meeting, _, _ := setupTrash(t)
	if _, err := svc.TrashMeetingsScoped([]uint{meeting.ID}, 1, 1, "member", ""); err != nil {
		t.Fatalf("vào thùng rác: %v", err)
	}
	// Đẩy mốc xoá về quá khứ xa, rồi chạy purge với policy mặc định (0 ngày).
	if err := db.Unscoped().Model(&models.Meeting{}).Where("id = ?", meeting.ID).
		Update("deleted_at", time.Now().AddDate(0, 0, -365)).Error; err != nil {
		t.Fatalf("đẩy mốc xoá: %v", err)
	}
	policy := TrashPolicyFromDays(0)
	if policy.Enabled() {
		t.Fatal("retention 0 phải là TẮT")
	}
	if n, err := svc.PurgeExpiredTrash(time.Now(), policy); err != nil || n != 0 {
		t.Fatalf("policy tắt thì không được purge gì: n=%d err=%v", n, err)
	}
	var still int64
	db.Unscoped().Model(&models.Meeting{}).Where("id = ?", meeting.ID).Count(&still)
	if still != 1 {
		t.Fatal("dữ liệu trong thùng rác phải được giữ nguyên khi chưa chốt cấu hình retention")
	}
}

func TestPurgeExpiredTrash_OnlyExpiredMeetingsGo(t *testing.T) {
	db, svc, meeting, _, _ := setupTrash(t)
	if _, err := svc.TrashMeetingsScoped([]uint{meeting.ID}, 1, 1, "member", ""); err != nil {
		t.Fatalf("vào thùng rác: %v", err)
	}
	policy := TrashPolicyFromDays(30)

	// Còn trong hạn: cuộc họp này phải được giữ (DB dùng chung nên đếm theo ID).
	if _, err := svc.PurgeExpiredTrash(time.Now(), policy); err != nil {
		t.Fatalf("purge khi chưa hết hạn: %v", err)
	}
	if !meetingExists(t, db, meeting.ID) {
		t.Fatal("cuộc họp chưa hết hạn giữ phải được giữ nguyên")
	}
	// Hết hạn: bị purge.
	if err := db.Unscoped().Model(&models.Meeting{}).Where("id = ?", meeting.ID).
		Update("deleted_at", time.Now().AddDate(0, 0, -31)).Error; err != nil {
		t.Fatalf("đẩy mốc xoá: %v", err)
	}
	if _, err := svc.PurgeExpiredTrash(time.Now(), policy); err != nil {
		t.Fatalf("purge khi hết hạn: %v", err)
	}
	if meetingExists(t, db, meeting.ID) {
		t.Fatal("cuộc họp đã hết hạn giữ phải bị purge")
	}
	if n := auditCount(t, db, meeting.ID, DeletionActionPurge); n != 1 {
		t.Fatalf("purge theo lịch phải có audit, thấy %d", n)
	}
}

func meetingExists(t *testing.T, db *gorm.DB, id uint) bool {
	t.Helper()
	var n int64
	db.Unscoped().Model(&models.Meeting{}).Where("id = ?", id).Count(&n)
	return n > 0
}

func mustTrash(t *testing.T, svc *MeetingService, userID uint) []models.Meeting {
	t.Helper()
	meetings, err := svc.ListTrashedMeetings(userID, 1, "member")
	if err != nil {
		t.Fatalf("đọc thùng rác: %v", err)
	}
	return meetings
}
