package services

import (
	"errors"
	"strings"
	"testing"

	"cohere-stt-backend/internal/models"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

// W02 — bootstrap quản trị và vòng đời phiên.
//
// Bản gốc: cài mới luôn có admin/admin, token 72h không thu hồi được (đổi mật
// khẩu/vai trò cũng không vô hiệu token cũ), và lỗi đăng nhập phân biệt "sai
// user" với "sai mật khẩu".

// setupIsolatedUserDB — DB riêng cho mỗi test: bootstrap đếm toàn bộ bảng users
// nên không dùng được DB in-memory chia sẻ giữa các test.
func setupIsolatedUserDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(uniqueTestDBName(t, "w02")), &gorm.Config{})
	if err != nil {
		t.Fatalf("mở db: %v", err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&models.User{}, &models.Org{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

func newAuthFixture(t *testing.T) (*gorm.DB, *AuthService, *UserService) {
	t.Helper()
	db := setupIsolatedUserDB(t)
	auth := NewAuthService("w02-test-secret")
	users := NewUserService(db, auth)
	auth.SetSessionLookup(func(userID uint) (int, bool, error) {
		var user models.User
		if err := db.Select("id", "session_version").First(&user, userID).Error; err != nil {
			return 0, false, err
		}
		return user.SessionVersion, true, nil
	})
	return db, auth, users
}

func TestGenerateBootstrapPassword(t *testing.T) {
	// Ngẫu nhiên nên không thể khẳng định một mẫu đơn lẻ có đủ loại ký tự; kiểm
	// bất biến trên nhiều mẫu để test không chập chờn.
	seenDigit, seenLower, seenUpper := false, false, false
	for i := 0; i < 50; i++ {
		pw, err := GenerateBootstrapPassword(20)
		if err != nil {
			t.Fatalf("sinh mật khẩu: %v", err)
		}
		if len(pw) != 20 {
			t.Fatalf("độ dài phải là 20, nhận %d (%q)", len(pw), pw)
		}
		for _, r := range pw {
			if !strings.ContainsRune(bootstrapPasswordAlphabet, r) {
				t.Fatalf("ký tự %q không thuộc bộ ký tự cho phép", r)
			}
			switch {
			case strings.ContainsRune("0123456789", r):
				seenDigit = true
			case r >= 'a' && r <= 'z':
				seenLower = true
			case r >= 'A' && r <= 'Z':
				seenUpper = true
			}
		}
	}
	if !seenDigit || !seenLower || !seenUpper {
		t.Errorf("bộ ký tự phải trộn số, chữ thường và chữ hoa (digit=%v lower=%v upper=%v)", seenDigit, seenLower, seenUpper)
	}

	a, _ := GenerateBootstrapPassword(20)
	b, _ := GenerateBootstrapPassword(20)
	if a == b {
		t.Error("hai lần sinh phải khác nhau")
	}
	short, _ := GenerateBootstrapPassword(4)
	if len(short) < 12 {
		t.Errorf("độ dài tối thiểu 12, nhận %d", len(short))
	}
}

func TestEnsureBootstrapAdmin_FreshInstallUsesRandomPassword(t *testing.T) {
	db := setupIsolatedUserDB(t)
	auth := NewAuthService("w02-test-secret")
	users := NewUserService(db, auth)

	result, err := EnsureBootstrapAdmin(db, users, "")
	if err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	if !result.Created {
		t.Fatal("cài mới phải tạo tài khoản quản trị")
	}
	if result.Password == "" {
		t.Fatal("phải trả mật khẩu ngẫu nhiên để ghi log một lần")
	}
	if result.Password == "admin" || len(result.Password) < 12 {
		t.Errorf("mật khẩu bootstrap không được là mặc định/yếu: %q", result.Password)
	}

	var admin models.User
	if err := db.Where("username = ?", "admin").First(&admin).Error; err != nil {
		t.Fatalf("không thấy tài khoản admin: %v", err)
	}
	if admin.Role != "admin" || admin.OrgID != 1 {
		t.Errorf("admin phải là role admin, org 1: %+v", admin)
	}
	if !admin.MustChangePassword {
		t.Error("tài khoản bootstrap phải bị bắt đổi mật khẩu ở lần đăng nhập đầu")
	}
	if !auth.CheckPasswordHash(result.Password, admin.Password) {
		t.Error("mật khẩu trả về phải đăng nhập được")
	}
	if auth.CheckPasswordHash("admin", admin.Password) {
		t.Error("mật khẩu 'admin' không được còn dùng được")
	}
	if admin.SessionVersion != 1 {
		t.Errorf("phiên bản phiên khởi tạo phải là 1, nhận %d", admin.SessionVersion)
	}
}

func TestEnsureBootstrapAdmin_UpgradeKeepsExistingAccount(t *testing.T) {
	db := setupIsolatedUserDB(t)
	auth := NewAuthService("w02-test-secret")
	users := NewUserService(db, auth)

	if _, err := EnsureBootstrapAdmin(db, users, "MatKhauVanHanh2026!"); err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	var before models.User
	db.Where("username = ?", "admin").First(&before)

	// Chạy lại (mô phỏng khởi động lại / nâng cấp): không được tạo thêm, không
	// được ghi đè mật khẩu đang dùng.
	result, err := EnsureBootstrapAdmin(db, users, "MatKhauKhacHan2026!")
	if err != nil {
		t.Fatalf("bootstrap lần 2: %v", err)
	}
	if result.Created {
		t.Error("đã có người dùng thì không được tạo lại tài khoản quản trị")
	}
	var after models.User
	db.Where("username = ?", "admin").First(&after)
	if after.Password != before.Password || after.ID != before.ID {
		t.Error("mật khẩu hiện có bị ghi đè khi nâng cấp")
	}
	if !auth.CheckPasswordHash("MatKhauVanHanh2026!", after.Password) {
		t.Error("mật khẩu ban đầu phải còn hiệu lực")
	}
}

func TestEnsureBootstrapAdmin_RejectsWeakOperatorPassword(t *testing.T) {
	db := setupIsolatedUserDB(t)
	users := NewUserService(db, NewAuthService("w02-test-secret"))

	if _, err := EnsureBootstrapAdmin(db, users, "admin123"); !errors.Is(err, ErrBootstrapPasswordTooWeak) {
		t.Fatalf("mật khẩu vận hành ngắn phải bị từ chối, nhận %v", err)
	}
	var n int64
	db.Model(&models.User{}).Count(&n)
	if n != 0 {
		t.Errorf("không được tạo tài khoản khi mật khẩu bị từ chối, có %d", n)
	}
}

func TestVerifyTokenWithSession_RevokedAfterPasswordOrRoleChange(t *testing.T) {
	db, auth, users := newAuthFixture(t)

	user, err := users.Register("w02-user-1", "Người dùng W02", "", "MatKhauBanDau1!", "member", 1)
	if err != nil {
		t.Fatalf("đăng ký: %v", err)
	}
	token, err := auth.GenerateToken(user.ID, user.Username, user.Role, user.OrgID)
	if err != nil {
		t.Fatalf("phát token: %v", err)
	}
	if _, err := auth.VerifyTokenWithSession(token); err != nil {
		t.Fatalf("token mới phải hợp lệ: %v", err)
	}

	// Đổi mật khẩu ⇒ token cũ chết.
	if err := users.ChangePassword(user.ID, "MatKhauBanDau1!", "MatKhauMoi2!"); err != nil {
		t.Fatalf("đổi mật khẩu: %v", err)
	}
	if _, err := auth.VerifyTokenWithSession(token); err == nil {
		t.Fatal("token cũ phải bị vô hiệu sau khi đổi mật khẩu")
	}
	var after models.User
	db.First(&after, user.ID)
	if after.MustChangePassword {
		t.Error("đổi mật khẩu xong phải xoá cờ bắt đổi mật khẩu")
	}

	// Token phát sau khi đổi mật khẩu dùng được.
	fresh, _ := auth.GenerateToken(after.ID, after.Username, after.Role, after.OrgID)
	if _, err := auth.VerifyTokenWithSession(fresh); err != nil {
		t.Fatalf("token mới phải hợp lệ: %v", err)
	}

	// Đổi vai trò ⇒ token đang dùng chết tiếp.
	if _, err := users.UpdateUser(after.ID, after.Username, after.FullName, after.Email, "admin", 1); err != nil {
		t.Fatalf("đổi vai trò: %v", err)
	}
	if _, err := auth.VerifyTokenWithSession(fresh); err == nil {
		t.Fatal("token cũ phải bị vô hiệu sau khi đổi vai trò")
	}

	// Xoá tài khoản ⇒ token không dùng lại được (không cần bảng session riêng).
	latest, _ := auth.GenerateToken(after.ID, after.Username, "admin", 1)
	if _, err := auth.VerifyTokenWithSession(latest); err != nil {
		t.Fatalf("token vừa phát phải hợp lệ: %v", err)
	}
	if err := users.DeleteUser(after.ID); err != nil {
		t.Fatalf("xoá user: %v", err)
	}
	if _, err := auth.VerifyTokenWithSession(latest); err == nil {
		t.Fatal("token của tài khoản đã xoá phải bị từ chối")
	}
}

func TestVerifyTokenWithSession_LegacyTokenStillAccepted(t *testing.T) {
	db, auth, users := newAuthFixture(t)

	user, err := users.Register("w02-user-legacy", "Người dùng cũ", "", "MatKhauCu12345!", "member", 1)
	if err != nil {
		t.Fatalf("đăng ký: %v", err)
	}

	// Token phát bởi phiên bản cũ (không có hook phiên ⇒ không có claim "sv").
	legacyAuth := NewAuthService("w02-test-secret")
	legacyToken, err := legacyAuth.GenerateToken(user.ID, user.Username, user.Role, user.OrgID)
	if err != nil {
		t.Fatalf("phát token cũ: %v", err)
	}
	if _, err := auth.VerifyTokenWithSession(legacyToken); err != nil {
		t.Fatalf("token cũ phải được chấp nhận trong cửa sổ nâng cấp: %v", err)
	}

	// Nhưng tài khoản đã bị xoá thì token cũ cũng không dùng được.
	if err := db.Delete(&models.User{}, user.ID).Error; err != nil {
		t.Fatalf("xoá user: %v", err)
	}
	if _, err := auth.VerifyTokenWithSession(legacyToken); err == nil {
		t.Fatal("token cũ của tài khoản đã xoá phải bị từ chối")
	}
}

func TestLogin_DoesNotRevealWhichCredentialIsWrong(t *testing.T) {
	_, _, users := newAuthFixture(t)

	if _, err := users.Register("w02-login-user", "Người dùng", "", "MatKhauDung123!", "member", 1); err != nil {
		t.Fatalf("đăng ký: %v", err)
	}
	_, errUnknown := users.Login("khong-ton-tai-w02", "MatKhauDung123!")
	_, errWrongPassword := users.Login("w02-login-user", "sai-mat-khau")

	if errUnknown == nil || errWrongPassword == nil {
		t.Fatal("cả hai trường hợp phải lỗi")
	}
	if errUnknown.Error() != errWrongPassword.Error() {
		t.Errorf("lỗi phải giống nhau để không lộ tài khoản: %q vs %q",
			errUnknown.Error(), errWrongPassword.Error())
	}
}
