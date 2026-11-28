package models

import "time"

// Folder — thư mục cá nhân để tổ chức cuộc họp (W12, phần tổ chức dữ liệu).
//
// Phạm vi: thư mục thuộc MỘT người dùng. Đây là bước đầu của "folder/project":
// chưa có chia sẻ/ACL, nên tuyệt đối không đổi quy tắc nhìn thấy cuộc họp hiện có
// (chủ sở hữu + admin trong tổ chức). Xoá thư mục KHÔNG xoá cuộc họp: chỉ bỏ gán.
type Folder struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	UserID    uint      `gorm:"not null;index" json:"user_id"`
	OrgID     uint      `gorm:"index" json:"org_id"`
	Name      string    `gorm:"size:120;not null" json:"name"`
	CreatedAt time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt time.Time `gorm:"autoUpdateTime" json:"updated_at"`
}

func (Folder) TableName() string { return "folders" }

// FolderSummary — thư mục kèm số cuộc họp đang xếp trong đó (chỉ đếm cuộc họp
// người gọi được thấy và chưa nằm trong thùng rác).
type FolderSummary struct {
	Folder
	MeetingCount int64 `json:"meeting_count"`
}
