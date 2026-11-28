package database

import (
	"testing"

	"cohere-stt-backend/internal/models"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

// W08 — di trú summary_review_v1: biên bản cũ phải được đánh dấu legacy (chưa
// duyệt), không được giả định là đã duyệt; chạy lần hai không đổi gì.

func setupSummaryReviewDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:summary_review?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("mở db: %v", err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&models.MeetingAISummary{}, &migrationMarker{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

func TestEnsureSummaryReviewBackfill(t *testing.T) {
	db := setupSummaryReviewDB(t)

	legacy := models.MeetingAISummary{MeetingID: 1, UserID: 1, Model: "1", Overview: "biên bản cũ"}
	fresh := models.MeetingAISummary{MeetingID: 2, UserID: 1, Model: "m", Overview: "đã có trạng thái", ReviewStatus: "verified"}
	if err := db.Create(&legacy).Error; err != nil {
		t.Fatalf("tạo dữ liệu: %v", err)
	}
	if err := db.Create(&fresh).Error; err != nil {
		t.Fatalf("tạo dữ liệu: %v", err)
	}

	if err := EnsureSummaryReviewBackfill(db); err != nil {
		t.Fatalf("di trú: %v", err)
	}

	var got models.MeetingAISummary
	db.First(&got, legacy.ID)
	if got.ReviewStatus != "legacy" {
		t.Fatalf("biên bản cũ phải là legacy, nhận %q", got.ReviewStatus)
	}
	var untouched models.MeetingAISummary
	db.First(&untouched, fresh.ID)
	if untouched.ReviewStatus != "verified" {
		t.Fatalf("biên bản đã có trạng thái không được ghi đè, nhận %q", untouched.ReviewStatus)
	}

	// Idempotent: nếu ai đó xoá trạng thái sau khi di trú đã chạy, lần khởi động
	// sau KHÔNG chạy lại (dấu đã ghi) — trạng thái do người dùng đặt được giữ nguyên.
	if err := db.Model(&models.MeetingAISummary{}).Where("id = ?", fresh.ID).Update("review_status", "").Error; err != nil {
		t.Fatalf("sửa dữ liệu: %v", err)
	}
	if err := EnsureSummaryReviewBackfill(db); err != nil {
		t.Fatalf("di trú lần hai: %v", err)
	}
	var again models.MeetingAISummary
	db.First(&again, fresh.ID)
	if again.ReviewStatus != "" {
		t.Fatalf("di trú phải chỉ chạy một lần, nhận %q", again.ReviewStatus)
	}

	var markers int64
	db.Model(&migrationMarker{}).Where("name = ?", "summary_review_v1").Count(&markers)
	if markers != 1 {
		t.Fatalf("phải ghi đúng một dấu di trú, nhận %d", markers)
	}
}
