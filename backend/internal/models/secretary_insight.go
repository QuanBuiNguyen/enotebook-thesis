package models

import "time"

// SecretaryInsight — cảnh báo/gợi ý điều hành do AI thư ký đưa ra realtime
// dựa trên các turn summaries đã có. Kind: no_action_items | repetition |
// time_check | agenda_hint.
type SecretaryInsight struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	MeetingID uint      `gorm:"not null;index" json:"meeting_id"`
	Kind      string    `gorm:"not null" json:"kind"`
	Text      string    `gorm:"type:text;not null" json:"text"`
	CreatedAt time.Time `gorm:"autoCreateTime" json:"created_at"`
}
