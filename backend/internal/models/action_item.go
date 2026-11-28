package models

import (
	"strings"
	"time"
)

// W12 — nguồn của một trường trên việc được giao.
const (
	// ActionSourceAI — do máy trích xuất, người dùng chưa xác nhận.
	ActionSourceAI = "ai"
	// ActionSourceHuman — do người dùng nhập/sửa: không đường tự động nào ghi đè.
	ActionSourceHuman = "human"
	// ActionSourceLegacy — dữ liệu cũ dạng chữ, cần người dùng xác nhận.
	ActionSourceLegacy = "legacy"
	// ActionSourceUnknown — chưa xác định (khác với "chưa ai đụng tới").
	ActionSourceUnknown = "unknown"
)

// ActionUnknownText — giá trị "chưa rõ" mà đường trích xuất cũ ghi vào; coi là chưa
// xác định, không phải một cái tên.
const ActionUnknownText = "Chưa rõ"

// ClassifyLegacyActionValue — phân loại giá trị chữ cũ của người phụ trách/hạn.
// Rỗng và "Chưa rõ" là CHƯA XÁC ĐỊNH; còn lại là dữ liệu cũ chờ người dùng xác nhận
// (legacy). Hệ thống không đoán ngày từ chuỗi.
func ClassifyLegacyActionValue(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" || trimmed == ActionUnknownText {
		return ActionSourceUnknown
	}
	return ActionSourceLegacy
}

type ActionItem struct {
	ID        uint   `gorm:"primaryKey" json:"id"`
	MeetingID uint   `gorm:"not null;index" json:"meeting_id"`
	UserID    uint   `gorm:"not null;index" json:"user_id"`
	Text      string `gorm:"type:text;not null" json:"text"`
	Assignee  string `json:"assignee"`
	Due       string `json:"due"`

	// W12 — người phụ trách liên kết tài khoản thật. nil = chưa gắn tài khoản;
	// Assignee vẫn giữ tên dạng chữ để hiển thị và cho khách ngoài hệ thống.
	AssigneeID *uint `gorm:"index" json:"assignee_id,omitempty"`
	// AssigneeSource: ai | human | legacy | unknown — nguồn quyết định máy có được
	// ghi đè hay không: dữ liệu do NGƯỜI sửa thì không bị ghi đè.
	AssigneeSource string `gorm:"size:16;not null;default:'unknown'" json:"assignee_source"`

	// DueAt — hạn có kiểu, lưu theo UTC; nil = chưa xác định. KHÔNG suy đoán hạn từ
	// chuỗi cũ (xem DueLegacy).
	DueAt       *time.Time `gorm:"index" json:"due_at,omitempty"`
	DueTimezone string     `gorm:"size:64" json:"due_timezone,omitempty"`
	// DueSource: ai | human | legacy | unknown.
	DueSource string `gorm:"size:16;not null;default:'unknown'" json:"due_source"`
	// DueLegacy — nguyên văn chuỗi hạn của dữ liệu cũ, chỉ để hiển thị ở trạng thái
	// "legacy" cho tới khi người dùng xác nhận; không diễn giải thành ngày.
	DueLegacy string    `gorm:"type:text" json:"due_legacy,omitempty"`
	Done      bool      `gorm:"default:false" json:"done"`
	CreatedAt time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt time.Time `gorm:"autoUpdateTime" json:"updated_at"`
}
