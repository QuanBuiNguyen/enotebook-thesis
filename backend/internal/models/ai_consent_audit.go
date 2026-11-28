package models

import "time"

// AIConsentAudit — vết kiểm của công tắc "tóm tắt tự động", bốn trường theo yêu cầu:
//
//	1. AI           — ActorID + ActorName (tên chụp tại thời điểm bấm, người đổi tên
//	                  sau này không làm sai lịch sử)
//	2. lúc nào      — At
//	3. cuộc họp     — MeetingID (kèm OrgID để lọc theo đơn vị)
//	4. trạng thái job khi bật/tắt — JobState: none | pending | done | failed
//
// Cố ý KHÔNG lưu nội dung cuộc họp, không lưu prompt: vết kiểm chỉ trả lời "ai đổi
// quyết định gửi dữ liệu đi, lúc nào, khi job đang ở đâu".
type AIConsentAudit struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	OrgID     uint      `gorm:"index" json:"org_id"`
	MeetingID uint      `gorm:"index" json:"meeting_id"`
	ActorID   uint      `json:"actor_id"`
	ActorName string    `gorm:"size:128" json:"actor_name"`
	Enabled   bool      `json:"enabled"`   // true = bật tóm tắt tự động
	JobState  string    `gorm:"size:16" json:"job_state"`
	At        time.Time `gorm:"autoCreateTime;index" json:"at"`
}
