package models

import "time"

// UIClickStat — đếm lượt bấm trên giao diện, phục vụ MỘT quyết định: nút nào đang được
// dùng thật để biết cái gì xứng đáng đứng ngoài menu ở màn chi tiết.
//
// Bảng này là DỤNG CỤ TẠM, có hạn: chỉ ghi trong 7 ngày kể từ lúc bật (xem
// handlers.ClickLogUntil). Hết hạn thì endpoint trả 410 và giao diện tự thôi gửi.
// Quyết định xong thì xoá bảng — không giữ dữ liệu hành vi lâu hơn việc cần nó.
type UIClickStat struct {
	Key     string    `gorm:"primaryKey;size:64;column:button_key" json:"key"`
	Count   int       `gorm:"not null;default:0" json:"count"`
	FirstAt time.Time `json:"first_at"`
	LastAt  time.Time `json:"last_at"`
}
