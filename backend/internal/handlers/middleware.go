package handlers

import (
	"cohere-stt-backend/internal/services"
	"errors"
	"strings"

	"github.com/gofiber/fiber/v2"
)

func AuthMiddleware(authService *services.AuthService) fiber.Handler {
	return func(c *fiber.Ctx) error {
		if err := AuthenticateRequest(c, authService); err != nil {
			// Đã ghi 401 rồi thì DỪNG chuỗi. Trả nil (không c.Next()) là cách dừng:
			// nếu để chuỗi chạy tiếp, handler phía sau vẫn thực thi nghiệp vụ dù
			// phản hồi 401 đã gửi — tức là khách chưa đăng nhập vẫn ghi được dữ liệu.
			return nil
		}
		return c.Next()
	}
}

// ErrAlreadyResponded — AuthenticateRequest đã tự ghi phản hồi 401. Bên gọi PHẢI dừng
// chuỗi xử lý (trả nil), tuyệt đối không gọi c.Next().
//
// Vì sao cần sentinel: c.Status(...).JSON(...) trả về nil khi ghi thành công, nên nếu
// bên gọi kiểm tra `err != nil` đơn thuần thì chuỗi vẫn chạy tiếp và handler phía sau
// thực thi nghiệp vụ trong khi phản hồi đã là 401 (lỗ hổng đã bị test bắt được).
var ErrAlreadyResponded = errors.New("đã ghi phản hồi 401")

// AuthenticateRequest — xác thực token và gắn claims vào locals, KHÔNG gọi c.Next().
// Dùng chung cho middleware và cho các route UI (nơi chỉ nhánh mảnh HTML cần xác thực).
func AuthenticateRequest(c *fiber.Ctx, authService *services.AuthService) error {
	authHeader := c.Get("Authorization")
	tokenString := ""

	if authHeader != "" {
		tokenString = strings.Replace(authHeader, "Bearer ", "", 1)
	} else {
		// Token qua query cho các flow không gửi được header (WebSocket, phát
		// file audio/download). Lưu ý: phạm vi này cần thu hẹp tiếp (W02/W05).
		tokenString = c.Query("token")
	}

	if tokenString == "" {
		c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Missing authorization token"})
		return ErrAlreadyResponded
	}

	// VerifyTokenWithSession: chữ ký + hạn + phiên bản phiên (token cũ bị vô
	// hiệu khi đổi mật khẩu/vai trò hoặc tài khoản bị xoá — W02).
	claims, err := authService.VerifyTokenWithSession(tokenString)
	if err != nil {
		c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Invalid or expired token"})
		return ErrAlreadyResponded
	}

	// Store claims in context for later use
	c.Locals("user_id", claims["user_id"])
	c.Locals("username", claims["username"])
	c.Locals("role", claims["role"])
	c.Locals("org_id", claims["org_id"])
	return nil
}

func RequireRole(roles ...string) fiber.Handler {
	allowed := make(map[string]bool, len(roles))
	for _, role := range roles {
		allowed[role] = true
	}

	return func(c *fiber.Ctx) error {
		role, _ := c.Locals("role").(string)
		if role == "" || !allowed[role] {
			return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "Forbidden"})
		}
		return c.Next()
	}
}
