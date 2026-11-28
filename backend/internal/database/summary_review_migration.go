package database

import (
	"log"

	"gorm.io/gorm"
)

// W08 — di trú một lần `summary_review_v1`.
//
// Biên bản AI có trước khi có khái niệm phiên bản/duyệt KHÔNG được coi là đã
// duyệt: chúng được gán trạng thái `legacy` để UI và người đọc thấy rằng đây là
// dữ liệu cũ, chưa ai xác nhận. Di trú idempotent, chỉ đụng các dòng còn trống
// trạng thái.
func EnsureSummaryReviewBackfill(db *gorm.DB) error {
	applied, err := migrationApplied(db, "summary_review_v1")
	if err != nil {
		// Bảng dấu có thể chưa tồn tại ở lần khởi động đầu tiên.
		if createErr := db.Exec(`CREATE TABLE IF NOT EXISTS enote_migrations (name TEXT PRIMARY KEY)`).Error; createErr != nil {
			return createErr
		}
		applied, err = migrationApplied(db, "summary_review_v1")
		if err != nil {
			return err
		}
	}
	if applied {
		return nil
	}

	result := db.Exec(`UPDATE meeting_ai_summaries
		SET review_status = 'legacy'
		WHERE review_status IS NULL OR review_status = ''`)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected > 0 {
		log.Printf("Di trú summary_review_v1: đã đánh dấu %d biên bản cũ là legacy (chưa duyệt)", result.RowsAffected)
	} else {
		log.Println("Di trú summary_review_v1: không có biên bản cũ nào cần đánh dấu")
	}

	return db.Exec(`INSERT INTO enote_migrations (name) VALUES ('summary_review_v1')`).Error
}
