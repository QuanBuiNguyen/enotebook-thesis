package handlers

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"cohere-stt-backend/internal/models"
	"cohere-stt-backend/internal/services"

	"github.com/gofiber/fiber/v2"
	htmlpkg "html"
)

// W12 (phần giao diện) — màn hình Thùng rác.
//
// Vì sao cần: W12p1 đã làm xong đường xoá mềm/khôi phục/xoá vĩnh viễn ở máy chủ nhưng
// KHÔNG có giao diện, nên tính năng chỉ tồn tại qua API và người dùng không thấy được
// cuộc họp đã xoá, cũng không khôi phục được.
//
// Màn này chỉ đọc và hiển thị; mọi hành động (khôi phục/xoá vĩnh viễn) vẫn đi qua đúng
// hai đường API của W12 (`/api/meetings/restore`, `/api/meetings/purge`) để không sinh
// đường ghi thứ hai lệch quy tắc phạm vi.
type TrashHandler struct {
	service *services.MeetingService
}

func NewTrashHandler(service *services.MeetingService) *TrashHandler {
	return &TrashHandler{service: service}
}

// GetTrashPage — mảnh HTML của màn Thùng rác.
//
// Rà theo đúng chuẩn của danh sách cuộc họp (đo trước khi sửa: 94 hàng, 188 nút,
// 5.662 px = 6,29 màn ở khổ 900 px). Nay: ô tìm, phân trang, và menu hành động mỗi hàng
// (một điểm dừng bàn phím thay vì hai nút).
func (h *TrashHandler) GetTrashPage(c *fiber.Ctx) error {
	meetings, err := h.service.ListTrashedMeetings(currentUserID(c), currentOrgID(c), currentRole(c))
	if err != nil {
		return c.SendString(`<div class="card"><div class="card-header"><span class="card-title">Thùng rác</span></div><div class="p-1 error-message">Không tải được thùng rác.</div></div>`)
	}

	q := strings.TrimSpace(c.Query("q"))
	if q != "" {
		needle := strings.ToLower(q)
		kept := meetings[:0]
		for _, m := range meetings {
			if strings.Contains(strings.ToLower(m.Title), needle) {
				kept = append(kept, m)
			}
		}
		meetings = kept
	}

	page := 1
	if raw, errPage := strconv.Atoi(c.Query("page", "")); errPage == nil && raw > 0 {
		page = raw
	}
	const perPage = 25
	total := len(meetings)
	pages := (total + perPage - 1) / perPage
	if pages < 1 {
		pages = 1
	}
	if page > pages {
		page = pages
	}
	start := (page - 1) * perPage
	end := start + perPage
	if end > total {
		end = total
	}
	pageItems := meetings[0:0]
	if start < total {
		pageItems = meetings[start:end]
	}

	names := h.usernames(pageItems)

	var b strings.Builder
	b.WriteString(`<div class="card trash-page"><h1 class="sr-only">Thùng rác</h1>`)
	b.WriteString(`<div class="card-header card-header-wrap">`)
	b.WriteString(`<span class="card-title"><i class="fas fa-trash-can text-primary mr-15" aria-hidden="true"></i>Thùng rác</span>`)
	if total == 0 {
		b.WriteString(`<span class="text-dim" style="font-size:0.75rem">Không có cuộc họp nào trong thùng rác</span>`)
	} else {
		b.WriteString(`<span class="text-dim" style="font-size:0.75rem">` +
			fmt.Sprintf(`%d cuộc họp đã xoá — khôi phục được, hoặc xoá vĩnh viễn`, total) + `</span>`)
	}
	b.WriteString(`<div class="search-wrapper">` +
		`<i class="fas fa-search search-icon" aria-hidden="true"></i>` +
		`<input type="search" name="q" value="` + htmlpkg.EscapeString(q) + `" ` +
		`hx-get="/trash" hx-trigger="input changed delay:350ms, search" hx-target="#main-area" ` +
		`class="input search-input" aria-label="Tìm cuộc họp trong thùng rác" placeholder="Tìm tên cuộc họp…">` +
		`</div>`)
	b.WriteString(`</div>`)

	if total == 0 {
		if q != "" {
			b.WriteString(`<div class="empty-message" style="padding:1.5rem;text-align:center">Không có cuộc họp nào trong thùng rác khớp từ khoá.</div></div>`)
			return c.SendString(b.String())
		}
		b.WriteString(`<div class="empty-message" style="padding:1.5rem;text-align:center">Thùng rác đang trống.</div></div>`)
		return c.SendString(b.String())
	}

	b.WriteString(`<table class="tactical"><thead><tr>`)
	b.WriteString(`<th>Tên cuộc họp</th><th class="trash-w-time">Thời gian xoá</th><th class="trash-w-by">Người xoá</th><th class="trash-w-reason">Lý do</th><th class="td-right th-act">Thao tác</th>`)
	b.WriteString(`</tr></thead><tbody>`)
	for _, m := range pageItems {
		deletedAt := "—"
		if !m.DeletedAt.Time.IsZero() {
			deletedAt = vnTime(m.DeletedAt.Time).Format("02/01/2006 15:04")
		}
		by := "—"
		if m.DeletedBy != 0 {
			if name, ok := names[m.DeletedBy]; ok {
				by = name
			} else {
				by = fmt.Sprintf("#%d", m.DeletedBy)
			}
		}
		reason := "—"
		if strings.TrimSpace(m.DeleteReason) != "" {
			reason = htmlpkg.EscapeString(m.DeleteReason)
		}
		fmt.Fprintf(&b, `<tr>
			<td class="td-cell td-title-cell">%s</td>
			<td class="td-cell text-muted-mono text-xs">%s</td>
			<td class="td-cell">%s</td>
			<td class="td-cell text-xs">%s</td>
			<td class="td-cell td-right">
				<div class="act-menu">
					<button type="button" class="btn-icon-sm btn-no-border act-menu-btn" aria-haspopup="true" aria-expanded="false" aria-label="Thao tác khác cho cuộc họp đã xoá" title="Thao tác khác">
						<i aria-hidden='true' class="fas fa-ellipsis"></i>
					</button>
					<div class="act-menu-list" role="menu" hidden>
						<button type="button" role="menuitem" data-trash-action="restore" data-meeting-id="%d"><i aria-hidden='true' class="fas fa-rotate-left"></i> Khôi phục</button>
						<button type="button" role="menuitem" class="act-menu-danger" data-trash-action="purge" data-meeting-id="%d"><i aria-hidden='true' class="fas fa-trash-can"></i> Xoá vĩnh viễn</button>
					</div>
				</div>
			</td>
		</tr>`, htmlpkg.EscapeString(m.Title), deletedAt, htmlpkg.EscapeString(by), reason, m.ID, m.ID)
	}
	b.WriteString(`</tbody></table>`)
	b.WriteString(`<div class="text-dim" style="font-size:0.75rem;padding:0.5rem 0.75rem">Xoá vĩnh viễn không khôi phục được. Cuộc họp và dữ liệu con (biên bản, tệp) sẽ bị xoá hẳn.</div>`)

	if pages > 1 {
		b.WriteString(`<div id="trash-pagination" class="flex items-center gap-2" style="padding:0.5rem 0.75rem">`)
		b.WriteString(`<span class="text-dim" style="font-size:0.75rem">Trang ` +
			strconv.Itoa(page) + `/` + strconv.Itoa(pages) + ` · ` + strconv.Itoa(total) + ` cuộc họp</span>`)
		for i := 1; i <= pages; i++ {
			label := strconv.Itoa(i)
			if i == page {
				fmt.Fprintf(&b, `<span class="btn btn-sm btn-ghost" aria-current="page" style="font-weight:600">%s</span>`, label)
				continue
			}
			fmt.Fprintf(&b, `<button type="button" class="btn btn-sm btn-ghost" hx-get="/trash?page=%d&q=%s" hx-target="#main-area">%s</button>`,
				i, url.QueryEscape(q), label)
		}
		b.WriteString(`</div>`)
	}

	b.WriteString(`</div>`)
	return c.SendString(b.String())
}

// usernames — tên người xoá cho các bản ghi đang có trong thùng rác (một truy vấn).
func (h *TrashHandler) usernames(meetings []models.Meeting) map[uint]string {
	ids := make([]uint, 0, len(meetings))
	for _, m := range meetings {
		if m.DeletedBy != 0 {
			ids = append(ids, m.DeletedBy)
		}
	}
	names := map[uint]string{}
	if len(ids) == 0 {
		return names
	}
	var users []models.User
	if err := h.service.GetDB().Model(&models.User{}).Where("id IN ?", ids).Find(&users).Error; err != nil {
		return names
	}
	for _, u := range users {
		names[u.ID] = u.Username
	}
	return names
}
