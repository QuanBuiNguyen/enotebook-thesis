package models

import "time"

type MeetingNote struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	MeetingID uint      `gorm:"not null;index" json:"meeting_id"`
	UserID    uint      `gorm:"not null;index" json:"user_id"`
	Timestamp float64   `gorm:"not null" json:"timestamp"`
	Content   string    `gorm:"type:text" json:"content"`
	CreatedAt time.Time `gorm:"autoCreateTime" json:"created_at"`
}
