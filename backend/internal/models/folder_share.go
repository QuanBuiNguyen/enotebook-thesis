package models

import "time"

// W12 (phần chia sẻ) — chia sẻ thư mục cho người khác trong cùng tổ chức.
//
// Ba mức quyền, tăng dần: view < comment < edit. `edit` mới cho phép thay đổi dữ
// liệu cuộc họp; `view` chỉ đọc (kể cả tìm kiếm/trích đoạn/biên bản/xuất).
// Thu hồi = xoá dòng ở đây, và vì mọi truy vấn đều đọc DB nên hiệu lực tức thì.
const (
	FolderPermissionView    = "view"
	FolderPermissionComment = "comment"
	FolderPermissionEdit    = "edit"
)

// FolderPermissionRank — so sánh mức quyền; giá trị lạ xếp thấp nhất (không nới
// quyền khi dữ liệu bẩn).
func FolderPermissionRank(permission string) int {
	switch permission {
	case FolderPermissionEdit:
		return 3
	case FolderPermissionComment:
		return 2
	case FolderPermissionView:
		return 1
	default:
		return 0
	}
}

// FolderPermissionValid — mức quyền có được chấp nhận khi ghi vào DB hay không.
func FolderPermissionValid(permission string) bool {
	return FolderPermissionRank(permission) > 0
}

type FolderShare struct {
	ID       uint `gorm:"primaryKey" json:"id"`
	FolderID uint `gorm:"not null;uniqueIndex:idx_folder_share_user" json:"folder_id"`
	UserID   uint `gorm:"not null;uniqueIndex:idx_folder_share_user" json:"user_id"`
	// Permission: view | comment | edit.
	Permission string `gorm:"size:16;not null;default:'view'" json:"permission"`
	// GrantedBy — ai đã chia sẻ (để truy vết khi thu hồi/đổi mức).
	GrantedBy uint      `json:"granted_by"`
	CreatedAt time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt time.Time `gorm:"autoUpdateTime" json:"updated_at"`
}

func (FolderShare) TableName() string { return "folder_shares" }

// FolderShareView — dòng chia sẻ kèm tên người được chia sẻ để hiển thị.
type FolderShareView struct {
	FolderShare
	Username string `json:"username"`
	FullName string `json:"full_name"`
}

// SharedFolderView — thư mục NGƯỜI KHÁC chia sẻ cho người đang xem.
//
// Vì sao cần kiểu riêng thay vì dùng lại FolderSummary: giao diện phải nói được "thư mục này
// của ai, tôi có quyền gì" — nếu chỉ trả về Folder thì cây thư mục sẽ trộn thư mục của mình
// với thư mục người khác chia sẻ, và người dùng không biết vì sao mình thấy nó.
type SharedFolderView struct {
	Folder
	OwnerUsername string `json:"owner_username"`
	OwnerName     string `json:"owner_name"`
	Permission    string `json:"permission"`
	MeetingCount  int64  `json:"meeting_count"`
}
