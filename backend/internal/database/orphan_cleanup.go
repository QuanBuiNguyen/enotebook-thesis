package database

import (
	"log"

	"gorm.io/gorm"
)

// migrationMarker — bảng dấu phiên bản di trú (đã có sẵn nhờ EnsureTranscriptFTS).
// Dự án chưa có bảng version đầy đủ (finding F-W00-03), nên mỗi bản di trú tự
// đánh dấu đã chạy để lần khởi động sau không làm lại.
type migrationMarker struct{ Name string }

func (migrationMarker) TableName() string { return "enote_migrations" }

func migrationApplied(db *gorm.DB, name string) (bool, error) {
	var n int64
	if err := db.Model(&migrationMarker{}).Where("name = ?", name).Count(&n).Error; err != nil {
		return false, err
	}
	return n > 0, nil
}

// childTablesTheoMeeting — mọi bảng có cột meeting_id. Thiếu một bảng ở đây là
// bỏ sót orphan khi dọn (finding DATA-01).
var childTablesTheoMeeting = []string{
	"transcripts",
	"speakers",
	"meeting_notes",
	"action_items",
	"meeting_attendees",
	"turn_records",
	"secretary_insights",
	"meeting_ai_summaries",
	"files",
}

// EnsureOrphanCleanup — di trú một lần (orphan_cleanup_v1): dọn dữ liệu con mồ
// côi còn lại từ trước khi bản sửa W03 có hiệu lực.
//
// Bản gốc khi xoá cuộc họp chỉ xoá transcripts/speakers/summary/files, bỏ lại
// note, action item, attendee, turn record, secretary insight. Những dòng đó
// không bao giờ được đọc lại nhưng vẫn nằm trong DB (đã đo được 281 dòng trên
// dữ liệu đang chạy). Hàm này chạy trong một transaction, idempotent, và chạy
// TRƯỚC khi app nhận request (được gọi trong InitDB).
func EnsureOrphanCleanup(db *gorm.DB) error {
	applied, err := migrationApplied(db, "orphan_cleanup_v1")
	if err != nil {
		return err
	}
	if applied {
		return nil
	}

	removed := 0
	err = db.Transaction(func(tx *gorm.DB) error {
		for _, table := range childTablesTheoMeeting {
			res := tx.Exec("DELETE FROM " + table + " WHERE meeting_id NOT IN (SELECT id FROM meetings)")
			if res.Error != nil {
				return res.Error
			}
			removed += int(res.RowsAffected)
		}
		// Correction mồ côi theo transcript đã mất.
		res := tx.Exec("DELETE FROM corrections WHERE transcript_id NOT IN (SELECT id FROM transcripts)")
		if res.Error != nil {
			return res.Error
		}
		removed += int(res.RowsAffected)
		return tx.Exec("INSERT OR IGNORE INTO " + migrationMarker{}.TableName() + "(name) VALUES ('orphan_cleanup_v1')").Error
	})
	if err != nil {
		return err
	}
	if removed > 0 {
		log.Printf("Di trú orphan_cleanup_v1: đã dọn %d dòng dữ liệu mồ côi của các cuộc họp đã xoá", removed)
	}
	return nil
}
