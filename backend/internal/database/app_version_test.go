package database

import (
	"path/filepath"
	"testing"

	"cohere-stt-backend/internal/models"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

// W00 (F-W00-03) — bảng phiên bản phải trả lời được câu hỏi vận hành quan trọng nhất: bản đang chạy
// là bản nào, và CSDL đang ở mức lược đồ nào. Không có nó thì người trực ca chỉ có thể đoán từ git log
// trên đĩa — mà image nhiều tầng thì mã nguồn không còn trong container cuối.

func versionTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "app_meta.db")), &gorm.Config{})
	if err != nil {
		t.Fatalf("mở CSDL tạm: %v", err)
	}
	t.Cleanup(func() { closeTempDB(t, db) })
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("lấy sql.DB: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := db.Exec("CREATE TABLE IF NOT EXISTS enote_migrations (name TEXT PRIMARY KEY)").Error; err != nil {
		t.Fatalf("tạo bảng dấu di trú: %v", err)
	}
	return db
}

func TestRecordAppMeta_GhiDuThongTin(t *testing.T) {
	db := versionTestDB(t)
	db.Exec("INSERT INTO enote_migrations(name) VALUES ('fts_backfill_v1'), ('summary_review_v1')")

	if err := RecordAppMeta(db); err != nil {
		t.Fatalf("ghi app_meta: %v", err)
	}

	snapshot := AppMetaSnapshot(db)
	for _, key := range []string{MetaAppVersion, MetaSchemaVersion, MetaMigrations, MetaStartedAt} {
		if snapshot[key] == "" {
			t.Fatalf("thiếu khoá %q trong app_meta: %+v", key, snapshot)
		}
	}
	if snapshot[MetaSchemaVersion] != SchemaVersion {
		t.Fatalf("mức lược đồ phải là %q, nhận %q", SchemaVersion, snapshot[MetaSchemaVersion])
	}
	if snapshot[MetaMigrations] != "fts_backfill_v1,summary_review_v1" {
		t.Fatalf("danh sách di trú phải đọc từ bảng dấu (đã sắp xếp), nhận %q", snapshot[MetaMigrations])
	}
}

// Gọi lại nhiều lần (mỗi lần container khởi động) không được sinh thêm dòng.
func TestRecordAppMeta_Idempotent(t *testing.T) {
	db := versionTestDB(t)
	for i := 0; i < 3; i++ {
		if err := RecordAppMeta(db); err != nil {
			t.Fatalf("lần %d: %v", i+1, err)
		}
	}
	var count int64
	db.Model(&models.AppMeta{}).Count(&count)
	if count != 4 {
		t.Fatalf("app_meta khoá/giá trị phải có đúng 4 dòng, nhận %d", count)
	}
}

// Chưa có bảng dấu di trú (CSDL mới tinh) vẫn phải ghi được, không được làm đổ khởi động.
func TestRecordAppMeta_KhongCoBangDauDiTru(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "fresh.db")), &gorm.Config{})
	if err != nil {
		t.Fatalf("mở CSDL tạm: %v", err)
	}
	t.Cleanup(func() { closeTempDB(t, db) })
	if err := RecordAppMeta(db); err != nil {
		t.Fatalf("CSDL mới không có bảng dấu vẫn phải ghi được: %v", err)
	}
	if got := AppMetaSnapshot(db)[MetaMigrations]; got != "" {
		t.Fatalf("chưa có di trú nào thì danh sách phải rỗng, nhận %q", got)
	}
}

// Nguồn sự thật là CSDL: nếu dòng trong CSDL khác hằng số trong mã (ví dụ bản cũ ghi vào, hoặc người
// vận hành sửa tay), thứ đọc ra phải là GIÁ TRỊ TRONG CSDL — vì đó mới là điều đang thực sự xảy ra.
func TestAppMetaSnapshot_UuTienGiaTriTrongCSDL(t *testing.T) {
	db := versionTestDB(t)
	if err := RecordAppMeta(db); err != nil {
		t.Fatalf("ghi app_meta: %v", err)
	}
	db.Exec("UPDATE app_meta SET value = ? WHERE key = ?", "w99_future_v1", MetaSchemaVersion)

	if got := AppMetaSnapshot(db)[MetaSchemaVersion]; got != "w99_future_v1" {
		t.Fatalf("phải đọc giá trị trong CSDL, nhận %q", got)
	}
}

// Bảng chưa tồn tại (lần chạy đầu) thì hàm đọc phải trả mặc định chứ không hoảng loạn.
func TestAppMetaSnapshot_ChuaCoBang(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "empty.db")), &gorm.Config{})
	if err != nil {
		t.Fatalf("mở CSDL tạm: %v", err)
	}
	t.Cleanup(func() { closeTempDB(t, db) })
	snapshot := AppMetaSnapshot(db)
	if snapshot[MetaAppVersion] == "" || snapshot[MetaSchemaVersion] != SchemaVersion {
		t.Fatalf("phải trả giá trị mặc định khi chưa có bảng: %+v", snapshot)
	}
}

// Bản đang chạy phải nói được CẢ KHI biến môi trường không được đặt — đúng cái bẫy ngày
// 31/10/2026: /health khai "dev" cho một bản thật vì compose quên export
// ENOTEBOOK_APP_VERSION, còn binary thì chưa hề được nhúng phiên bản lúc build.
func TestEffectiveAppVersion(t *testing.T) {
	original := AppVersion
	t.Cleanup(func() { AppVersion = original })

	AppVersion = "6c20b72"
	t.Setenv("ENOTEBOOK_APP_VERSION", "")
	if got := EffectiveAppVersion(); got != "6c20b72" {
		t.Errorf("không có biến môi trường ⇒ phải trả giá trị nhúng lúc build, có %q", got)
	}

	t.Setenv("ENOTEBOOK_APP_VERSION", "  ghi-de  ")
	if got := EffectiveAppVersion(); got != "ghi-de" {
		t.Errorf("biến môi trường phải thắng và được cắt khoảng trắng, có %q", got)
	}

	AppVersion = "   "
	t.Setenv("ENOTEBOOK_APP_VERSION", "")
	if got := EffectiveAppVersion(); got != "unknown" {
		t.Errorf("cả hai rỗng ⇒ \"unknown\", có %q", got)
	}
}

// closeTempDB — trên Windows, tệp CSDL đang mở bị khoá nên t.TempDir() không xoá được (test báo
// "The process cannot access the file"). Đóng kết nối trước khi dọn.
func closeTempDB(t *testing.T, db *gorm.DB) {
	t.Helper()
	if sqlDB, err := db.DB(); err == nil {
		_ = sqlDB.Close()
	}
}
