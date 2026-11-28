package models

import "time"

type User struct {
	ID       uint   `gorm:"primaryKey"`
	Username string `gorm:"uniqueIndex;not null" json:"username"`
	FullName string `gorm:"not null;default:''" json:"full_name"`
	Email    string `gorm:"type:text" json:"email"`
	Password string `gorm:"not null" json:"-"`
	OrgID    uint   `gorm:"default:1" json:"org_id"`
	Org      Org    `gorm:"foreignKey:OrgID" json:"org"`
	Role     string `gorm:"default:'member'" json:"role"` // admin, member
	// SessionVersion — tăng mỗi khi mật khẩu/vai trò thay đổi (hoặc tài khoản bị
	// vô hiệu hoá). Token mang claim "sv"; middleware so với giá trị hiện tại nên
	// token cũ bị vô hiệu thật sự, không chỉ xoá ở trình duyệt (W02).
	SessionVersion int `gorm:"not null;default:1" json:"session_version"`
	// MustChangePassword — tài khoản bootstrap phải đổi mật khẩu ở lần đăng nhập
	// đầu tiên.
	MustChangePassword bool      `gorm:"not null;default:false" json:"must_change_password"`
	CreatedAt          time.Time `gorm:"autoCreateTime"`
	UpdatedAt          time.Time `gorm:"autoUpdateTime"`
}
