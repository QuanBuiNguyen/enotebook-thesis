package models

import "time"

// CleanupTask — hàng đợi công việc dọn dẹp bền vững (W03).
//
// Xoá bản ghi trong transaction chỉ là một nửa của việc xoá: file trên đĩa có
// thể đang bị giữ, mất mạng, hoặc quyền sai. Thay vì xoá file ngay trong
// request (thất bại thì mất dấu), mỗi file cần dọn được ghi thành một dòng ở
// đây TRONG CÙNG transaction với việc xoá dữ liệu; worker sẽ thử lại nhiều lần
// cho tới khi xong. Nhờ vậy: commit thành công ⇒ không bao giờ quên file, và
// lỗi tạm thời không làm hỏng request.
type CleanupTask struct {
	ID uint `gorm:"primaryKey" json:"id"`
	// Kind — loại công việc, hiện chỉ có "file".
	Kind string `gorm:"not null;index" json:"kind"`
	// Path — đường dẫn tuyệt đối cần xoá.
	Path string `gorm:"not null" json:"path"`
	// MeetingID — cuộc họp đã sinh ra công việc này (để truy vết).
	MeetingID uint `gorm:"index" json:"meeting_id"`
	// Attempts — số lần đã thử; kèm LastError để nhìn thấy thất bại kéo dài.
	Attempts  int       `gorm:"not null;default:0" json:"attempts"`
	LastError string    `gorm:"type:text" json:"last_error"`
	NextRunAt time.Time `gorm:"not null;index" json:"next_run_at"`
	// CompletedAt — nil khi còn chờ; có giá trị khi đã dọn xong (kể cả file
	// vốn đã không còn).
	CompletedAt *time.Time `gorm:"index" json:"completed_at,omitempty"`
	CreatedAt   time.Time  `gorm:"autoCreateTime" json:"created_at"`
}

// TableName giữ tên bảng ngắn, khớp quy ước các bảng khác của dự án.
func (CleanupTask) TableName() string { return "cleanup_tasks" }
