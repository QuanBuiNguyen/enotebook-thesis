package database

import (
	"testing"

	"cohere-stt-backend/internal/models"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

// W12 — di trú "việc được giao": đánh dấu nguồn cho dữ liệu chữ cũ, KHÔNG quy đổi
// chuỗi hạn thành ngày, và chạy lại không đổi kết quả.

func setupActionItemMigrationDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file::memory:?cache=shared&_w12="+t.Name()), &gorm.Config{})
	if err != nil {
		t.Fatalf("mở sqlite: %v", err)
	}
	if err := db.AutoMigrate(&models.ActionItem{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

func TestEnsureActionItemTypedFields_MarksLegacyWithoutGuessingDates(t *testing.T) {
	db := setupActionItemMigrationDB(t)
	legacy := models.ActionItem{MeetingID: 1, UserID: 1, Text: "nộp báo cáo", Assignee: "Anh Nam", Due: "trước 30/9"}
	unknown := models.ActionItem{MeetingID: 1, UserID: 1, Text: "xin ý kiến", Assignee: "Chưa rõ", Due: ""}
	if err := db.Create(&legacy).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&unknown).Error; err != nil {
		t.Fatal(err)
	}

	EnsureActionItemTypedFields(db)

	var gotLegacy models.ActionItem
	if err := db.First(&gotLegacy, legacy.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotLegacy.DueSource != models.ActionSourceLegacy || gotLegacy.AssigneeSource != models.ActionSourceLegacy {
		t.Fatalf("dữ liệu chữ cũ phải được đánh dấu legacy: %+v", gotLegacy)
	}
	if gotLegacy.DueLegacy != "trước 30/9" {
		t.Fatalf("phải giữ nguyên văn chuỗi hạn cũ, nhận %q", gotLegacy.DueLegacy)
	}
	if gotLegacy.DueAt != nil {
		t.Fatal("KHÔNG được đoán 'trước 30/9' thành một mốc thời gian")
	}

	var gotUnknown models.ActionItem
	if err := db.First(&gotUnknown, unknown.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotUnknown.DueSource != models.ActionSourceUnknown || gotUnknown.AssigneeSource != models.ActionSourceUnknown {
		t.Fatalf("'Chưa rõ'/rỗng phải là chưa xác định, không phải legacy: %+v", gotUnknown)
	}
	if gotUnknown.DueLegacy != "" {
		t.Fatalf("không có gì để giữ thì DueLegacy phải rỗng, nhận %q", gotUnknown.DueLegacy)
	}
}

func TestEnsureActionItemTypedFields_IsIdempotentAndKeepsHumanRows(t *testing.T) {
	db := setupActionItemMigrationDB(t)
	humanDue := models.ActionItem{MeetingID: 1, UserID: 1, Text: "việc đã xác nhận", AssigneeSource: models.ActionSourceHuman, DueSource: models.ActionSourceHuman}
	if err := db.Create(&humanDue).Error; err != nil {
		t.Fatal(err)
	}

	first := models.ActionItem{MeetingID: 1, UserID: 1, Text: "việc cũ", Due: "tuần sau"}
	if err := db.Create(&first).Error; err != nil {
		t.Fatal(err)
	}
	EnsureActionItemTypedFields(db)
	// Chạy lần hai: các dòng đã có nguồn cụ thể phải bị bỏ qua (không đổi kết quả).
	EnsureActionItemTypedFields(db)

	var reloaded models.ActionItem
	if err := db.First(&reloaded, first.ID).Error; err != nil {
		t.Fatal(err)
	}
	if reloaded.DueSource != models.ActionSourceLegacy || reloaded.DueLegacy != "tuần sau" {
		t.Fatalf("lần chạy lại không được đổi kết quả: %+v", reloaded)
	}
	var human models.ActionItem
	if err := db.First(&human, humanDue.ID).Error; err != nil {
		t.Fatal(err)
	}
	if human.AssigneeSource != models.ActionSourceHuman || human.DueSource != models.ActionSourceHuman {
		t.Fatalf("dòng do người xác nhận không được bị di trú ghi đè: %+v", human)
	}
}
