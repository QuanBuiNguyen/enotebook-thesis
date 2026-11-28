package models

import "time"

type Correction struct {
	ID            uint      `gorm:"primaryKey"`
	TranscriptID  uint      `gorm:"not null"`
	OriginalText  string    `gorm:"type:text"`
	CorrectedText string    `gorm:"type:text"`
	SegmentIndex  *int      `json:"segment_index,omitempty"`
	Speaker       string    `gorm:"size:128" json:"speaker,omitempty"`
	Start         *float64  `json:"start,omitempty"`
	End           *float64  `json:"end,omitempty"`
	ErrorType     string    `gorm:"size:64" json:"error_type,omitempty"`
	DeltaChars    int       `json:"delta_chars"`
	DeltaWords    int       `json:"delta_words"`
	WER           float64   `json:"wer"`
	CER           float64   `json:"cer"`
	CreatedAt     time.Time `gorm:"autoCreateTime"`
}
