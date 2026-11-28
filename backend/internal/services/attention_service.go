package services

import (
	"math"
	"time"

	"cohere-stt-backend/internal/models"
)

// W10 — ưu tiên nội dung trên trang chủ.
//
// Người dùng mở trang chủ để biết "hôm nay có gì chờ mình", không phải để xem biểu đồ. Vì vậy
// hai loại việc dưới đây được đưa LÊN TRƯỚC biểu đồ:
//   - cuộc họp đang xử lý / chờ xử lý / lỗi (có việc phải làm ngay);
//   - việc được giao (action item) đã quá hạn hoặc sắp tới hạn.
//
// Cả hai đều lấy dữ liệu qua ĐÚNG một quy tắc phạm vi (accessibleMeetingsQuery) — viết bản sao
// thứ ba của quy tắc chia sẻ ở đây là cách chắc chắn nhất để sinh đường rò dữ liệu.

const (
	// AttentionMeetingLimit — số cuộc họp cần xử lý hiển thị trên trang chủ.
	AttentionMeetingLimit = 5
	// AttentionDueLimit — số việc gần hạn hiển thị trên trang chủ.
	AttentionDueLimit = 5
	// AttentionPendingInfoLimit — số việc chưa rõ người phụ trách/hạn hiển thị trên trang chủ.
	AttentionPendingInfoLimit = 5
	// AttentionDueWithinDays — cửa sổ "sắp tới hạn" (ngày). Quá hạn luôn được tính.
	AttentionDueWithinDays = 7
)

// DueActionItem — một việc được giao kèm cuộc họp chứa nó, để bấm tới thẳng.
type DueActionItem struct {
	ID           uint      `json:"id"`
	MeetingID    uint      `json:"meeting_id"`
	MeetingTitle string    `json:"meeting_title"`
	Text         string    `json:"text"`
	Assignee     string    `json:"assignee"`
	DueAt        time.Time `json:"due_at"`
	DueTimezone  string    `json:"due_timezone"`
	Overdue      bool      `json:"overdue"`
	DaysLeft     int       `json:"days_left"`
}

// ListMeetingsNeedingAttention — cuộc họp đang có việc phải làm, trong phạm vi người gọi.
//
// Thứ tự: LỖI trước (cần người can thiệp), rồi đang xử lý, rồi chờ xử lý — trong mỗi nhóm thì
// cuộc họp mới hơn lên trước, vì đó là cuộc họp người dùng vừa thao tác.
func (s *MeetingService) ListMeetingsNeedingAttention(userID, orgID uint, role string, limit int) ([]models.Meeting, error) {
	if limit <= 0 {
		limit = AttentionMeetingLimit
	}
	var meetings []models.Meeting
	err := s.accessibleMeetingsQuery(userID, orgID, role).
		Where("meetings.status IN ?", []string{"failed", "processing", "upgrading", "pending"}).
		Order("CASE meetings.status WHEN 'failed' THEN 0 WHEN 'processing' THEN 1 " +
			"WHEN 'upgrading' THEN 2 ELSE 3 END, meetings.start_time DESC").
		Limit(limit).
		Find(&meetings).Error
	return meetings, err
}

// ListActionItemsDueSoon — việc chưa xong, đã có hạn, tới hạn trong `withinDays` ngày (bao gồm
// cả việc ĐÃ QUÁ HẠN), trong phạm vi người gọi.
//
// Việc có hạn dạng CHUỖI cũ (DueAt nil) KHÔNG được đưa vào: hệ thống không đoán ngày từ chuỗi
// (quyết định của W12) — nếu đoán, người dùng sẽ thấy việc "quá hạn" oan.
// PendingInfoActionItem — việc CHƯA rõ người phụ trách thật hoặc CHƯA rõ hạn có kiểu.
//
// Vì sao cần hiển thị riêng: việc do máy trích xuất thường để trống người/hạn (nguồn
// unknown/legacy); nếu chỉ hiện "việc sắp tới hạn" thì nhóm này vô hình và người dùng không
// biết cần bổ sung. Đây là việc cần NGƯỜI xác nhận, không phải việc máy bịa.
type PendingInfoActionItem struct {
	ID           uint
	MeetingID    uint
	MeetingTitle string
	Text         string
	Assignee     string
	Due          string
	NeedAssignee bool
	NeedDue      bool
}

// ListActionItemsNeedingInfo — việc chưa gắn người phụ trách thật HOẶC chưa có hạn có kiểu.
// Dùng LẠI quy tắc phạm vi của danh sách/tìm kiếm (accessibleMeetingsQuery).
func (s *MeetingService) ListActionItemsNeedingInfo(userID, orgID uint, role string, limit int) ([]PendingInfoActionItem, error) {
	if limit <= 0 {
		limit = AttentionPendingInfoLimit
	}
	visibleMeetings := accessibleMeetingsQuery(s.db, userID, orgID, role).Select("meetings.id")

	var rows []struct {
		ID           uint
		MeetingID    uint
		MeetingTitle string
		Text         string
		Assignee     string
		Due          string
		AssigneeID   *uint
		DueAt        *time.Time
	}
	err := s.db.Table("action_items AS ai").
		Select("ai.id AS id, ai.meeting_id AS meeting_id, m.title AS meeting_title, "+
			"ai.text AS text, ai.assignee AS assignee, ai.due AS due, "+
			"ai.assignee_id AS assignee_id, ai.due_at AS due_at").
		Joins("JOIN meetings m ON m.id = ai.meeting_id").
		Where("ai.done = ?", false).
		Where("(ai.assignee_id IS NULL OR ai.due_at IS NULL)").
		Where("ai.meeting_id IN (?)", visibleMeetings).
		Order("ai.id DESC").
		Limit(limit).
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}

	out := make([]PendingInfoActionItem, 0, len(rows))
	for _, r := range rows {
		out = append(out, PendingInfoActionItem{
			ID:           r.ID,
			MeetingID:    r.MeetingID,
			MeetingTitle: r.MeetingTitle,
			Text:         r.Text,
			Assignee:     r.Assignee,
			Due:          r.Due,
			NeedAssignee: r.AssigneeID == nil,
			NeedDue:      r.DueAt == nil,
		})
	}
	return out, nil
}

func (s *MeetingService) ListActionItemsDueSoon(userID, orgID uint, role string, withinDays, limit int) ([]DueActionItem, error) {
	if withinDays <= 0 {
		withinDays = AttentionDueWithinDays
	}
	if limit <= 0 {
		limit = AttentionDueLimit
	}
	now := time.Now().UTC()
	deadline := now.AddDate(0, 0, withinDays)

	// Truy vấn con dùng LẠI chính quy tắc phạm vi của danh sách/tìm kiếm: mọi thay đổi quy tắc
	// chia sẻ chỉ cần sửa một chỗ.
	visibleMeetings := accessibleMeetingsQuery(s.db, userID, orgID, role).Select("meetings.id")

	var rows []struct {
		ID           uint
		MeetingID    uint
		MeetingTitle string
		Text         string
		Assignee     string
		DueAt        time.Time
		DueTimezone  string
	}
	err := s.db.Table("action_items AS ai").
		Select("ai.id AS id, ai.meeting_id AS meeting_id, m.title AS meeting_title, "+
			"ai.text AS text, ai.assignee AS assignee, ai.due_at AS due_at, ai.due_timezone AS due_timezone").
		Joins("JOIN meetings m ON m.id = ai.meeting_id").
		Where("ai.done = ?", false).
		Where("ai.due_at IS NOT NULL").
		Where("ai.due_at <= ?", deadline).
		Where("ai.meeting_id IN (?)", visibleMeetings).
		Order("ai.due_at ASC, ai.id ASC").
		Limit(limit).
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}

	out := make([]DueActionItem, 0, len(rows))
	for _, r := range rows {
		due := r.DueAt.UTC()
		item := DueActionItem{
			ID:           r.ID,
			MeetingID:    r.MeetingID,
			MeetingTitle: r.MeetingTitle,
			Text:         r.Text,
			Assignee:     r.Assignee,
			DueAt:        due,
			DueTimezone:  r.DueTimezone,
			Overdue:      due.Before(now),
		}
		// Số ngày còn lại làm tròn LÊN: việc tới hạn trong 20 giờ nữa là "còn 1 ngày", không
		// phải "còn 0 ngày" — nói 0 ngày với người dùng là sai.
		item.DaysLeft = int(math.Ceil(due.Sub(now).Hours() / 24))
		out = append(out, item)
	}
	return out, nil
}
