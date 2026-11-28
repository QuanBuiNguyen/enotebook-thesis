package models

import "time"

type Translation struct {
	ID         uint      `gorm:"primaryKey"`
	UserID     uint      `gorm:"not null;index"`
	SourceLang string    `gorm:"size:10;default:'auto'"`
	Mode       string    `gorm:"size:10;default:'online'"` // online, offline
	InputType  string    `gorm:"size:10;default:'text'"`   // text, image
	SourceText string    `gorm:"type:text"`
	ResultText string    `gorm:"type:text"`
	CreatedAt  time.Time `gorm:"autoCreateTime"`
}
