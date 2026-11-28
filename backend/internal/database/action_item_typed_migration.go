package database

import (
	"log"
	"strings"

	"cohere-stt-backend/internal/models"

	"gorm.io/gorm"
)

// W12 — di trú dữ liệu cũ sang trường có kiểu cho "việc được giao".
//
// Quy tắc: chỉ ĐÁNH DẤU nguồn và sao chép nguyên văn chuỗi cũ sang DueLegacy. Không
// diễn giải "trước 30/9" hay "tuần sau" thành một ngày — đoán sai hạn của người khác
// tệ hơn là để trạng thái "legacy" cho tới khi họ xác nhận.
//
// Idempotent: dòng đã có nguồn cụ thể thì bỏ qua, nên chạy lại ở mọi lần khởi động
// không đổi kết quả.
func EnsureActionItemTypedFields(db *gorm.DB) {
	if db == nil {
		return
	}
	if !db.Migrator().HasTable(&models.ActionItem{}) {
		return
	}

	var rows []models.ActionItem
	if err := db.Where("due_source = '' OR due_source = ? OR assignee_source = '' OR assignee_source = ?",
		models.ActionSourceUnknown, models.ActionSourceUnknown).Find(&rows).Error; err != nil {
		log.Printf("Di trú việc được giao (W12): không đọc được dữ liệu: %v", err)
		return
	}

	var marked int64
	for _, row := range rows {
		updates := map[string]any{}
		if row.DueSource == "" || row.DueSource == models.ActionSourceUnknown {
			if models.ClassifyLegacyActionValue(row.Due) == models.ActionSourceLegacy {
				if strings.TrimSpace(row.DueLegacy) == "" {
					updates["due_legacy"] = strings.TrimSpace(row.Due)
				}
				updates["due_source"] = models.ActionSourceLegacy
			} else {
				updates["due_source"] = models.ActionSourceUnknown
			}
		}
		if row.AssigneeSource == "" || row.AssigneeSource == models.ActionSourceUnknown {
			updates["assignee_source"] = models.ClassifyLegacyActionValue(row.Assignee)
		}
		if len(updates) == 0 {
			continue
		}
		if err := db.Model(&models.ActionItem{}).Where("id = ?", row.ID).Updates(updates).Error; err != nil {
			log.Printf("Di trú việc được giao (W12): không cập nhật được dòng %d: %v", row.ID, err)
			return
		}
		marked++
	}
	if marked > 0 {
		log.Printf("Di trú việc được giao (W12): đã đánh dấu %d dòng — dữ liệu hạn/người phụ trách dạng chữ giữ nguyên ở trạng thái legacy, chưa quy đổi", marked)
	}
}
