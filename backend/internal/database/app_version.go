package database

import (
	"log"
	"os"
	"sort"
	"strings"
	"time"

	"cohere-stt-backend/internal/models"

	"gorm.io/gorm"
)

// AppVersion — phiên bản ứng dụng. Ghi đè được lúc ĐÓNG GÓI bằng `-ldflags -X` (Dockerfile
// truyền build arg APP_VERSION), để binary tự khai đúng nó là bản nào kể cả khi biến môi
// trường lúc chạy không được đặt.
var AppVersion = "dev"

// EffectiveAppVersion — bản đang chạy: biến môi trường thắng (cho phép ghi đè khi chẩn đoán),
// rồi tới giá trị NHÚNG lúc build, cuối cùng là "unknown". Đọc lúc gọi, không cache.
func EffectiveAppVersion() string {
	if value := strings.TrimSpace(os.Getenv("ENOTEBOOK_APP_VERSION")); value != "" {
		return value
	}
	if value := strings.TrimSpace(AppVersion); value != "" {
		return value
	}
	return "unknown"
}

// SchemaVersion — mức lược đồ CSDL mà bản mã này CẦN. Tăng khi có thay đổi lược đồ hoặc di trú mới,
// để người vận hành so được "CSDL đang ở mức nào" với "bản mã cần mức nào" trước khi nâng cấp.
const SchemaVersion = "w12_folders_shares_v1"

// AppMetaKeys — các khoá được ghi vào bảng app_meta.
const (
	MetaAppVersion    = "app_version"
	MetaSchemaVersion = "schema_version"
	MetaMigrations    = "migrations_applied"
	MetaStartedAt     = "started_at"
)

// RecordAppMeta — ghi lại bản đang chạy vào CSDL. KHÔNG làm đổ quá trình khởi động: đây là thông tin
// vận hành, thiếu nó thì khó chẩn đoán chứ không làm sai nghiệp vụ, nên chỉ ghi log.
func RecordAppMeta(db *gorm.DB) error {
	if err := db.AutoMigrate(&models.AppMeta{}); err != nil {
		return err
	}
	migrations, err := AppliedMigrations(db)
	if err != nil {
		return err
	}
	values := map[string]string{
		MetaAppVersion:    AppVersion,
		MetaSchemaVersion: SchemaVersion,
		MetaMigrations:    strings.Join(migrations, ","),
		MetaStartedAt:     time.Now().Format(time.RFC3339),
	}
	return db.Transaction(func(tx *gorm.DB) error {
		for key, value := range values {
			row := models.AppMeta{Key: key, Value: value, UpdatedAt: time.Now()}
			if err := tx.Save(&row).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// AppliedMigrations — tên các di trú đã áp, đọc từ bảng dấu `enote_migrations` (đã có từ trước).
func AppliedMigrations(db *gorm.DB) ([]string, error) {
	if !db.Migrator().HasTable("enote_migrations") {
		return nil, nil
	}
	var names []string
	if err := db.Raw("SELECT name FROM enote_migrations").Scan(&names).Error; err != nil {
		return nil, err
	}
	sort.Strings(names)
	return names, nil
}

// AppMetaSnapshot — đọc lại thông tin đã ghi (nguồn sự thật là CSDL, không phải biến trong bộ nhớ).
func AppMetaSnapshot(db *gorm.DB) map[string]string {
	snapshot := map[string]string{
		MetaAppVersion:    AppVersion,
		MetaSchemaVersion: SchemaVersion,
	}
	if !db.Migrator().HasTable(&models.AppMeta{}) {
		return snapshot
	}
	var rows []models.AppMeta
	if err := db.Find(&rows).Error; err != nil {
		log.Printf("Không đọc được app_meta: %v", err)
		return snapshot
	}
	for _, row := range rows {
		snapshot[row.Key] = row.Value
	}
	return snapshot
}
