package models

import "time"

// AppMeta — khoá/giá trị mô tả bản đang chạy (W00, finding F-W00-03).
//
// Vì sao cần: trước đây không có chỗ nào trả lời được "máy chủ đang chạy bản nào, lược đồ CSDL ở
// mức nào". Image backend nhiều tầng nên mã nguồn KHÔNG còn trong container cuối — không thể suy
// từ đĩa, chỉ có thể hỏi chính ứng dụng đang chạy.
type AppMeta struct {
	Key       string    `gorm:"primaryKey;size:64" json:"key"`
	Value     string    `gorm:"size:512" json:"value"`
	UpdatedAt time.Time `json:"updated_at"`
}
