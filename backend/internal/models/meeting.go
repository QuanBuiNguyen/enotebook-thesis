package models

import (
	"time"

	"gorm.io/gorm"
)

type Meeting struct {
	ID            uint      `gorm:"primaryKey"`
	Title         string    `gorm:"not null"`
	Description   string    `gorm:"type:text"`
	StartTime     time.Time `gorm:"not null"`
	EndTime       time.Time
	UserID        uint   `gorm:"not null"`
	Status        string `gorm:"default:'pending'"`                                // pending, processing, completed
	Source        string `gorm:"default:'meeting';type:varchar(20)" json:"source"` // meeting, file_upload
	TaskID        string `gorm:"size:255"`                                         // ID of the task in Python ASR
	TaskError     string `gorm:"type:text"`
	TaskProgress  float64
	TaskStartedAt *time.Time
	TaskCheckedAt *time.Time
	CreatedAt     time.Time `gorm:"autoCreateTime"`
	UpdatedAt     time.Time `gorm:"autoUpdateTime"`

	// W12 — xoá mềm: cuộc họp vào thùng rác và khôi phục được. Mọi truy vấn GORM
	// thường tự loại deleted_at IS NOT NULL; chỉ purge (và màn thùng rác) dùng
	// Unscoped(). Dữ liệu con và file KHÔNG bị đụng khi vào thùng rác.
	// W12 — thư mục cá nhân chứa cuộc họp (nil = chưa xếp). Xoá thư mục chỉ bỏ
	// gán, không đụng dữ liệu cuộc họp.
	FolderID *uint `gorm:"index" json:"folder_id,omitempty"`

	// AIAutoOff — cờ do NGƯỜI quyết định cho riêng cuộc họp này: tắt đường tóm tắt
	// TỰ ĐỘNG. Chụp từ mặc định của đơn vị LÚC TẠO (sau đó mặc định đổi cũng không
	// làm đổi cuộc họp đã tạo). Nút tóm tắt thủ công KHÔNG bị cờ này cai.
	AIAutoOff bool `gorm:"not null;default:false" json:"ai_auto_off"`

	DeletedAt    gorm.DeletedAt `gorm:"index" json:"deleted_at,omitempty"`
	DeletedBy    uint           `json:"deleted_by,omitempty"`
	DeleteReason string         `gorm:"type:text" json:"delete_reason,omitempty"`
}

type Speaker struct {
	ID        uint   `gorm:"primaryKey"`
	MeetingID uint   `gorm:"not null"`
	Label     string `gorm:"not null"` // e.g. "SPEAKER_1"
	Name      string `gorm:"not null"` // e.g. "Nguyễn Văn A"
}
