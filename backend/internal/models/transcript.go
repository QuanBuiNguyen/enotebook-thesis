package models

import (
	"time"
)

type Transcript struct {
	ID           uint      `gorm:"primaryKey"`
	MeetingID    uint      `gorm:"not null"`
	Text         string    `gorm:"type:text"`
	RichText     string    `gorm:"type:text" json:"rich_text"`
	Segments     string    `gorm:"type:text"` // JSON
	Speakers     string    `gorm:"type:text"` // JSON
	OriginalText string    `gorm:"type:text"`
	CreatedAt    time.Time `gorm:"autoCreateTime"`
	UpdatedAt    time.Time `gorm:"autoUpdateTime"`
}

type Segment struct {
	Text       string  `json:"text"`
	Start      float64 `json:"start"`
	End        float64 `json:"end"`
	Speaker    string  `json:"speaker"`
	Confidence float64 `json:"confidence"`
}
