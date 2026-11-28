package handlers

import (
	"cohere-stt-backend/internal/services"
	"fmt"
	htmlpkg "html"
	"strconv"

	"github.com/gofiber/fiber/v2"
)

type UserHandler struct {
	service     *services.UserService
	authService *services.AuthService
}

func NewUserHandler(service *services.UserService, authService *services.AuthService) *UserHandler {
	return &UserHandler{service: service, authService: authService}
}

func (h *UserHandler) Register(c *fiber.Ctx) error {
	type Request struct {
		Username string `json:"username" form:"username"`
		FullName string `json:"full_name" form:"full_name"`
		Email    string `json:"email" form:"email"`
		Password string `json:"password" form:"password"`
		OrgID    uint   `json:"org_id" form:"org_id"`
		Role     string `json:"role" form:"role"`
	}
	var req Request
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	user, err := h.service.Register(req.Username, req.FullName, req.Email, req.Password, req.Role, req.OrgID)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	if c.Get("HX-Request") != "" {
		return h.GetUsersPage(c)
	}

	return c.JSON(user)
}

func (h *UserHandler) Login(c *fiber.Ctx) error {
	type Request struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	var req Request
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	user, err := h.service.Login(req.Username, req.Password)
	if err != nil {
		// Lỗi giống nhau cho "không có tài khoản" và "sai mật khẩu" (W02).
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Invalid credentials"})
	}

	token, err := h.authService.GenerateToken(user.ID, user.Username, user.Role, user.OrgID)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Could not generate token"})
	}

	return c.JSON(fiber.Map{
		"token": token,
		"user":  user,
		// UI dùng cờ này để bắt đổi mật khẩu ngay sau lần đăng nhập đầu (W02).
		"must_change_password": user.MustChangePassword,
	})
}
func (h *UserHandler) GetUsers(c *fiber.Ctx) error {
	users, err := h.service.GetUsers()
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(users)
}

func (h *UserHandler) GetUsersPage(c *fiber.Ctx) error {
	html := `
		<div class="p-6 swap-mask">
			<h1 class="sr-only">Quản lý người dùng</h1>
			<div class="flex-between mb-3">
				<h2 class="label flex items-center gap-1">
					<i aria-hidden='true' class="fas fa-user-shield text-primary label-sm"></i> Quản lý người dùng
				</h2>
				<button hx-get="/api/users/new" hx-target="#main-area" class="btn btn-primary">
					<i aria-hidden='true' class="fas fa-user-plus"></i> Thêm người dùng
				</button>
			</div>

			<div class="card">
				<div class="table-scroll" role="region" aria-label="Danh sách người dùng" tabindex="0"><table class="tactical">
					<thead>
						<tr>
							<th>Người dùng</th>
							<th>Họ tên</th>
							<th>Email</th>
							<th>Đơn vị</th>
							<th>Vai trò</th>
							<th class="text-right">Thao tác</th>
						</tr>
					</thead>
					<tbody id="users-table-body" hx-get="/api/users/table" hx-trigger="load">
						<tr><td colspan="6" class="p-6 text-center font-sans text-base text-dim">Đang tải dữ liệu...</td></tr>
					</tbody>
				</table></div>
			</div>
		</div>
	`
	return c.SendString(html)
}

func (h *UserHandler) GetUsersTable(c *fiber.Ctx) error {
	users, err := h.service.GetUsers()
	if err != nil {
		return c.SendString("<tr><td colspan='6' class='p-4 text-center font-sans text-base text-error'>Lỗi hệ thống: không tải được dữ liệu</td></tr>")
	}

	var html string
	if len(users) == 0 {
		return c.SendString("<tr><td colspan='6' class='p-6 text-center font-sans text-base text-dim'>Chưa có người dùng nào.</td></tr>")
	}
	for _, u := range users {
		roleTag := "tag"
		if u.Role == "admin" {
			roleTag = "tag tag-primary"
		}
		displayName := u.FullName
		if displayName == "" {
			displayName = u.Username
		}
		initials := "?"
		if displayName != "" {
			initials = string([]rune(displayName)[0])
		}
		email := u.Email
		if email == "" {
			email = "-"
		}
		orgName := "-"
		if u.Org.Name != "" {
			orgName = u.Org.Name
		}

		html += fmt.Sprintf(`
			<tr>
				<td>
					<div class="flex items-center gap-2">
						<div class="flex-center rounded-sm bg-primary-subtle border font-mono text-xs fw-800 text-primary flex-shrink-0 icn-15">
							%s
						</div>
						<span class="fw-700 text-base">%s</span>
					</div>
				</td>
				<td class="text-base text-muted">%s</td>
				<td class="text-sm text-dim font-mono">%s</td>
				<td class="text-base text-muted">%s</td>
				<td><span class="%s text-xs">%s</span></td>
				<td class="text-right">
					<button aria-label='Sửa' hx-get="/api/users/%d/edit" hx-target="#main-area" class="btn-action btn-hover-primary"><i aria-hidden='true' class="fas fa-edit text-xs"></i><span class="nhan">Sửa</span></button>
					<button aria-label='Xóa' hx-delete="/api/users/%d" hx-confirm="Bạn có chắc chắn muốn xóa?" hx-target="closest tr" hx-swap="outerHTML" class="btn-action btn-action-danger btn-hover-danger"><i aria-hidden='true' class="fas fa-trash-alt text-xs"></i><span class="nhan">Xóa</span></button>
				</td>
			</tr>`,
			htmlpkg.EscapeString(initials), htmlpkg.EscapeString(u.Username), htmlpkg.EscapeString(displayName), htmlpkg.EscapeString(email), htmlpkg.EscapeString(orgName), roleTag, htmlpkg.EscapeString(u.Role), u.ID, u.ID)
	}

	return c.SendString(html)
}

func (h *UserHandler) GetNewUserForm(c *fiber.Ctx) error {
	orgOptions := h.renderOrgOptions(0)
	html := fmt.Sprintf(`
		<div class="card mx-auto mt-4 max-w-36rem">
			<div class="card-header">
				<span class="card-title"><i aria-hidden='true' class="fas fa-user-plus text-primary mr-15"></i> Thêm người dùng</span>
			</div>
			<div class="card-body">
				<form hx-post="/api/register" hx-target="#main-area" class="flex flex-col gap-3">
					<div class="grid-2">
						<div>
							<label class="card-label block mb-1">Tên đăng nhập</label>
							<input type="text" name="username" required class="input">
						</div>
						<div>
							<label class="card-label block mb-1">Họ và tên</label>
							<input type="text" name="full_name" required class="input">
						</div>
					</div>
					<div class="grid-2">
						<div>
							<label class="card-label block mb-1">Email <span class="text-dim fw-400">(tuỳ chọn)</span></label>
							<input type="email" name="email" class="input">
						</div>
						<div>
							<label class="card-label block mb-1">Đơn vị</label>
							<select name="org_id" required class="input">%s</select>
						</div>
					</div>
					<div>
						<label class="card-label block mb-1">Vai trò</label>
						<select name="role" class="input">
							<option value="member" selected>Member</option>
							<option value="admin">Admin</option>
						</select>
					</div>
					<div>
						<label class="card-label block mb-1">Mật khẩu</label>
						<input type="password" name="password" required class="input">
					</div>
					<div class="flex gap-2 pt-2">
						<button type="button" hx-get="/api/users/management" hx-target="#main-area" class="btn btn-ghost flex-1 justify-center">Hủy bỏ</button>
						<button type="submit" class="btn btn-primary flex-1 justify-center">Lưu thông tin</button>
					</div>
				</form>
			</div>
		</div>
	`, orgOptions)
	return c.SendString(html)
}

func (h *UserHandler) GetEditUserForm(c *fiber.Ctx) error {
	id, _ := strconv.Atoi(c.Params("id"))
	user, err := h.service.GetUser(uint(id))
	if err != nil {
		return c.SendString("<div class='p-6 text-center font-sans text-base text-error'>Không tìm thấy người dùng</div>")
	}

	orgOptions := h.renderOrgOptions(user.OrgID)
	html := fmt.Sprintf(`
		<div class="card mx-auto mt-4 max-w-36rem">
			<div class="card-header">
				<span class="card-title"><i aria-hidden='true' class="fas fa-edit text-primary mr-15"></i> Chỉnh sửa người dùng</span>
			</div>
			<div class="card-body">
				<form hx-put="/api/users/%d" hx-target="#main-area" class="flex flex-col gap-3">
					<div class="grid-2">
						<div>
							<label class="card-label block mb-1">Tên đăng nhập</label>
							<input type="text" name="username" value="%s" required class="input">
						</div>
						<div>
							<label class="card-label block mb-1">Họ và tên</label>
							<input type="text" name="full_name" value="%s" required class="input">
						</div>
					</div>
					<div class="grid-2">
						<div>
							<label class="card-label block mb-1">Email <span class="text-dim fw-400">(tuỳ chọn)</span></label>
							<input type="email" name="email" value="%s" class="input">
						</div>
						<div>
							<label class="card-label block mb-1">Đơn vị</label>
							<select name="org_id" required class="input">%s</select>
						</div>
					</div>
					<div>
						<label class="card-label block mb-1">Vai trò</label>
						<select name="role" class="input">
							<option value="member" %s>Member</option>
							<option value="admin" %s>Admin</option>
						</select>
					</div>
					<div class="flex gap-2 pt-2">
						<button type="button" hx-get="/api/users/management" hx-target="#main-area" class="btn btn-ghost flex-1 justify-center">Hủy bỏ</button>
						<button type="submit" class="btn btn-primary flex-1 justify-center">Cập nhật</button>
					</div>
				</form>
			</div>
		</div>
	`, user.ID, htmlpkg.EscapeString(user.Username), htmlpkg.EscapeString(user.FullName), htmlpkg.EscapeString(user.Email), orgOptions, map[bool]string{true: "selected", false: ""}[user.Role == "member"], map[bool]string{true: "selected", false: ""}[user.Role == "admin"])
	return c.SendString(html)
}

func (h *UserHandler) GetUser(c *fiber.Ctx) error {
	id, _ := strconv.Atoi(c.Params("id"))
	user, err := h.service.GetUser(uint(id))
	if err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "User not found"})
	}
	return c.JSON(user)
}

func (h *UserHandler) UpdateUser(c *fiber.Ctx) error {
	id, _ := strconv.Atoi(c.Params("id"))
	type Request struct {
		Username string `json:"username" form:"username"`
		FullName string `json:"full_name" form:"full_name"`
		Email    string `json:"email" form:"email"`
		Role     string `json:"role" form:"role"`
		OrgID    uint   `json:"org_id" form:"org_id"`
	}
	var req Request
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}

	user, err := h.service.UpdateUser(uint(id), req.Username, req.FullName, req.Email, req.Role, req.OrgID)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	if c.Get("HX-Request") != "" {
		return h.GetUsersPage(c)
	}

	return c.JSON(user)
}

func (h *UserHandler) renderOrgOptions(selectedID uint) string {
	orgs, err := h.service.GetOrgs()
	if err != nil || len(orgs) == 0 {
		return `<option value="1">Mặc định</option>`
	}

	var options string
	for _, org := range orgs {
		selected := ""
		if org.ID == selectedID || (selectedID == 0 && org.ID == 1) {
			selected = " selected"
		}
		options += fmt.Sprintf(`<option value="%d"%s>%s</option>`, org.ID, selected, htmlpkg.EscapeString(org.Name))
	}
	return options
}

func (h *UserHandler) DeleteUser(c *fiber.Ctx) error {
	id, _ := strconv.Atoi(c.Params("id"))
	if err := h.service.DeleteUser(uint(id)); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *UserHandler) ChangePassword(c *fiber.Ctx) error {
	userID := currentUserID(c)
	var req struct {
		OldPassword string `json:"old_password" form:"old_password"`
		NewPassword string `json:"new_password" form:"new_password"`
	}
	if err := c.BodyParser(&req); err != nil {
		if c.Get("HX-Request") != "" {
			return c.SendString(`<div id="password-change-result" class="alert-error font-sans">Dữ liệu không hợp lệ</div>`)
		}
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid request"})
	}
	if err := h.service.ChangePassword(userID, req.OldPassword, req.NewPassword); err != nil {
		if c.Get("HX-Request") != "" {
			return c.SendString(fmt.Sprintf(`<div id="password-change-result" class="alert-error font-sans">%s</div>`, err.Error()))
		}
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	if c.Get("HX-Request") != "" {
		return c.SendString(`<div id="password-change-result" class="alert-primary"><i aria-hidden='true' class="fas fa-check-circle mr-1"></i> ĐỔI MẬT KHẨU THÀNH CÔNG</div>`)
	}
	return c.JSON(fiber.Map{"status": "ok"})
}
