package services

import (
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"strings"

	"cohere-stt-backend/internal/models"
	"gorm.io/gorm"
)

// W02 — bootstrap quản trị.
//
// Bản gốc tạo sẵn tài khoản admin/admin ở mọi cài đặt mới, và tài khoản này vẫn
// đăng nhập được cho tới khi có người đổi mật khẩu. Ở đây:
//   - mật khẩu bootstrap lấy từ kênh vận hành (ADMIN_BOOTSTRAP_PASSWORD) nếu có;
//   - nếu không, sinh mật khẩu ngẫu nhiên và trả về để nơi gọi ghi log MỘT LẦN;
//   - tài khoản bootstrap bị đánh dấu phải đổi mật khẩu ở lần đăng nhập đầu;
//   - cài đặt đã có người dùng thì KHÔNG tạo lại, KHÔNG ghi đè mật khẩu hiện có.

// ErrBootstrapPasswordTooWeak — mật khẩu vận hành đưa vào quá ngắn để dùng.
var ErrBootstrapPasswordTooWeak = errors.New("mật khẩu bootstrap phải có ít nhất 12 ký tự")

const bootstrapPasswordAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789!@#%^&*-_=+"

// GenerateBootstrapPassword sinh mật khẩu ngẫu nhiên bằng crypto/rand.
func GenerateBootstrapPassword(length int) (string, error) {
	if length < 12 {
		length = 12
	}
	max := big.NewInt(int64(len(bootstrapPasswordAlphabet)))
	var sb strings.Builder
	for i := 0; i < length; i++ {
		idx, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		sb.WriteByte(bootstrapPasswordAlphabet[idx.Int64()])
	}
	return sb.String(), nil
}

// BootstrapAdminResult — kết quả bảo đảm tài khoản quản trị đầu tiên.
type BootstrapAdminResult struct {
	Created bool
	// Password chỉ có giá trị khi Created = true: nơi gọi phải ghi log một lần
	// (hoặc chuyển cho kênh vận hành) rồi không lưu ở đâu khác.
	Password string
}

// EnsureBootstrapAdmin bảo đảm có tài khoản quản trị đầu tiên.
//
// users rỗng ⇒ tạo admin với mật khẩu do vận hành cung cấp hoặc mật khẩu ngẫu
// nhiên, kèm cờ must_change_password. users đã có ⇒ không làm gì (nâng cấp giữ
// nguyên tài khoản và mật khẩu hiện có).
func EnsureBootstrapAdmin(db *gorm.DB, userService *UserService, bootstrapPassword string) (BootstrapAdminResult, error) {
	var count int64
	if err := db.Model(&models.User{}).Count(&count).Error; err != nil {
		return BootstrapAdminResult{}, err
	}
	if count > 0 {
		return BootstrapAdminResult{}, nil
	}

	password := strings.TrimSpace(bootstrapPassword)
	generated := false
	if password == "" {
		var err error
		password, err = GenerateBootstrapPassword(20)
		if err != nil {
			return BootstrapAdminResult{}, fmt.Errorf("không sinh được mật khẩu bootstrap: %w", err)
		}
		generated = true
	} else if len(password) < 12 {
		return BootstrapAdminResult{}, ErrBootstrapPasswordTooWeak
	}

	user, err := userService.Register("admin", "Quản trị hệ thống", "", password, "admin", 1)
	if err != nil {
		return BootstrapAdminResult{}, fmt.Errorf("không tạo được tài khoản quản trị: %w", err)
	}
	if err := db.Model(&models.User{}).Where("id = ?", user.ID).
		Update("must_change_password", true).Error; err != nil {
		return BootstrapAdminResult{}, err
	}

	result := BootstrapAdminResult{Created: true}
	if generated {
		result.Password = password
	}
	return result, nil
}
