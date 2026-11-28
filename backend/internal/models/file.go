package models

import "time"

type File struct {
	ID        uint      `gorm:"primaryKey"`
	Filename  string    `gorm:"not null"`
	Path      string    `gorm:"not null"`
	MeetingID uint      `gorm:"not null"`
	CreatedAt time.Time `gorm:"autoCreateTime"`
}
