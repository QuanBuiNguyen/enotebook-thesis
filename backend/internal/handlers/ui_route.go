package handlers

import (
	"cohere-stt-backend/internal/services"

	"github.com/gofiber/fiber/v2"
)

// W09 — URL UI "xem được" (deep link, reload, Back/Forward).
//
// Vấn đề cũ (UX-01): các mục trong thanh bên là `href="#"` + `hx-get`, nên URL luôn là
// `/`; reload và Back/Forward đều quay về Tổng quan, không copy được URL của view đang xem.
//
// Cách làm ở đây: mỗi view có MỘT đường dẫn UI ổn định (ví dụ `/dashboard`,
// `/ai-providers`, `/meetings/213`). Cùng đường dẫn đó phục vụ hai kiểu:
//
//   - điều hướng đầy đủ (gõ địa chỉ, F5, copy URL) → trả KHUNG (index.html);
//   - HTMX gọi (`HX-Request`) → trả MẢNH HTML của view.
//
// Khung trả về không cần token (nó chỉ là khung; dữ liệu vẫn phải qua API có xác thực),
// nhưng nhánh mảnh HTML BẮT BUỘC token hợp lệ — nếu không sẽ trả JSON 401.
//
// Không bao giờ push URL của API fragment: URL UI do đây quyết định.
// UIShellPath — đường dẫn khung SPA. Biến để test trỏ tới tệp tạm, vì khi chạy test
// thư mục làm việc là internal/handlers chứ không phải gốc dự án.
var UIShellPath = "./public/index.html"

func UIPage(authService *services.AuthService, fragment fiber.Handler, adminOnly bool, enabled bool) fiber.Handler {
	return func(c *fiber.Ctx) error {
		if c.Get("HX-Request") == "" {
			if !enabled {
				// Đường lùi: tắt route UI thì quay về trang gốc như trước.
				return c.Redirect("/", fiber.StatusFound)
			}
			// Khung không được cache: tránh việc Back/Forward hiện bản cũ sau khi
			// người dùng đã đăng xuất.
			c.Set("Cache-Control", "no-store")
			return c.SendFile(UIShellPath)
		}

		if err := AuthenticateRequest(c, authService); err != nil {
			// Phản hồi 401 đã ghi; dừng ở đây, không gọi handler phía sau.
			return nil
		}
		if adminOnly {
			role, _ := c.Locals("role").(string)
			if role != "admin" {
				return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "Forbidden"})
			}
		}
		return fragment(c)
	}
}
