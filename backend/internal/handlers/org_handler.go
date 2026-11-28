package handlers

import (
	"cohere-stt-backend/internal/services"
	"fmt"
	htmlpkg "html"
	"strconv"

	"github.com/gofiber/fiber/v2"
)

type OrgHandler struct {
	service *services.OrgService
}

func NewOrgHandler(service *services.OrgService) *OrgHandler {
	return &OrgHandler{service: service}
}

func (h *OrgHandler) CreateOrg(c *fiber.Ctx) error {
	type Request struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	var req Request
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}

	org, err := h.service.CreateOrg(req.Name, req.Description)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	if c.Get("HX-Request") != "" {
		return h.GetOrgsPage(c)
	}

	return c.Status(fiber.StatusCreated).JSON(org)
}

func (h *OrgHandler) GetOrgs(c *fiber.Ctx) error {
	orgs, err := h.service.GetOrgs()
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(orgs)
}

func (h *OrgHandler) GetOrgsPage(c *fiber.Ctx) error {
	html := `
		<div class="p-6 swap-mask">
			<div class="flex-between mb-3">
				<h2 class="label flex items-center gap-1">
					<i aria-hidden='true' class="fas fa-sitemap text-primary fs-05625"></i> Quản lý đơn vị
				</h2>
				<button hx-get="/api/orgs/new" hx-target="#main-area" class="btn btn-primary">
					<i aria-hidden='true' class="fas fa-plus"></i> Thêm đơn vị
				</button>
			</div>

			<div class="card">
				<div class="table-scroll" role="region" aria-label="Danh sách đơn vị" tabindex="0"><table class="tactical">
					<thead>
						<tr>
							<th>Tên đơn vị</th>
							<th>Mô tả</th>
							<th class="text-right">Thao tác</th>
						</tr>
					</thead>
					<tbody id="orgs-table-body" hx-get="/api/orgs/table" hx-trigger="load">
						<tr><td colspan="3" class="p-6 text-center font-sans text-base text-dim">Đang tải dữ liệu...</td></tr>
					</tbody>
				</table></div>
			</div>
		</div>
	`
	return c.SendString(html)
}

func (h *OrgHandler) GetOrgsTable(c *fiber.Ctx) error {
	orgs, err := h.service.GetOrgs()
	if err != nil {
		return c.SendString("<tr><td colspan='3' class='p-4 text-center font-sans text-base text-error'>Lỗi hệ thống: không tải được dữ liệu</td></tr>")
	}

	var html string
	if len(orgs) == 0 {
		return c.SendString("<tr><td colspan='3' class='p-6 text-center font-sans text-base text-dim'>Chưa có đơn vị nào.</td></tr>")
	}
	for _, o := range orgs {
		initials := "?"
		if o.Name != "" {
			initials = string([]rune(o.Name)[0])
		}
		html += fmt.Sprintf(`
			<tr>
				<td>
					<div class="flex items-center gap-2">
						<div class="flex-center rounded-sm bg-primary-subtle border font-mono text-xs fw-800 text-primary flex-shrink-0 icn-175">
							%s
						</div>
						<span class="fw-700 text-md">%s</span>
					</div>
				</td>
				<td class="font-mono text-base text-muted">%s</td>
				<td class="text-right">
				<button aria-label='Sửa' hx-get="/api/orgs/%d/edit" hx-target="#main-area" class="btn-icon btn-icon-plain btn-hover-primary"><i aria-hidden='true' class="fas fa-edit text-xs"></i><span class="nhan">Sửa</span></button>
				<button aria-label='Xóa' hx-delete="/api/orgs/%d" hx-confirm="Bạn có chắc chắn muốn xóa?" hx-target="closest tr" hx-swap="outerHTML" class="btn-icon btn-icon-plain btn-hover-danger"><i aria-hidden='true' class="fas fa-trash-alt text-xs"></i><span class="nhan">Xóa</span></button>
				</td>
			</tr>`,
			htmlpkg.EscapeString(initials),
			htmlpkg.EscapeString(o.Name),
			htmlpkg.EscapeString(o.Description),
			o.ID,
			o.ID)
	}

	return c.SendString(html)
}

func (h *OrgHandler) GetNewOrgForm(c *fiber.Ctx) error {
	html := `
		<div class="card mx-auto mt-4 max-w-36rem">
			<div class="card-header">
				<span class="card-title"><i aria-hidden='true' class="fas fa-plus text-primary mr-15"></i> Thêm đơn vị</span>
			</div>
			<div class="card-body">
				<form hx-post="/api/orgs" hx-target="#main-area" class="flex flex-col gap-3">
					<div>
						<label class="card-label block mb-1">Tên đơn vị</label>
						<input type="text" name="name" required class="input" placeholder="Ví dụ: Đơn vị X">
					</div>
					<div>
						<label class="card-label block mb-1">Mô tả</label>
						<textarea name="description" rows="3" class="input resize-vertical" placeholder="Mô tả về tổ chức..."></textarea>
					</div>
					<div class="flex gap-2 pt-2">
						<button type="button" hx-get="/api/orgs/management" hx-target="#main-area" class="btn btn-ghost flex-1 justify-center">Hủy bỏ</button>
						<button type="submit" class="btn btn-primary flex-1 justify-center">Lưu thông tin</button>
					</div>
				</form>
			</div>
		</div>
	`
	return c.SendString(html)
}

func (h *OrgHandler) GetEditOrgForm(c *fiber.Ctx) error {
	id, _ := strconv.Atoi(c.Params("id"))
	org, err := h.service.GetOrg(uint(id))
	if err != nil {
		return c.SendString("<div class='p-6 text-center text-error font-sans text-md'>Không tìm thấy đơn vị</div>")
	}

	html := fmt.Sprintf(`
		<div class="card mx-auto mt-4 max-w-36rem">
			<div class="card-header">
				<span class="card-title"><i aria-hidden='true' class="fas fa-edit text-primary mr-15"></i> Chỉnh sửa đơn vị</span>
			</div>
			<div class="card-body">
				<form hx-put="/api/orgs/%d" hx-target="#main-area" class="flex flex-col gap-3">
					<div>
						<label class="card-label block mb-1">Tên đơn vị</label>
						<input type="text" name="name" value="%s" required class="input">
					</div>
					<div>
						<label class="card-label block mb-1">Mô tả</label>
						<textarea name="description" rows="3" class="input resize-vertical">%s</textarea>
					</div>
					<div class="flex gap-2 pt-2">
						<button type="button" hx-get="/api/orgs/management" hx-target="#main-area" class="btn btn-ghost flex-1 justify-center">Hủy bỏ</button>
						<button type="submit" class="btn btn-primary flex-1 justify-center">Cập nhật</button>
					</div>
				</form>
			</div>
		</div>
	`, org.ID, htmlpkg.EscapeString(org.Name), htmlpkg.EscapeString(org.Description))
	return c.SendString(html)
}

func (h *OrgHandler) GetOrg(c *fiber.Ctx) error {
	id, _ := strconv.Atoi(c.Params("id"))
	org, err := h.service.GetOrg(uint(id))
	if err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Organization not found"})
	}
	return c.JSON(org)
}

func (h *OrgHandler) UpdateOrg(c *fiber.Ctx) error {
	id, _ := strconv.Atoi(c.Params("id"))
	type Request struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	var req Request
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}

	org, err := h.service.UpdateOrg(uint(id), req.Name, req.Description)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	if c.Get("HX-Request") != "" {
		return h.GetOrgsPage(c)
	}

	return c.JSON(org)
}

func (h *OrgHandler) DeleteOrg(c *fiber.Ctx) error {
	id, _ := strconv.Atoi(c.Params("id"))
	if err := h.service.DeleteOrg(uint(id)); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.SendStatus(fiber.StatusNoContent)
}
