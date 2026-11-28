package database

import (
	"testing"
	"time"

	"cohere-stt-backend/internal/models"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

// W03 — di trú dọn orphan một lần (orphan_cleanup_v1).
//
// Dữ liệu đang chạy đã có sẵn dòng mồ côi do bản gốc xoá thiếu bảng con; di trú
// này phải dọn sạch và chỉ chạy một lần.

func setupOrphanDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:orphans?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("mở db: %v", err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(
		&models.User{}, &models.Meeting{},
		&models.Folder{},
		&models.FolderShare{}, &models.Transcript{}, &models.Correction{},
		&models.Speaker{}, &models.MeetingNote{}, &models.ActionItem{}, &models.MeetingAttendee{},
		&models.TurnRecord{}, &models.SecretaryInsight{}, &models.MeetingAISummary{}, &models.File{},
		&migrationMarker{},
	); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := EnsureTranscriptFTS(db); err != nil {
		t.Fatalf("fts: %v", err)
	}
	return db
}

func TestEnsureOrphanCleanup_RemovesLegacyOrphans(t *testing.T) {
	db := setupOrphanDB(t)

	alive := models.Meeting{UserID: 1, Title: "còn sống", Status: "completed", StartTime: time.Now()}
	if err := db.Create(&alive).Error; err != nil {
		t.Fatalf("tạo meeting sống: %v", err)
	}
	dead := models.Meeting{UserID: 1, Title: "đã xoá", Status: "completed", StartTime: time.Now()}
	if err := db.Create(&dead).Error; err != nil {
		t.Fatalf("tạo meeting sẽ xoá: %v", err)
	}

	// Cuộc họp "chết" có đủ dữ liệu con; cuộc họp "sống" cũng có để chắc chắn
	// di trú không đụng vào dữ liệu hợp lệ.
	for _, id := range []uint{alive.ID, dead.ID} {
		transcript := models.Transcript{MeetingID: id, Text: "nội dung"}
		if err := db.Create(&transcript).Error; err != nil {
			t.Fatalf("tạo transcript: %v", err)
		}
		rows := []any{
			&models.Correction{TranscriptID: transcript.ID, OriginalText: "a", CorrectedText: "b"},
			&models.Speaker{MeetingID: id, Label: "SPEAKER_00", Name: "A"},
			&models.MeetingNote{MeetingID: id, UserID: 1, Content: "ghi chú"},
			&models.ActionItem{MeetingID: id, UserID: 1, Text: "việc"},
			&models.MeetingAttendee{MeetingID: id, DisplayName: "A"},
			&models.TurnRecord{MeetingID: id, AttendeeName: "A"},
			&models.SecretaryInsight{MeetingID: id, Kind: "risk", Text: "rủi ro"},
			&models.MeetingAISummary{MeetingID: id, UserID: 1, Overview: "tóm tắt"},
			&models.File{MeetingID: id, Path: "/tmp/x.wav"},
		}
		for _, row := range rows {
			if err := db.Create(row).Error; err != nil {
				t.Fatalf("tạo %T: %v", row, err)
			}
		}
	}

	// Mô phỏng hành vi bản gốc: xoá cuộc họp mà bỏ lại hầu hết bảng con.
	if err := db.Where("meeting_id = ?", dead.ID).Delete(&models.Transcript{}).Error; err != nil {
		t.Fatalf("xoá transcript: %v", err)
	}
	if err := db.Delete(&models.Meeting{}, dead.ID).Error; err != nil {
		t.Fatalf("xoá meeting: %v", err)
	}

	if err := EnsureOrphanCleanup(db); err != nil {
		t.Fatalf("EnsureOrphanCleanup: %v", err)
	}

	for _, table := range append(append([]string{}, childTablesTheoMeeting...), "corrections") {
		var n int64
		column := "meeting_id"
		if table == "corrections" {
			column = "transcript_id NOT IN (SELECT id FROM transcripts)"
			if err := db.Table(table).Where(column).Count(&n).Error; err != nil {
				t.Fatalf("đếm %s: %v", table, err)
			}
			if n != 0 {
				t.Errorf("còn %d dòng corrections mồ côi", n)
			}
			continue
		}
		if err := db.Table(table).Where(column + " NOT IN (SELECT id FROM meetings)").Count(&n).Error; err != nil {
			t.Fatalf("đếm %s: %v", table, err)
		}
		if n != 0 {
			t.Errorf("còn %d dòng mồ côi ở bảng %s", n, table)
		}
	}

	// Dữ liệu của cuộc họp còn sống phải nguyên vẹn.
	var notes int64
	db.Model(&models.MeetingNote{}).Where("meeting_id = ?", alive.ID).Count(&notes)
	if notes != 1 {
		t.Errorf("dữ liệu của cuộc họp còn sống bị đụng tới (notes=%d)", notes)
	}
	var meetings int64
	db.Model(&models.Meeting{}).Count(&meetings)
	if meetings != 1 {
		t.Errorf("không được xoá cuộc họp nào, còn %d", meetings)
	}

	// Chạy lần hai: đã đánh dấu nên không làm lại (idempotent).
	var marker int64
	db.Model(&migrationMarker{}).Where("name = ?", "orphan_cleanup_v1").Count(&marker)
	if marker != 1 {
		t.Fatalf("phải ghi dấu di trú orphan_cleanup_v1, nhận %d", marker)
	}
	if err := EnsureOrphanCleanup(db); err != nil {
		t.Fatalf("chạy lại: %v", err)
	}
}
