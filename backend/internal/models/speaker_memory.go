package models

import "time"

type SpeakerProfile struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	OrgID       uint      `gorm:"not null;index" json:"org_id"`
	DisplayName string    `gorm:"not null;index" json:"display_name"`
	CreatedBy   uint      `gorm:"not null" json:"created_by"`
	CreatedAt   time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt   time.Time `gorm:"autoUpdateTime" json:"updated_at"`
}

type SpeakerEmbedding struct {
	ID              uint           `gorm:"primaryKey" json:"id"`
	ProfileID       uint           `gorm:"not null;index" json:"profile_id"`
	Profile         SpeakerProfile `gorm:"foreignKey:ProfileID" json:"profile"`
	OrgID           uint           `gorm:"not null;index" json:"org_id"`
	SourceMeetingID uint           `gorm:"index" json:"source_meeting_id"`
	SourceLabel     string         `gorm:"type:text" json:"source_label"`
	VectorJSON      string         `gorm:"type:text;not null" json:"-"`
	Dimensions      int            `gorm:"not null" json:"dimensions"`
	CreatedAt       time.Time      `gorm:"autoCreateTime" json:"created_at"`
}
