package database

import (
	"cohere-stt-backend/internal/models"
	"log"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func InitDB(dbPath string) *gorm.DB {
	db, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
	if err != nil {
		log.Fatal("Failed to connect database")
	}

	// Auto-migrate các models
	if err := db.AutoMigrate(
		&models.User{},
		&models.Org{},
		&models.Meeting{},
		&models.Transcript{},
		&models.Correction{},
		&models.File{},
		&models.Speaker{},
		&models.SpeakerProfile{},
		&models.SpeakerEmbedding{},
		&models.UIClickStat{},
		&models.AIConsentAudit{},
		&models.UserAsrConfig{},
		&models.AIProviderConfig{},
		&models.MeetingAISummary{},
		&models.Translation{},
		&models.MeetingNote{},
		&models.MeetingAttendee{},
		&models.TurnRecord{},
		&models.SecretaryInsight{},
		&models.SummaryTemplate{},
		&models.ActionItem{},
		&models.CleanupTask{},
		&models.APIKey{},
		&models.TranscriptRevision{},
		&models.DeletionAudit{},
		&models.Folder{},
		&models.FolderShare{},
	); err != nil {
		log.Fatalf("Failed to auto-migrate database: %v", err)
	}

	if err := EnsureTranscriptFTS(db); err != nil {
		log.Fatalf("Failed to init transcript FTS: %v", err)
	}

	if err := EnsureOrphanCleanup(db); err != nil {
		log.Fatalf("Failed to clean orphan rows: %v", err)
	}

	// W12 — đánh dấu nguồn cho "việc được giao" cũ (không quy đổi chuỗi hạn thành ngày).
	EnsureActionItemTypedFields(db)

	if err := EnsureSummaryReviewBackfill(db); err != nil {
		log.Printf("Di trú summary_review_v1 thất bại: %v", err)
	}

	// W00 (F-W00-03): ghi lại bản đang chạy + mức lược đồ để người vận hành hỏi được chính ứng dụng
	// thay vì đoán từ đĩa (image nhiều tầng: mã nguồn không có trong container cuối).
	if err := RecordAppMeta(db); err != nil {
		log.Printf("Không ghi được thông tin phiên bản vào app_meta: %v", err)
	}

	return db
}

func CloseDB(db *gorm.DB) {
	// SQLite không cần đóng kết nối đặc biệt như SQL server
}

func EnsureTranscriptFTS(db *gorm.DB) error {
	stmts := []string{
		`CREATE VIRTUAL TABLE IF NOT EXISTS transcripts_fts USING fts5(meeting_id, body, tokenize='unicode61')`,
		`CREATE TRIGGER IF NOT EXISTS transcripts_fts_ai AFTER INSERT ON transcripts BEGIN
			INSERT INTO transcripts_fts(rowid, meeting_id, body) VALUES (new.rowid, new.meeting_id, new.text);
		END`,
		`CREATE TRIGGER IF NOT EXISTS transcripts_fts_ad AFTER DELETE ON transcripts BEGIN
			DELETE FROM transcripts_fts WHERE rowid = old.rowid;
		END`,
		`CREATE TRIGGER IF NOT EXISTS transcripts_fts_au AFTER UPDATE ON transcripts BEGIN
			DELETE FROM transcripts_fts WHERE rowid = old.rowid;
			INSERT INTO transcripts_fts(rowid, meeting_id, body) VALUES (new.rowid, new.meeting_id, new.text);
		END`,
		`CREATE TABLE IF NOT EXISTS enote_migrations (name TEXT PRIMARY KEY)`,
		`INSERT INTO transcripts_fts(rowid, meeting_id, body)
		 SELECT t.rowid, t.meeting_id, t.text FROM transcripts t
		 WHERE NOT EXISTS (SELECT 1 FROM enote_migrations WHERE name = 'fts_backfill_v1')
		 AND NOT EXISTS (SELECT 1 FROM transcripts_fts f WHERE f.rowid = t.rowid)`,
		`INSERT OR IGNORE INTO enote_migrations(name) VALUES ('fts_backfill_v1')`,
	}
	return db.Transaction(func(tx *gorm.DB) error {
		for _, s := range stmts {
			if err := tx.Exec(s).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
