package services

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"cohere-stt-backend/internal/models"

	"gorm.io/gorm"
)

var (
	// ErrActionItemAssigneeOutsideOrg — người phụ trách phải là thành viên cùng tổ chức.
	ErrActionItemAssigneeOutsideOrg = errors.New("người phụ trách không thuộc tổ chức này")
	// ErrActionItemBadTimezone — hạn có kiểu phải kèm múi giờ IANA hợp lệ.
	ErrActionItemBadTimezone = errors.New("múi giờ không hợp lệ (cần dạng Area/City, ví dụ Asia/Ho_Chi_Minh)")
)

type ParsedActionItem struct {
	Task     string
	Assignee string
	Due      string
	Source   string
	Evidence string
}

func ParseActionItemText(value string) ParsedActionItem {
	out := ParsedActionItem{
		Task:     strings.TrimSpace(value),
		Assignee: "Chưa rõ",
		Due:      "Chưa rõ",
		Source:   "AI",
	}
	parts := strings.Split(value, "|")
	if len(parts) == 1 {
		return out
	}
	for _, part := range parts {
		key, val, ok := strings.Cut(part, ":")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		val = strings.TrimSpace(val)
		switch key {
		case "việc", "viec", "task", "nội dung", "noi dung":
			out.Task = val
		case "người phụ trách", "nguoi phu trach", "phụ trách", "owner":
			if val != "" {
				out.Assignee = val
			}
		case "hạn", "han", "deadline", "due":
			if val != "" {
				out.Due = val
			}
		case "căn cứ", "can cu", "nguồn", "source", "evidence":
			if val != "" {
				out.Source = val
				out.Evidence = val
			}
		}
	}
	if strings.TrimSpace(out.Task) == "" {
		out.Task = strings.TrimSpace(value)
	}
	return out
}

// NormalizeActionItemKey — khoá nhận diện một việc, bỏ qua khác biệt không có
// nghĩa: hoa/thường, khoảng trắng thừa và dấu câu ở cuối câu. Nhờ vậy khi AI
// diễn đạt lại cùng một việc, hệ thống vẫn nhận ra đó là việc cũ (giữ ID và
// trạng thái đã hoàn thành) thay vì tạo dòng mới.
func NormalizeActionItemKey(text string) string {
	folded := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		return unicode.ToLower(r)
	}, strings.TrimSpace(text))
	key := strings.Join(strings.Fields(folded), " ")
	return strings.Trim(key, " .,;:!?…-–—\"'()[]")
}

// SyncActionItems đồng bộ danh sách việc của một cuộc họp theo kiểu "hoà giải"
// (reconcile) chứ không xoá-tạo lại:
//   - việc đã có (so theo NormalizeActionItemKey) được GIỮ ID và trạng thái
//     hoàn thành, chỉ cập nhật phần mô tả/hạn khi cần;
//   - dòng trùng nội dung được gộp;
//   - việc không còn trong danh sách mới mới bị xoá;
//   - toàn bộ nằm trong một transaction nên lỗi giữa đường không để lại trạng
//     thái nửa vời.
func (s *MeetingService) SyncActionItems(meetingID, userID uint, items []string) ([]models.ActionItem, error) {
	type parsedItem struct {
		key    string
		parsed ParsedActionItem
	}
	parsed := make([]parsedItem, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for _, raw := range items {
		p := ParseActionItemText(raw)
		if strings.TrimSpace(p.Task) == "" {
			continue
		}
		key := NormalizeActionItemKey(p.Task)
		if key == "" {
			continue
		}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		parsed = append(parsed, parsedItem{key: key, parsed: p})
	}

	saved := make([]models.ActionItem, 0, len(parsed))
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var existing []models.ActionItem
		if err := tx.Where("meeting_id = ? AND user_id = ?", meetingID, userID).
			Order("id ASC").Find(&existing).Error; err != nil {
			return err
		}

		byKey := make(map[string]models.ActionItem, len(existing))
		for _, e := range existing {
			key := NormalizeActionItemKey(e.Text)
			if key == "" {
				continue
			}
			// Nếu có nhiều dòng cùng nội dung, ưu tiên dòng đã được tick xong.
			if prev, ok := byKey[key]; ok && prev.Done {
				continue
			}
			byKey[key] = e
		}

		saved = saved[:0]
		keep := make(map[uint]struct{}, len(parsed))
		for _, it := range parsed {
			if prev, ok := byKey[it.key]; ok {
				keep[prev.ID] = struct{}{}
				// W12: việc do NGƯỜI sửa thì máy không được ghi đè phần người đã chạm
				// tới (người phụ trách/hạn); chỉ được cập nhật mô tả.
				dirty := false
				if prev.Text != it.parsed.Task {
					prev.Text = it.parsed.Task
					dirty = true
				}
				if prev.AssigneeSource != models.ActionSourceHuman {
					source := models.ActionSourceAI
					if strings.TrimSpace(it.parsed.Assignee) == "" || it.parsed.Assignee == models.ActionUnknownText {
						source = models.ActionSourceUnknown
					}
					if prev.Assignee != it.parsed.Assignee {
						prev.Assignee = it.parsed.Assignee
						dirty = true
					}
					if prev.AssigneeSource != source {
						prev.AssigneeSource = source
						dirty = true
					}
				}
				if prev.DueSource != models.ActionSourceHuman {
					source := models.ActionSourceAI
					if strings.TrimSpace(it.parsed.Due) == "" || it.parsed.Due == models.ActionUnknownText {
						source = models.ActionSourceUnknown
					}
					if prev.Due != it.parsed.Due {
						prev.Due = it.parsed.Due
						dirty = true
					}
					if prev.DueSource != source {
						prev.DueSource = source
						dirty = true
					}
				}
				if dirty {
					if err := tx.Save(&prev).Error; err != nil {
						return err
					}
				}
				saved = append(saved, prev)
				continue
			}
			assigneeSource := models.ActionSourceAI
			if strings.TrimSpace(it.parsed.Assignee) == "" || it.parsed.Assignee == models.ActionUnknownText {
				assigneeSource = models.ActionSourceUnknown
			}
			dueSource := models.ActionSourceAI
			if strings.TrimSpace(it.parsed.Due) == "" || it.parsed.Due == models.ActionUnknownText {
				dueSource = models.ActionSourceUnknown
			}
			row := models.ActionItem{
				MeetingID:      meetingID,
				UserID:         userID,
				Text:           it.parsed.Task,
				Assignee:       it.parsed.Assignee,
				AssigneeSource: assigneeSource,
				Due:            it.parsed.Due,
				DueSource:      dueSource,
			}
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
			saved = append(saved, row)
		}

		stale := make([]uint, 0, len(existing))
		for _, e := range existing {
			if _, ok := keep[e.ID]; ok {
				continue
			}
			// W12: việc người dùng đã tự sửa (người phụ trách/hạn) KHÔNG bị xoá chỉ vì
			// lượt trích xuất mới không nhắc tới nữa.
			if e.AssigneeSource == models.ActionSourceHuman || e.DueSource == models.ActionSourceHuman {
				continue
			}
			stale = append(stale, e.ID)
		}
		if len(stale) > 0 {
			if err := tx.Where("id IN ?", stale).Delete(&models.ActionItem{}).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return saved, nil
}

func (s *MeetingService) GetActionItems(meetingID, userID, orgID uint, role string) ([]models.ActionItem, error) {
	if _, err := s.GetMeetingForEdit(meetingID, userID, orgID, role); err != nil {
		return nil, err
	}
	var items []models.ActionItem
	if err := s.db.Where("meeting_id = ?", meetingID).Order("id ASC").Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

func (s *MeetingService) ToggleActionItemDone(id, userID, orgID uint, role string, done bool) error {
	var item models.ActionItem
	if err := s.db.First(&item, id).Error; err != nil {
		return err
	}
	if _, err := s.GetMeetingForEdit(item.MeetingID, userID, orgID, role); err != nil {
		return err
	}
	item.Done = done
	return s.db.Save(&item).Error
}

// ActionItemPatch — thay đổi do NGƯỜI dùng thực hiện trên một việc.
type ActionItemPatch struct {
	AssigneeID    *uint
	ClearAssignee bool
	DueAt         *time.Time
	DueTimezone   string
	// DueUnknown — người dùng xác nhận "chưa xác định" (khác với chưa ai đụng tới).
	DueUnknown bool
}

// UpdateActionItemFields — gán người phụ trách / đặt hạn có kiểu cho một việc.
//
// Mọi thay đổi ở đây đều do người dùng thực hiện nên nguồn được ghi là `human`; các
// đường tự động (AI, di trú) phải tôn trọng nguồn đó và không ghi đè.
func (s *MeetingService) UpdateActionItemFields(id, userID, orgID uint, role string, patch ActionItemPatch) (*models.ActionItem, error) {
	var item models.ActionItem
	if err := s.db.First(&item, id).Error; err != nil {
		return nil, err
	}
	if _, err := s.GetMeetingForEdit(item.MeetingID, userID, orgID, role); err != nil {
		return nil, err
	}

	if patch.ClearAssignee {
		item.AssigneeID = nil
		item.Assignee = ""
		item.AssigneeSource = models.ActionSourceUnknown
	} else if patch.AssigneeID != nil {
		var user models.User
		if err := s.db.First(&user, *patch.AssigneeID).Error; err != nil {
			return nil, ErrActionItemAssigneeOutsideOrg
		}
		if user.OrgID != orgID {
			return nil, ErrActionItemAssigneeOutsideOrg
		}
		assigneeID := user.ID
		item.AssigneeID = &assigneeID
		name := strings.TrimSpace(user.FullName)
		if name == "" {
			name = user.Username
		}
		item.Assignee = name
		item.AssigneeSource = models.ActionSourceHuman
	}

	switch {
	case patch.DueUnknown:
		item.DueAt = nil
		item.DueTimezone = ""
		item.DueSource = models.ActionSourceUnknown
	case patch.DueAt != nil:
		zone := strings.TrimSpace(patch.DueTimezone)
		if zone == "" {
			return nil, ErrActionItemBadTimezone
		}
		location, err := time.LoadLocation(zone)
		if err != nil {
			return nil, fmt.Errorf("%w: %s", ErrActionItemBadTimezone, zone)
		}
		// Giữ đúng thời điểm người dùng nhập theo múi giờ họ chọn, chuẩn hoá về UTC để
		// so sánh/nhắc việc được; múi giờ lưu riêng để hiển thị lại như đã nhập.
		inZone := time.Date(patch.DueAt.Year(), patch.DueAt.Month(), patch.DueAt.Day(),
			patch.DueAt.Hour(), patch.DueAt.Minute(), patch.DueAt.Second(), patch.DueAt.Nanosecond(), location)
		utc := inZone.UTC()
		item.DueAt = &utc
		item.DueTimezone = zone
		item.DueSource = models.ActionSourceHuman
	}

	if err := s.db.Save(&item).Error; err != nil {
		return nil, err
	}
	return &item, nil
}

// ActionItemDueAt — hạn theo UTC và vùng hiển thị; ok=false khi chưa xác định (nơi
// gọi không được tự đoán).
func ActionItemDueAt(item models.ActionItem) (time.Time, *time.Location, bool) {
	if item.DueAt == nil {
		return time.Time{}, nil, false
	}
	zone := item.DueTimezone
	if zone == "" {
		zone = "UTC"
	}
	location, err := time.LoadLocation(zone)
	if err != nil {
		location = time.UTC
	}
	return item.DueAt.UTC(), location, true
}
