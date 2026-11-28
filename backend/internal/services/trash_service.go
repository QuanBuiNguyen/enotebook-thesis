package services

import (
	"context"
	"fmt"
	"log"
	"time"

	"cohere-stt-backend/internal/models"
	"gorm.io/gorm"
)

// W12 — thùng rác: xoá mềm, khôi phục được, xoá vĩnh viễn có audit.
//
// Thứ tự W12: trash/restore → purge theo lịch. Hai điều cố ý:
//   - Đưa vào thùng rác KHÔNG xoá dữ liệu con và KHÔNG xoá file: mục đích là khôi
//     phục được nguyên vẹn. Chỉ purge mới chạy vòng đời xoá đầy đủ của W03.
//   - Retention mặc định TẮT (0 ngày): không tự áp chính sách xoá lên dữ liệu cũ
//     khi đơn vị chưa chốt cấu hình trong deployment.

const (
	DeletionActionTrash   = "trash"
	DeletionActionRestore = "restore"
	DeletionActionPurge   = "purge"

	// trashReasonDefault — lý do mặc định khi client không nói gì.
	trashReasonDefault = "người dùng xoá"
)

// trashRetentionDays — 0 = tắt purge tự động.
type trashPolicy struct {
	retentionDays int
}

// TrashPolicyFromDays — dựng policy từ cấu hình; số âm bị coi là tắt.
func TrashPolicyFromDays(days int) trashPolicy {
	if days < 0 {
		days = 0
	}
	return trashPolicy{retentionDays: days}
}

// Enabled — purge theo lịch có bật không.
func (p trashPolicy) Enabled() bool { return p.retentionDays > 0 }

// Retention — số ngày giữ trong thùng rác.
func (p trashPolicy) Retention() int { return p.retentionDays }

// ExpiredBefore — mốc thời gian: cuộc họp vào thùng rác TRƯỚC mốc này thì hết hạn.
func (p trashPolicy) ExpiredBefore(now time.Time) time.Time {
	return now.AddDate(0, 0, -p.retentionDays)
}

// TrashMeetingsScoped — đưa cuộc họp vào thùng rác trong phạm vi người gọi.
//
// Cùng hợp đồng với bulk-delete của W01: member chỉ cuộc họp của mình, admin trong
// tổ chức của mình; một ID ngoài phạm vi/không tồn tại làm cả batch bị từ chối
// (không có xoá một phần).
func (s *MeetingService) TrashMeetingsScoped(ids []uint, userID, orgID uint, role, reason string) (int, error) {
	unique, err := NormalizeMeetingIDs(ids)
	if err != nil {
		return 0, err
	}
	if reason == "" {
		reason = trashReasonDefault
	}

	now := time.Now()
	err = s.db.Transaction(func(tx *gorm.DB) error {
		for _, id := range unique {
			// Vào thùng rác là đường ghi: cần quyền SỬA. Truy vấn thường đã tự loại
			// cuộc họp đang trong thùng rác nên lần thứ hai trả cùng lỗi.
			if _, err := meetingForEditTx(tx, id, userID, orgID, role); err != nil {
				return err
			}
			if err := tx.Model(&models.Meeting{}).Where("id = ?", id).Updates(map[string]any{
				"deleted_at":    now,
				"deleted_by":    userID,
				"delete_reason": reason,
			}).Error; err != nil {
				return err
			}
			if err := recordDeletionAudit(tx, id, userID, DeletionActionTrash, reason, ""); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return len(unique), nil
}

// ListTrashedMeetings — các cuộc họp đang trong thùng rác, mới nhất trước.
func (s *MeetingService) ListTrashedMeetings(userID, orgID uint, role string) ([]models.Meeting, error) {
	var meetings []models.Meeting
	if err := accessibleMeetingsQuery(hardTx(s.db), userID, orgID, role).
		Where("meetings.deleted_at IS NOT NULL").
		Order("meetings.deleted_at DESC").
		Find(&meetings).Error; err != nil {
		return nil, err
	}
	return meetings, nil
}

// RestoreMeetingsScoped — lấy lại cuộc họp từ thùng rác. Chỉ những cuộc họp THẬT SỰ
// đang ở trong thùng rác mới khôi phục được; còn lại trả cùng một lỗi phạm vi để
// không tiết lộ cuộc họp nào đang tồn tại.
func (s *MeetingService) RestoreMeetingsScoped(ids []uint, userID, orgID uint, role string) (int, error) {
	unique, err := NormalizeMeetingIDs(ids)
	if err != nil {
		return 0, err
	}

	err = s.db.Transaction(func(tx *gorm.DB) error {
		for _, id := range unique {
			// Khôi phục là đường ghi: cần quyền SỬA.
			if _, err := meetingForEditTx(hardTx(tx), id, userID, orgID, role, "meetings.deleted_at IS NOT NULL"); err != nil {
				return err
			}
		}
		for _, id := range unique {
			if err := hardTx(tx).Model(&models.Meeting{}).Where("id = ?", id).Updates(map[string]any{
				"deleted_at":    nil,
				"deleted_by":    0,
				"delete_reason": "",
			}).Error; err != nil {
				return err
			}
			if err := recordDeletionAudit(tx, id, userID, DeletionActionRestore, "", ""); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return len(unique), nil
}

// PurgeMeetingsScoped — xoá VĨNH VIỄN (dùng đúng vòng đời xoá của W03: xoá toàn bộ
// dữ liệu con trong một transaction + đưa file vào hàng đợi dọn có retry).
func (s *MeetingService) PurgeMeetingsScoped(ids []uint, actorID, orgID uint, role, reason string) (int, error) {
	unique, err := NormalizeMeetingIDs(ids)
	if err != nil {
		return 0, err
	}
	if reason == "" {
		reason = trashReasonDefault
	}

	var purged int
	err = s.db.Transaction(func(tx *gorm.DB) error {
		var files []models.File
		for _, id := range unique {
			// Purge áp cho cả cuộc họp đang trong thùng rác lẫn cuộc họp chưa vào.
			// Đây là đường ghi: cần quyền SỬA.
			if _, err := meetingForEditTx(hardTx(tx), id, actorID, orgID, role); err != nil {
				return err
			}
		}
		if err := hardTx(tx).Where("meeting_id IN ?", unique).Find(&files).Error; err != nil {
			return err
		}
		for _, id := range unique {
			if err := deleteMeetingTx(tx, id); err != nil {
				return err
			}
			if err := EnqueueFileCleanup(tx, id, filesOfMeeting(files, id)); err != nil {
				return err
			}
			if err := recordDeletionAudit(tx, id, actorID, DeletionActionPurge, reason, ""); err != nil {
				return err
			}
			purged++
		}
		return nil
	})
	if err != nil {
		return 0, err
	}

	// DB đã commit; file dọn qua hàng đợi bền vững (thử ngay, lỗi thì worker retry).
	if _, _, err := s.ProcessCleanupTasks(cleanupMaxBatch); err != nil {
		log.Printf("[cleanup] xử lý ngay sau khi purge lỗi: %v", err)
	}
	return purged, nil
}

// PurgeExpiredTrash — purge theo lịch cho những cuộc họp đã hết hạn giữ.
//
// Khi policy TẮT (retention 0) thì không làm gì và cũng không báo lỗi: đây là
// hành vi có chủ ý để không tự xoá dữ liệu cũ khi chưa chốt cấu hình.
func (s *MeetingService) PurgeExpiredTrash(now time.Time, policy trashPolicy) (int, error) {
	if !policy.Enabled() {
		return 0, nil
	}
	var meetings []models.Meeting
	if err := hardTx(s.db).
		Where("deleted_at IS NOT NULL AND deleted_at < ?", policy.ExpiredBefore(now)).
		Limit(200).
		Find(&meetings).Error; err != nil {
		return 0, err
	}
	if len(meetings) == 0 {
		return 0, nil
	}

	ids := make([]uint, 0, len(meetings))
	for _, meeting := range meetings {
		ids = append(ids, meeting.ID)
	}

	purged := 0
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var files []models.File
		if err := hardTx(tx).Where("meeting_id IN ?", ids).Find(&files).Error; err != nil {
			return err
		}
		for _, id := range ids {
			if err := deleteMeetingTx(tx, id); err != nil {
				return err
			}
			if err := EnqueueFileCleanup(tx, id, filesOfMeeting(files, id)); err != nil {
				return err
			}
			if err := recordDeletionAudit(tx, id, 0, DeletionActionPurge, "hết hạn giữ trong thùng rác",
				fmt.Sprintf("retention_days=%d", policy.Retention())); err != nil {
				return err
			}
			purged++
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	log.Printf("[trash] purge theo lịch: %d cuộc họp hết hạn (giữ %d ngày)", purged, policy.Retention())
	if _, _, err := s.ProcessCleanupTasks(cleanupMaxBatch); err != nil {
		log.Printf("[cleanup] xử lý sau purge theo lịch lỗi: %v", err)
	}
	return purged, nil
}

// StartTrashPurgeWorker — vòng purge theo lịch. Không bật thì thùng rác chỉ được
// dọn bằng tay; bật mà retention = 0 thì vòng lặp vẫn chạy nhưng không xoá gì.
func (s *MeetingService) StartTrashPurgeWorker(ctx context.Context, interval time.Duration, policy trashPolicy) {
	if interval <= 0 {
		interval = 6 * time.Hour
	}
	if !policy.Enabled() {
		log.Printf("[trash] purge theo lịch đang TẮT (TRASH_RETENTION_DAYS=%d) — không tự xoá dữ liệu cũ", policy.Retention())
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			if policy.Enabled() {
				if _, err := s.PurgeExpiredTrash(time.Now(), policy); err != nil {
					log.Printf("[trash] vòng purge lỗi: %v", err)
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

// hardTx — phiên làm việc TÁCH RIÊNG và bỏ lọc xoá mềm.
//
// Không dùng thẳng tx.Unscoped(): trong GORM, các lời gọi trên cùng một *gorm.DB
// trong transaction dùng chung Statement, điều kiện của câu trước rò sang câu sau
// (đã thấy thật: câu DELETE bảng con bị trộn điều kiện transcript_id của bảng
// khác). Session{NewDB: true} tạo statement mới nên mỗi câu lệnh sạch.
func hardTx(tx *gorm.DB) *gorm.DB {
	return tx.Session(&gorm.Session{NewDB: true}).Unscoped()
}

// recordDeletionAudit — ghi một dòng nhật ký trong cùng transaction với thao tác.
func recordDeletionAudit(tx *gorm.DB, meetingID, actorID uint, action, reason, detail string) error {
	return tx.Create(&models.DeletionAudit{
		MeetingID: meetingID,
		ActorID:   actorID,
		Action:    action,
		Reason:    reason,
		Detail:    detail,
		CreatedAt: time.Now(),
	}).Error
}
