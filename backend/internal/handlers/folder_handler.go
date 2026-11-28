package handlers

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"cohere-stt-backend/internal/models"
	"cohere-stt-backend/internal/services"

	"github.com/gofiber/fiber/v2"
	htmlpkg "html"
)

// W12 — thư mục cá nhân: xếp cuộc họp vào thư mục để tổ chức dữ liệu.
//
// Chưa có chia sẻ/ACL ở bước này: thư mục thuộc một người dùng, nên quy tắc nhìn
// thấy cuộc họp không đổi. Xoá thư mục không xoá cuộc họp.
type FolderHandler struct {
	service *services.MeetingService
}

func NewFolderHandler(service *services.MeetingService) *FolderHandler {
	return &FolderHandler{service: service}
}

// meetingListFilterFromQuery — đọc bộ lọc thư mục từ query danh sách cuộc họp:
// folder_id=<số> | folder_id=none (chưa xếp) | bỏ trống (tất cả).
func meetingListFilterFromQuery(c *fiber.Ctx) (services.MeetingListFilter, error) {
	raw := strings.TrimSpace(c.Query("folder_id"))
	if raw == "" {
		return services.MeetingListFilter{}, nil
	}
	if strings.EqualFold(raw, "none") {
		return services.MeetingListFilter{Unfiled: true}, nil
	}
	id, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || id == 0 {
		return services.MeetingListFilter{}, errors.New("folder_id phải là số hoặc 'none'")
	}
	folderID := uint(id)
	return services.MeetingListFilter{FolderID: &folderID}, nil
}

// ListFolders — GET /api/folders
func (h *FolderHandler) ListFolders(c *fiber.Ctx) error {
	folders, err := h.service.ListFolders(currentUserID(c), currentOrgID(c), currentRole(c))
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(fiber.Map{"status": "ok", "count": len(folders), "folders": folders})
}

// CreateFolder — POST /api/folders {name}
func (h *FolderHandler) CreateFolder(c *fiber.Ctx) error {
	var req struct {
		Name string `json:"name"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "dữ liệu không hợp lệ"})
	}
	folder, err := h.service.CreateFolder(currentUserID(c), currentOrgID(c), req.Name)
	if err != nil {
		return folderError(c, err)
	}
	return c.Status(fiber.StatusCreated).JSON(fiber.Map{"status": "ok", "folder": folder})
}

// RenameFolder — PATCH /api/folders/:id {name}
func (h *FolderHandler) RenameFolder(c *fiber.Ctx) error {
	id, err := strconv.Atoi(c.Params("id"))
	if err != nil || id <= 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "thư mục không hợp lệ"})
	}
	var req struct {
		Name string `json:"name"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "dữ liệu không hợp lệ"})
	}
	folder, err := h.service.RenameFolder(uint(id), currentUserID(c), req.Name)
	if err != nil {
		return folderError(c, err)
	}
	return c.JSON(fiber.Map{"status": "ok", "folder": folder})
}

// DeleteFolder — DELETE /api/folders/:id: xoá thư mục, cuộc họp chỉ bị bỏ khỏi thư mục.
func (h *FolderHandler) DeleteFolder(c *fiber.Ctx) error {
	id, err := strconv.Atoi(c.Params("id"))
	if err != nil || id <= 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "thư mục không hợp lệ"})
	}
	unfiled, err := h.service.DeleteFolder(uint(id), currentUserID(c))
	if err != nil {
		return folderError(c, err)
	}
	return c.JSON(fiber.Map{"status": "ok", "unfiled": unfiled})
}

// AssignMeetings — PUT /api/folders/:id/meetings {ids:[...]}: xếp cuộc họp vào thư mục.
// Dùng :id = "none" để bỏ cuộc họp ra khỏi thư mục (không xoá gì).
func (h *FolderHandler) AssignMeetings(c *fiber.Ctx) error {
	raw := strings.TrimSpace(c.Params("id"))
	var folderID *uint
	if !strings.EqualFold(raw, "none") {
		id, err := strconv.ParseUint(raw, 10, 64)
		if err != nil || id == 0 {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "thư mục không hợp lệ"})
		}
		value := uint(id)
		folderID = &value
	}

	var req struct {
		IDs []uint `json:"ids"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "dữ liệu không hợp lệ"})
	}
	moved, err := h.service.AssignMeetingsToFolder(req.IDs, folderID, currentUserID(c), currentOrgID(c), currentRole(c))
	if err != nil {
		if errors.Is(err, services.ErrMeetingOutOfScope) || errors.Is(err, services.ErrMeetingEditDenied) {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Meeting not found"})
		}
		return folderError(c, err)
	}
	return c.JSON(fiber.Map{"status": "ok", "moved": moved})
}

// ListFolderShares — GET /api/folders/:id/shares
func (h *FolderHandler) ListFolderShares(c *fiber.Ctx) error {
	id, err := strconv.Atoi(c.Params("id"))
	if err != nil || id <= 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "thư mục không hợp lệ"})
	}
	shares, err := h.service.ListFolderShares(uint(id), currentUserID(c), currentOrgID(c), currentRole(c))
	if err != nil {
		return folderShareError(c, err)
	}
	return c.JSON(fiber.Map{"status": "ok", "count": len(shares), "shares": shares})
}

// ShareFolder — POST /api/folders/:id/shares {user_id, permission}: gọi lại để ĐỔI mức quyền.
func (h *FolderHandler) ShareFolder(c *fiber.Ctx) error {
	id, err := strconv.Atoi(c.Params("id"))
	if err != nil || id <= 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "thư mục không hợp lệ"})
	}
	var req struct {
		UserID     uint   `json:"user_id"`
		Permission string `json:"permission"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "dữ liệu không hợp lệ"})
	}
	share, err := h.service.ShareFolder(uint(id), currentUserID(c), currentOrgID(c), currentRole(c), req.UserID, req.Permission)
	if err != nil {
		return folderShareError(c, err)
	}
	return c.JSON(fiber.Map{"status": "ok", "share": share})
}

// RevokeFolderShare — DELETE /api/folders/:id/shares/:userId: hiệu lực ngay ở truy vấn kế tiếp.
func (h *FolderHandler) RevokeFolderShare(c *fiber.Ctx) error {
	id, err := strconv.Atoi(c.Params("id"))
	if err != nil || id <= 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "thư mục không hợp lệ"})
	}
	userID, err := strconv.Atoi(c.Params("userId"))
	if err != nil || userID <= 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "người dùng không hợp lệ"})
	}
	removed, err := h.service.RevokeFolderShare(uint(id), currentUserID(c), currentOrgID(c), currentRole(c), uint(userID))
	if err != nil {
		return folderShareError(c, err)
	}
	return c.JSON(fiber.Map{"status": "ok", "revoked": removed})
}

// folderShareError — chia sẻ: 404 thống nhất cho thư mục không có/của người khác và
// cho dòng chia sẻ không tồn tại.
func folderShareError(c *fiber.Ctx, err error) error {
	switch {
	case errors.Is(err, services.ErrFolderNotFound), errors.Is(err, services.ErrFolderShareNotFound):
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "không tìm thấy thư mục"})
	case errors.Is(err, services.ErrFolderPermissionBad), errors.Is(err, services.ErrFolderGranteeUnknown):
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	case errors.Is(err, services.ErrFolderShareSelf):
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	case errors.Is(err, services.ErrFolderGranteeOtherOrg):
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": err.Error()})
	default:
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
}

// folderError — ánh xạ lỗi thư mục sang HTTP, giữ cùng một 404 cho "không có" và
// "của người khác" để không tiết lộ thư mục của người khác có tồn tại hay không.
func folderError(c *fiber.Ctx, err error) error {
	switch {
	case errors.Is(err, services.ErrFolderNotFound):
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "không tìm thấy thư mục"})
	case errors.Is(err, services.ErrFolderNameRequired), errors.Is(err, services.ErrFolderNameTooLong):
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	case errors.Is(err, services.ErrFolderDuplicateName):
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{"error": err.Error()})
	default:
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
}

// ═══════════════════ W12 (bước 4) — chia sẻ thư mục ═══════════════════
//
// Vì sao có thêm đường HTML: W12p4 đã có API chia sẻ nhưng người dùng không có chỗ bấm. Các
// đường dưới đây CHỈ HIỂN THỊ và gọi lại ĐÚNG hai hàm dịch vụ ShareFolder/RevokeFolderShare —
// không nhân bản quy tắc phạm vi, nên không thể sinh đường ghi thứ hai lệch luật.
//
// Lưu ý bảo mật: mọi đường dùng ListSharingCandidates chỉ được RENDER vài trường (mã, tên đăng
// nhập, họ tên). Tuyệt đối không trả JSON cả mô hình người dùng ở đây.

// ListSharedFolders — GET /api/folders/shared: thư mục người khác chia sẻ cho tôi.
func (h *FolderHandler) ListSharedFolders(c *fiber.Ctx) error {
	folders, err := h.service.ListFoldersSharedWithMe(currentUserID(c), currentOrgID(c))
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(fiber.Map{"status": "ok", "count": len(folders), "folders": folders})
}

// GetFolderSharesPage — mảnh HTML quản lý chia sẻ của một thư mục.
func (h *FolderHandler) GetFolderSharesPage(c *fiber.Ctx) error {
	return h.renderSharesPanel(c, "", "")
}

// GrantFolderShareForm — cấp hoặc đổi mức quyền (biểu mẫu HTML), rồi hiện lại panel.
func (h *FolderHandler) GrantFolderShareForm(c *fiber.Ctx) error {
	folderID, ok := folderIDParam(c)
	if !ok {
		return h.renderSharesPanel(c, "", "Thư mục không hợp lệ.")
	}
	grantee, _ := strconv.ParseUint(strings.TrimSpace(c.FormValue("grantee_id")), 10, 64)
	if grantee == 0 {
		return h.renderSharesPanel(c, "", "Hãy chọn người được chia sẻ.")
	}
	if _, err := h.service.ShareFolder(folderID, currentUserID(c), currentOrgID(c), currentRole(c),
		uint(grantee), c.FormValue("permission")); err != nil {
		return h.renderSharesPanel(c, "", folderShareMessage(err))
	}
	return h.renderSharesPanel(c, "Đã cập nhật quyền chia sẻ.", "")
}

// RevokeFolderShareForm — thu hồi quyền (biểu mẫu HTML), rồi hiện lại panel.
func (h *FolderHandler) RevokeFolderShareForm(c *fiber.Ctx) error {
	folderID, ok := folderIDParam(c)
	if !ok {
		return h.renderSharesPanel(c, "", "Thư mục không hợp lệ.")
	}
	userID, err := strconv.ParseUint(strings.TrimSpace(c.Params("userId")), 10, 64)
	if err != nil || userID == 0 {
		return h.renderSharesPanel(c, "", "Người được chia sẻ không hợp lệ.")
	}
	removed, err := h.service.RevokeFolderShare(folderID, currentUserID(c), currentOrgID(c), currentRole(c), uint(userID))
	if err != nil {
		return h.renderSharesPanel(c, "", folderShareMessage(err))
	}
	if !removed {
		return h.renderSharesPanel(c, "", "Không tìm thấy dòng chia sẻ để thu hồi.")
	}
	return h.renderSharesPanel(c, "Đã thu hồi quyền — hiệu lực ngay.", "")
}

// renderSharesPanel — dựng mảnh HTML quản lý chia sẻ.
//
// Trả 200 kèm thẻ báo lỗi (không trả 4xx): HTMX mặc định KHÔNG hoán đổi nội dung khi gặp mã
// lỗi, nên trả 4xx sẽ làm người dùng không thấy thông báo nào.
func (h *FolderHandler) renderSharesPanel(c *fiber.Ctx, success, failure string) error {
	folderID, ok := folderIDParam(c)
	if !ok {
		return c.SendString(sharesPanelCard("Chia sẻ thư mục", "", `<div class="p-1 error-message">Thư mục không hợp lệ.</div>`))
	}
	shares, err := h.service.ListFolderShares(folderID, currentUserID(c), currentOrgID(c), currentRole(c))
	if err != nil {
		// Không phải chủ thư mục (hoặc không tồn tại) ⇒ cùng một thông báo, không tiết lộ.
		return c.SendString(sharesPanelCard("Chia sẻ thư mục", "",
			`<div class="p-1 error-message">Không tìm thấy thư mục, hoặc bạn không phải chủ thư mục.</div>`))
	}

	var body strings.Builder
	if failure != "" {
		fmt.Fprintf(&body, `<div class="p-1 error-message mb-2">%s</div>`, htmlpkg.EscapeString(failure))
	}
	if success != "" {
		fmt.Fprintf(&body, `<div class="p-1 text-success mb-2">%s</div>`, htmlpkg.EscapeString(success))
	}

	body.WriteString(`<div class="mb-2"><span class="card-label">Đang được chia sẻ</span>`)
	if len(shares) == 0 {
		body.WriteString(`<p class="text-dim text-sm m-0">Chưa chia sẻ cho ai. Thư mục hiện chỉ mình bạn thấy.</p>`)
	} else {
		body.WriteString(tabularHeader())
		for _, share := range shares {
			body.WriteString(renderShareRow(folderID, share))
		}
	}
	body.WriteString(`</div>`)

	body.WriteString(`<div><span class="card-label">Chia sẻ cho người khác</span>`)
	candidates, err := h.service.ListSharingCandidates(currentOrgID(c))
	if err != nil {
		body.WriteString(`<p class="text-dim text-sm m-0">Không tải được danh sách người dùng.</p>`)
	} else if len(candidates) == 0 {
		body.WriteString(`<p class="text-dim text-sm m-0">Tổ chức chưa có người dùng nào khác.</p>`)
	} else {
		fmt.Fprintf(&body, `<form hx-post="/api/folders/%d/shares/form" hx-target="#folder-shares-panel" class="flex flex-wrap items-end gap-2">
			<label class="flex flex-col gap-1">
				<span class="text-xs text-dim">Người được chia sẻ</span>
				<select name="grantee_id" class="input" required>%s</select>
			</label>
			<label class="flex flex-col gap-1">
				<span class="text-xs text-dim">Mức quyền</span>
				<select name="permission" class="input">%s</select>
			</label>
			<button class="btn btn-primary btn-sm"><i class="fas fa-user-plus text-xs" aria-hidden="true"></i> Chia sẻ</button>
		</form>
		<p class="text-xs text-dim m-0 mt-1">Chỉ chia sẻ được trong cùng tổ chức. Mức <b>comment</b> hiện hành xử như <b>view</b> vì tính năng bình luận chưa xây.</p>`,
			folderID, renderCandidateOptions(candidates, currentUserID(c)), renderPermissionOptions(""))
	}
	body.WriteString(`</div>`)

	return c.SendString(sharesPanelCard("Chia sẻ thư mục", "Chỉ trong cùng tổ chức — thu hồi có hiệu lực ngay.", body.String()))
}

func folderIDParam(c *fiber.Ctx) (uint, bool) {
	id, err := strconv.ParseUint(strings.TrimSpace(c.Params("id")), 10, 64)
	if err != nil || id == 0 {
		return 0, false
	}
	return uint(id), true
}

func sharesPanelCard(title, subtitle, body string) string {
	sub := ""
	if subtitle != "" {
		sub = `<span class="text-dim" style="font-size:0.75rem">` + htmlpkg.EscapeString(subtitle) + `</span>`
	}
	// Bọc trong #folder-shares-panel: biểu mẫu và nút thu hồi BÊN TRONG trỏ vào chính id này,
	// nên sau mỗi lần cấp/thu hồi panel được thay bằng bản mới mà không cần JavaScript.
	return `<div id="folder-shares-panel"><div class="card"><div class="card-header flex-wrap" style="gap:0.5rem"><span class="card-title"><i class="fas fa-user-group text-primary mr-15" aria-hidden="true"></i>` +
		htmlpkg.EscapeString(title) + `</span>` + sub + `</div>` + body + `</div></div>`
}

func tabularHeader() string {
	return `<table class="table w-full"><thead><tr><th>Người được chia sẻ</th><th>Mức quyền</th><th></th></tr></thead><tbody>`
}

func renderShareRow(folderID uint, share models.FolderShareView) string {
	name := share.Username
	if strings.TrimSpace(share.FullName) != "" {
		name = share.FullName + " (" + share.Username + ")"
	}
	return fmt.Sprintf(`<tr>
		<td class="text-sm">%s</td>
		<td>%s</td>
		<td class="text-right">
			<button class="btn btn-ghost btn-sm" hx-post="/api/folders/%d/shares/%d/revoke" hx-target="#folder-shares-panel"
				hx-confirm="Thu hồi quyền của %s?">Thu hồi</button>
		</td>
	</tr>`,
		htmlpkg.EscapeString(name), permissionBadge(share.Permission), folderID, share.UserID,
		htmlpkg.EscapeString(share.Username))
}

// renderCandidateOptions — chỉ hiện mã, tên đăng nhập, họ tên; và bỏ chính người đang xem
// (dịch vụ cũng chặn "chia sẻ cho chính mình", đây chỉ để biểu mẫu không mời chọn sai).
func renderCandidateOptions(users []models.User, selfID uint) string {
	var b strings.Builder
	for _, user := range users {
		if user.ID == selfID {
			continue
		}
		label := user.Username
		if strings.TrimSpace(user.FullName) != "" {
			label = user.FullName + " (" + user.Username + ")"
		}
		fmt.Fprintf(&b, `<option value="%d">%s</option>`, user.ID, htmlpkg.EscapeString(label))
	}
	return b.String()
}

func renderPermissionOptions(current string) string {
	labels := []struct{ value, label string }{
		{"view", "Chỉ xem"},
		{"comment", "Xem và bình luận"},
		{"edit", "Được sửa"},
	}
	var b strings.Builder
	for _, item := range labels {
		selected := ""
		if item.value == strings.ToLower(strings.TrimSpace(current)) {
			selected = " selected"
		}
		fmt.Fprintf(&b, `<option value="%s"%s>%s</option>`, item.value, selected, item.label)
	}
	return b.String()
}

func permissionBadge(permission string) string {
	switch strings.ToLower(strings.TrimSpace(permission)) {
	case "edit":
		return `<span class="tag tag-primary">Được sửa</span>`
	case "comment":
		return `<span class="tag">Xem và bình luận</span>`
	default:
		return `<span class="tag text-dim">Chỉ xem</span>`
	}
}

func folderShareMessage(err error) string {
	switch {
	case errors.Is(err, services.ErrFolderPermissionBad):
		return "Mức quyền không hợp lệ (view, comment, edit)."
	case errors.Is(err, services.ErrFolderGranteeOtherOrg):
		return "Chỉ chia sẻ được cho người cùng tổ chức."
	case errors.Is(err, services.ErrFolderShareSelf):
		return "Không chia sẻ thư mục cho chính mình."
	case errors.Is(err, services.ErrFolderGranteeUnknown):
		return "Không tìm thấy người được chia sẻ."
	case errors.Is(err, services.ErrFolderNotFound), errors.Is(err, services.ErrFolderShareNeedsFolder):
		return "Không tìm thấy thư mục."
	case errors.Is(err, services.ErrFolderShareNotFound):
		return "Không tìm thấy dòng chia sẻ."
	default:
		return "Không thực hiện được thao tác chia sẻ."
	}
}
