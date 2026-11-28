package models

import "time"

// APIKey — khoá cho hệ thống NGOÀI gọi endpoint `/api/v1/transcribe`.
//
// Chỉ lưu BĂM SHA-256 của khoá; khoá gốc hiện đúng một lần lúc tạo. Thu hồi = đặt
// RevokedAt (giữ dòng để còn vết), và vì mọi request đều tra DB nên hiệu lực tức thì.
type APIKey struct {
	ID         uint       `gorm:"primaryKey" json:"id"`
	Name       string     `gorm:"size:120;not null" json:"name"`
	Prefix     string     `gorm:"size:16" json:"prefix"`
	KeyHash    string     `gorm:"uniqueIndex;size:64;not null" json:"-"`
	OrgID      uint       `json:"org_id"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
	RevokedAt  *time.Time `json:"revoked_at"`
}
