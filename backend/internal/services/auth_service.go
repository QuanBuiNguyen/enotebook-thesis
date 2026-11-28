package services

import (
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

type AuthService struct {
	secretKey []byte
	// sessionLookup — đọc phiên bản phiên hiện tại của user từ DB. Có hook này thì
	// token mang claim "sv" và được đối chiếu khi xác thực, nhờ đó đổi mật khẩu /
	// đổi vai trò / xoá tài khoản là vô hiệu hoá token cũ thật sự (W02).
	sessionLookup func(userID uint) (sessionVersion int, active bool, err error)
}

func NewAuthService(secret string) *AuthService {
	return &AuthService{secretKey: []byte(secret)}
}

// SetSessionLookup — main.go nối vào DB; test không nối thì bỏ qua kiểm tra.
func (s *AuthService) SetSessionLookup(fn func(userID uint) (int, bool, error)) {
	s.sessionLookup = fn
}

func (s *AuthService) HashPassword(password string) (string, error) {
	bytes, err := bcrypt.GenerateFromPassword([]byte(password), 14)
	return string(bytes), err
}

func (s *AuthService) CheckPasswordHash(password, hash string) bool {
	err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
	return err == nil
}

func (s *AuthService) GenerateToken(userID uint, username, role string, orgID uint) (string, error) {
	claims := jwt.MapClaims{
		"user_id":  userID,
		"username": username,
		"role":     role,
		"org_id":   orgID,
		"exp":      time.Now().Add(time.Hour * 72).Unix(),
	}

	// Gắn phiên bản phiên tại thời điểm phát token để sau này đối chiếu được.
	if s.sessionLookup != nil {
		if version, active, err := s.sessionLookup(userID); err == nil && active {
			claims["sv"] = version
		}
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(s.secretKey)
}

// VerifyTokenWithSession — xác thực chữ ký/hạn rồi đối chiếu phiên bản phiên với
// DB. Token cũ (không có claim "sv") vẫn được chấp nhận để không khoá người dùng
// ngay sau khi nâng cấp; token có "sv" lệch với DB thì bị từ chối.
func (s *AuthService) VerifyTokenWithSession(tokenString string) (jwt.MapClaims, error) {
	claims, err := s.VerifyToken(tokenString)
	if err != nil {
		return nil, err
	}
	if s.sessionLookup == nil {
		return claims, nil
	}

	userID, ok := claimUint(claims["user_id"])
	if !ok {
		return nil, errors.New("token thiếu thông tin người dùng")
	}
	rawVersion, hasVersion := claims["sv"]
	version, ok := claimUint(rawVersion)
	if !hasVersion || !ok {
		// Token phát trước khi bật kiểm tra phiên: chấp nhận trong cửa sổ rollback,
		// nhưng vẫn phải xác nhận tài khoản còn tồn tại.
		if _, active, err := s.sessionLookup(userID); err != nil || !active {
			return nil, errors.New("phiên đã hết hiệu lực")
		}
		return claims, nil
	}

	current, active, err := s.sessionLookup(userID)
	if err != nil || !active {
		return nil, errors.New("phiên đã hết hiệu lực")
	}
	if current != int(version) {
		return nil, errors.New("phiên đã hết hiệu lực (mật khẩu hoặc quyền đã thay đổi)")
	}
	return claims, nil
}

// claimUint đọc số từ claim JSON (có thể là float64 sau khi parse).
func claimUint(value any) (uint, bool) {
	switch v := value.(type) {
	case float64:
		if v < 0 {
			return 0, false
		}
		return uint(v), true
	case int:
		if v < 0 {
			return 0, false
		}
		return uint(v), true
	case int64:
		if v < 0 {
			return 0, false
		}
		return uint(v), true
	case uint:
		return v, true
	default:
		return 0, false
	}
}

func (s *AuthService) VerifyToken(tokenString string) (jwt.MapClaims, error) {
	token, err := jwt.Parse(tokenString, func(token *jwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, errors.New("unexpected signing method")
		}
		return s.secretKey, nil
	})

	if err != nil {
		return nil, err
	}

	if claims, ok := token.Claims.(jwt.MapClaims); ok && token.Valid {
		return claims, nil
	}

	return nil, errors.New("invalid token")
}
