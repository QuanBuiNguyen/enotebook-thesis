package services

import (
	"cohere-stt-backend/internal/models"
	"errors"
	"strings"

	"gorm.io/gorm"
)

type UserService struct {
	db          *gorm.DB
	authService *AuthService
}

func NewUserService(db *gorm.DB, authService *AuthService) *UserService {
	return &UserService{db: db, authService: authService}
}

func (s *UserService) Register(username, fullName, email, password, role string, orgID uint) (*models.User, error) {
	username = strings.TrimSpace(username)
	fullName = strings.TrimSpace(fullName)
	email = strings.TrimSpace(email)
	role = strings.TrimSpace(role)

	if username == "" || fullName == "" || password == "" {
		return nil, errors.New("username, fullname and password are required")
	}
	if role == "" {
		role = "member"
	}
	if role != "admin" && role != "member" {
		return nil, errors.New("invalid role")
	}
	if orgID == 0 {
		orgID = 1
	}

	hashedPassword, err := s.authService.HashPassword(password)
	if err != nil {
		return nil, err
	}
	user := &models.User{
		Username:       username,
		FullName:       fullName,
		Email:          email,
		Password:       hashedPassword,
		OrgID:          orgID,
		Role:           role,
		SessionVersion: 1,
	}
	if err := s.db.Create(user).Error; err != nil {
		return nil, err
	}
	s.db.Preload("Org").First(user, user.ID)
	return user, nil
}

// Login — lỗi trả về giống hệt nhau cho "không có user" và "sai mật khẩu" để
// không tiết lộ tài khoản nào tồn tại (W02).
func (s *UserService) Login(username, password string) (*models.User, error) {
	errInvalidCredentials := errors.New("invalid credentials")
	var user models.User
	if err := s.db.Preload("Org").Where("username = ?", username).First(&user).Error; err != nil {
		return nil, errInvalidCredentials
	}

	if !s.authService.CheckPasswordHash(password, user.Password) {
		return nil, errInvalidCredentials
	}

	return &user, nil
}
func (s *UserService) GetUsers() ([]models.User, error) {
	var users []models.User
	if err := s.db.Preload("Org").Find(&users).Error; err != nil {
		return nil, err
	}
	return users, nil
}

func (s *UserService) GetUser(id uint) (*models.User, error) {
	var user models.User
	if err := s.db.Preload("Org").First(&user, id).Error; err != nil {
		return nil, err
	}
	return &user, nil
}

func (s *UserService) UpdateUser(id uint, username, fullName, email, role string, orgID uint) (*models.User, error) {
	var user models.User
	if err := s.db.First(&user, id).Error; err != nil {
		return nil, err
	}
	username = strings.TrimSpace(username)
	fullName = strings.TrimSpace(fullName)
	email = strings.TrimSpace(email)
	role = strings.TrimSpace(role)
	if username == "" || fullName == "" {
		return nil, errors.New("username and fullname are required")
	}
	if role == "" {
		role = "member"
	}
	if role != "admin" && role != "member" {
		return nil, errors.New("invalid role")
	}
	if orgID == 0 {
		orgID = 1
	}
	roleChanged := user.Role != role
	user.Username = username
	user.FullName = fullName
	user.Email = email
	user.Role = role
	user.OrgID = orgID
	if roleChanged {
		// Đổi vai trò phải vô hiệu hoá token cũ (token đang mang quyền cũ).
		user.SessionVersion++
	}
	if err := s.db.Save(&user).Error; err != nil {
		return nil, err
	}
	s.db.Preload("Org").First(&user, user.ID)
	return &user, nil
}

func (s *UserService) GetOrgs() ([]models.Org, error) {
	var orgs []models.Org
	if err := s.db.Order("name ASC").Find(&orgs).Error; err != nil {
		return nil, err
	}
	return orgs, nil
}

func (s *UserService) DeleteUser(id uint) error {
	return s.db.Delete(&models.User{}, id).Error
}

func (s *UserService) ChangePassword(userID uint, oldPassword, newPassword string) error {
	var user models.User
	if err := s.db.First(&user, userID).Error; err != nil {
		return errors.New("user not found")
	}
	if !s.authService.CheckPasswordHash(oldPassword, user.Password) {
		return errors.New("mật khẩu cũ không đúng")
	}
	if len(newPassword) < 6 {
		return errors.New("mật khẩu mới phải có ít nhất 6 ký tự")
	}
	if oldPassword == newPassword {
		return errors.New("mật khẩu mới không được giống mật khẩu cũ")
	}
	hashed, err := s.authService.HashPassword(newPassword)
	if err != nil {
		return errors.New("không thể mã hoá mật khẩu")
	}
	// Đổi mật khẩu phải vô hiệu hoá mọi token cũ (kể cả token của kẻ đã chiếm
	// được phiên) và xoá cờ bắt đổi mật khẩu lần đầu (W02).
	return s.db.Model(&user).Updates(map[string]any{
		"password":             hashed,
		"session_version":      user.SessionVersion + 1,
		"must_change_password": false,
	}).Error
}
