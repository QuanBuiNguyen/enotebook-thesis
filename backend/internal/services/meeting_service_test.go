package services

import (
	"cohere-stt-backend/internal/models"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func setupMeetingTestDB(t *testing.T) *gorm.DB {
	db, err := gorm.Open(sqlite.Open("file::memory:?cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("Failed to open in-memory sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("Failed to get sql.DB: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)

	if err := db.AutoMigrate(
		// W12: nhật ký xoá/khôi phục/purge — có sẵn để mọi test trong gói
		// không phụ thuộc thứ tự chạy.
		&models.DeletionAudit{},
		// W12: thư mục cá nhân.
		&models.Folder{},
		&models.FolderShare{},
		&models.User{},
		&models.Org{},
		&models.Meeting{},
		&models.Transcript{},
		&models.Correction{},
		&models.File{},
		&models.Speaker{},
		&models.SpeakerProfile{},
		&models.SpeakerEmbedding{},
		&models.UserAsrConfig{},
		&models.AIProviderConfig{},
		&models.MeetingAISummary{},
		// Các bảng dưới đây phải khớp danh sách AutoMigrate ở
		// internal/database/db.go: thiếu một bảng là test lệch schema production
		// (ví dụ xoá cuộc họp sẽ lỗi "no such table").
		&models.Translation{},
		&models.MeetingNote{},
		&models.MeetingAttendee{},
		&models.TurnRecord{},
		&models.SecretaryInsight{},
		&models.SummaryTemplate{},
		&models.ActionItem{},
		&models.CleanupTask{},
	); err != nil {
		t.Fatalf("Failed to auto-migrate: %v", err)
	}
	return db
}

func TestMeetingService(t *testing.T) {
	db := setupMeetingTestDB(t)
	service := NewMeetingService(db)

	t.Run("CreateMeeting", func(t *testing.T) {
		meeting, err := service.CreateMeeting("Test Meeting", "Desc", time.Now(), time.Now().Add(time.Hour), 1)
		if err != nil {
			t.Fatalf("CreateMeeting failed: %v", err)
		}
		if meeting.Title != "Test Meeting" {
			t.Fatalf("want Title 'Test Meeting', got %q", meeting.Title)
		}
		if meeting.Source != "meeting" {
			t.Fatalf("want Source 'meeting', got %q", meeting.Source)
		}
	})

	t.Run("GetMeetingByID", func(t *testing.T) {
		user := models.User{Username: "testuser", OrgID: 1, Role: "member"}
		db.Create(&user)
		meeting, _ := service.CreateMeeting("Meeting 1", "Desc", time.Now(), time.Now().Add(time.Hour), user.ID)

		m, err := service.GetMeetingByID(meeting.ID, user.ID, 1, "member")
		if err != nil || m.ID != meeting.ID {
			t.Fatalf("GetMeetingByID failed: %v", err)
		}

		_, err = service.GetMeetingByID(meeting.ID, 999, 1, "member")
		if err == nil {
			t.Fatal("GetMeetingByID should fail for wrong user")
		}
	})

	t.Run("GetMeetings", func(t *testing.T) {
		user := models.User{Username: "user2", OrgID: 1, Role: "member"}
		db.Create(&user)
		service.CreateMeeting("M1", "D", time.Now(), time.Now().Add(time.Hour), user.ID)
		service.CreateMeeting("M2", "D", time.Now(), time.Now().Add(time.Hour), user.ID)

		meetings, err := service.GetMeetings(user.ID)
		if err != nil || len(meetings) != 2 {
			t.Fatalf("GetMeetings failed: %v, len: %d", err, len(meetings))
		}
	})

	t.Run("GetMeetingsPaginated", func(t *testing.T) {
		user := models.User{Username: "user3", OrgID: 1, Role: "member"}
		db.Create(&user)
		service.CreateMeeting("Searchable", "D", time.Now(), time.Now().Add(time.Hour), user.ID)
		service.CreateMeeting("Other", "D", time.Now(), time.Now().Add(time.Hour), user.ID)

		meetings, total, err := service.GetMeetingsPaginated(user.ID, 1, 10, "Search")
		if err != nil || total != 1 || len(meetings) != 1 {
			t.Fatalf("GetMeetingsPaginated failed: %v, total: %d, len: %d", err, total, len(meetings))
		}
	})

	t.Run("GetMeetingByIDRoleScoping", func(t *testing.T) {
		org1 := models.Org{Name: "Org1"}
		org2 := models.Org{Name: "Org2"}
		db.Create(&org1)
		db.Create(&org2)

		admin := models.User{Username: "admin1", OrgID: org1.ID, Role: "admin"}
		memberA := models.User{Username: "memberA", OrgID: org1.ID, Role: "member"}
		memberB := models.User{Username: "memberB", OrgID: org2.ID, Role: "member"}
		db.Create(&admin)
		db.Create(&memberA)
		db.Create(&memberB)

		meeting, _ := service.CreateMeeting("Scoped", "D", time.Now(), time.Now().Add(time.Hour), memberA.ID)

		// admin thấy meeting của user cùng org (join users)
		if _, err := service.GetMeetingByID(meeting.ID, admin.ID, org1.ID, "admin"); err != nil {
			t.Fatalf("admin should see org meeting: %v", err)
		}
		if _, err := service.GetMeetingByID(meeting.ID, memberB.ID, org2.ID, "admin"); err == nil {
			t.Fatal("admin from other org should NOT see meeting")
		}
		if _, err := service.GetMeetingByID(meeting.ID, memberB.ID, org2.ID, "member"); err == nil {
			t.Fatal("other member should NOT see meeting")
		}
		if _, err := service.GetMeetingByID(99999, admin.ID, org1.ID, "admin"); err == nil {
			t.Fatal("nonexistent meeting should error")
		}
	})

	t.Run("UpdateMeetingPreservesEmptyFields", func(t *testing.T) {
		user := models.User{Username: "user4", OrgID: 1, Role: "member"}
		db.Create(&user)
		meeting, _ := service.CreateMeeting("Original Title", "Original Desc", time.Now(), time.Now().Add(time.Hour), user.ID)

		// Regression Bug A: gọi UpdateMeeting với title="" description="" endTime=zero status=""
		// KHÔNG được xoá dữ liệu hiện có
		updated, err := service.UpdateMeeting(meeting.ID, "", "", time.Time{}, "")
		if err != nil {
			t.Fatalf("UpdateMeeting failed: %v", err)
		}
		if updated.Title != "Original Title" {
			t.Fatalf("empty title should preserve existing, got %q", updated.Title)
		}
		if updated.Description != "Original Desc" {
			t.Fatalf("empty description should preserve existing, got %q", updated.Description)
		}

		// Update thật sự vẫn hoạt động
		updated, err = service.UpdateMeeting(meeting.ID, "New Title", "New Desc", time.Time{}, "completed")
		if err != nil {
			t.Fatalf("UpdateMeeting failed: %v", err)
		}
		if updated.Title != "New Title" || updated.Description != "New Desc" || updated.Status != "completed" {
			t.Fatalf("update did not apply: %+v", updated)
		}
	})

	t.Run("UpdateTranscriptCreatesAndAppends", func(t *testing.T) {
		user := models.User{Username: "user5", OrgID: 1, Role: "member"}
		db.Create(&user)
		meeting, _ := service.CreateMeeting("T", "D", time.Now(), time.Now().Add(time.Hour), user.ID)

		// Lần đầu: tạo transcript mới, segment dạng object -> wrap thành array
		seg1 := `{"text":"hôm nay họp","start":0,"end":2,"speaker":"SPEAKER_00","confidence":0.9}`
		if err := service.UpdateTranscript(meeting.ID, "hôm nay họp", seg1, ""); err != nil {
			t.Fatalf("UpdateTranscript create failed: %v", err)
		}

		var transcript models.Transcript
		if err := db.Where("meeting_id = ?", meeting.ID).First(&transcript).Error; err != nil {
			t.Fatalf("transcript not created: %v", err)
		}
		if transcript.Text == "" {
			t.Fatal("transcript text should not be empty")
		}

		// Lần hai: append segment array + text
		seg2 := `[{"text":"bàn kế hoạch","start":2,"end":4,"speaker":"SPEAKER_01","confidence":0.8}]`
		if err := service.UpdateTranscript(meeting.ID, "bàn kế hoạch", seg2, ""); err != nil {
			t.Fatalf("UpdateTranscript append failed: %v", err)
		}

		var updated models.Transcript
		db.Where("meeting_id = ?", meeting.ID).First(&updated)
		if updated.ID != transcript.ID {
			t.Fatalf("append should update same transcript, got new id %d vs %d", updated.ID, transcript.ID)
		}
		var segments []models.Segment
		if err := json.Unmarshal([]byte(updated.Segments), &segments); err != nil {
			t.Fatalf("segments not valid JSON: %v", err)
		}
		if len(segments) != 2 {
			t.Fatalf("want 2 segments after append, got %d: %v", len(segments), segments)
		}
		if !strings.Contains(strings.ToLower(updated.Text), "bàn kế hoạch") {
			t.Fatalf("appended text missing: %q", updated.Text)
		}
	})

	t.Run("UpdateSegmentReplacesAndErrorsOutOfRange", func(t *testing.T) {
		user := models.User{Username: "user6", OrgID: 1, Role: "member"}
		db.Create(&user)
		meeting, _ := service.CreateMeeting("T", "D", time.Now(), time.Now().Add(time.Hour), user.ID)

		segs := `[{"text":"đoạn một","start":0,"end":2,"speaker":"SPEAKER_00","confidence":0.9}]`
		if err := service.UpdateTranscript(meeting.ID, "đoạn một", segs, ""); err != nil {
			t.Fatalf("UpdateTranscript failed: %v", err)
		}
		var transcript models.Transcript
		db.Where("meeting_id = ?", meeting.ID).First(&transcript)

		if err := service.UpdateSegment(transcript.ID, 0, "đoạn một đã sửa"); err != nil {
			t.Fatalf("UpdateSegment failed: %v", err)
		}
		var updated models.Transcript
		db.First(&updated, transcript.ID)
		if !strings.Contains(strings.ToLower(updated.Text), "đoạn một đã sửa") {
			t.Fatalf("segment text not updated: %q", updated.Text)
		}

		if err := service.UpdateSegment(transcript.ID, 5, "x"); err == nil {
			t.Fatal("UpdateSegment out-of-range should error")
		}
	})

	t.Run("DeleteMeetingCascades", func(t *testing.T) {
		user := models.User{Username: "user7", OrgID: 1, Role: "member"}
		db.Create(&user)
		meeting, _ := service.CreateMeeting("DeleteMe", "D", time.Now(), time.Now().Add(time.Hour), user.ID)

		segs := `[{"text":"x","start":0,"end":1,"speaker":"SPEAKER_00","confidence":0.9}]`
		if err := service.UpdateTranscript(meeting.ID, "x", segs, ""); err != nil {
			t.Fatalf("UpdateTranscript failed: %v", err)
		}
		var transcript models.Transcript
		db.Where("meeting_id = ?", meeting.ID).First(&transcript)
		if _, err := service.AddCorrection(transcript.ID, "x", "y"); err != nil {
			t.Fatalf("AddCorrection failed: %v", err)
		}
		db.Create(&models.Speaker{MeetingID: meeting.ID, Label: "SPEAKER_00", Name: "A"})
		db.Create(&models.File{Filename: "a.wav", Path: "", MeetingID: meeting.ID})

		if err := service.DeleteMeeting(meeting.ID); err != nil {
			t.Fatalf("DeleteMeeting failed: %v", err)
		}

		var count int64
		db.Model(&models.Meeting{}).Where("id = ?", meeting.ID).Count(&count)
		if count != 0 {
			t.Fatal("meeting not deleted")
		}
		db.Model(&models.Transcript{}).Where("meeting_id = ?", meeting.ID).Count(&count)
		if count != 0 {
			t.Fatal("transcript not cascaded")
		}
		db.Model(&models.Correction{}).Where("transcript_id = ?", transcript.ID).Count(&count)
		if count != 0 {
			t.Fatal("correction not cascaded")
		}
		db.Model(&models.Speaker{}).Where("meeting_id = ?", meeting.ID).Count(&count)
		if count != 0 {
			t.Fatal("speaker not cascaded")
		}
		db.Model(&models.File{}).Where("meeting_id = ?", meeting.ID).Count(&count)
		if count != 0 {
			t.Fatal("file not cascaded")
		}
	})
}
