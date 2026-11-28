package models

import "time"

type MeetingAISummary struct {
	ID        uint   `gorm:"primaryKey" json:"id"`
	MeetingID uint   `gorm:"not null;uniqueIndex" json:"meeting_id"`
	UserID    uint   `gorm:"not null;index" json:"user_id"`
	Model     string `gorm:"type:text" json:"model"`
	// ProviderID — endpoint AI thực sự đã sinh ra biên bản này (W07).
	ProviderID uint `gorm:"index" json:"provider_id"`
	// W08: biên bản thuộc phiên bản transcript nào, và trạng thái duyệt tách hẳn
	// khỏi trạng thái job (job xong không có nghĩa là đã duyệt).
	TranscriptRevision int       `json:"transcript_revision"`
	ReviewStatus       string    `gorm:"size:24;index" json:"review_status"`
	UnverifiedQuotes   int       `json:"unverified_quotes"`
	RejectedCitations  int       `json:"rejected_citations"`
	TranscriptHash     string    `gorm:"type:text" json:"transcript_hash"`
	Overview           string    `gorm:"type:text" json:"overview"`
	KeyPointsJSON      string    `gorm:"type:text" json:"-"`
	DecisionsJSON      string    `gorm:"type:text" json:"-"`
	ActionItemsJSON    string    `gorm:"type:text" json:"-"`
	CitationsJSON      string    `gorm:"type:text" json:"-"`
	CreatedAt          time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt          time.Time `gorm:"autoUpdateTime" json:"updated_at"`
}
