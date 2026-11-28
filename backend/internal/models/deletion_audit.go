package models

import "time"

// W12 — nhật ký xoá/khôi phục/xoá vĩnh viễn.
//
// Mỗi thao tác lên thùng rác đều để lại một dòng: ai làm, khi nào, vì sao. Không
// có bảng này thì "purge theo lịch" là việc không truy nguyên được — đúng thứ
// W12 yêu cầu phải có audit.
type DeletionAudit struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	MeetingID uint      `gorm:"index;not null" json:"meeting_id"`
	ActorID   uint      `gorm:"index" json:"actor_id"`
	Action    string    `gorm:"size:16;index;not null" json:"action"` // trash | restore | purge
	Reason    string    `gorm:"type:text" json:"reason"`
	Detail    string    `gorm:"type:text" json:"detail"`
	CreatedAt time.Time `gorm:"index" json:"created_at"`
}

func (DeletionAudit) TableName() string { return "deletion_audits" }
