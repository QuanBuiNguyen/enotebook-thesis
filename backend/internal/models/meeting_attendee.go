package models

import "time"

// MeetingAttendee — người tham dự soạn sẵn trước cuộc họp.
// UserID nullable: cho phép khách ngoài hệ thống (chỉ cần tên).
type MeetingAttendee struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	MeetingID   uint      `gorm:"not null;index" json:"meeting_id"`
	DisplayName string    `gorm:"not null" json:"display_name"`
	UserID      *uint     `json:"user_id,omitempty"` // nil = khách mời ngoài
	SortOrder   int       `gorm:"default:0" json:"sort_order"`
	CreatedAt   time.Time `gorm:"autoCreateTime" json:"created_at"`
}

// TurnRecord — một lượt phát biểu (giữa 2 lần chuyển mic thủ công).
// TextSnapshot gom toàn bộ text đã nói trong turn để phục vụ tóm tắt per-turn.
type TurnRecord struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	MeetingID    uint      `gorm:"not null;index" json:"meeting_id"`
	AttendeeName string    `gorm:"not null" json:"attendee_name"`
	StartedAt    time.Time `gorm:"not null" json:"started_at"`
	EndedAt      time.Time `json:"ended_at"`
	TextSnapshot string    `gorm:"type:text" json:"text_snapshot"`
	SummaryText  string    `gorm:"type:text" json:"summary_text"` // phase 2: AI tóm tắt per-turn
	CreatedAt    time.Time `gorm:"autoCreateTime" json:"created_at"`
}
