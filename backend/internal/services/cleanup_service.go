package services

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"cohere-stt-backend/internal/models"
	"gorm.io/gorm"
)

// W03 — hàng đợi dọn file bền vững.
//
// Nguyên tắc:
//   - Công việc dọn file được ghi trong CÙNG transaction xoá dữ liệu, nên
//     commit thành công là chắc chắn có dòng trong hàng đợi.
//   - Worker xoá idempotent: file đã mất được coi là xong, không phải lỗi.
//   - Chỉ xoá file nằm trong gốc lưu trữ; đường dẫn ra ngoài bị từ chối để một
//     dòng DB sai cũng không thể xoá file hệ thống.
//   - Lỗi tạm thời thì thử lại với backoff tăng dần, giữ nguyên Attempts và
//     LastError để trạng thái thất bại còn nhìn thấy được.

const (
	cleanupKindFile      = "file"
	cleanupMaxBatch      = 50
	cleanupBaseBackoff   = time.Minute
	cleanupMaxBackoff    = time.Hour
	cleanupWorkerTick    = 30 * time.Second
	cleanupRetentionDays = 7
)

// EnqueueFileCleanup ghi hàng đợi dọn file trong transaction hiện hành.
func EnqueueFileCleanup(tx *gorm.DB, meetingID uint, files []models.File) error {
	now := time.Now()
	for _, file := range files {
		path := strings.TrimSpace(file.Path)
		if path == "" {
			continue
		}
		task := models.CleanupTask{
			Kind:      cleanupKindFile,
			Path:      path,
			MeetingID: meetingID,
			NextRunAt: now,
		}
		if err := tx.Create(&task).Error; err != nil {
			return err
		}
	}
	return nil
}

// safeCleanupPath kiểm tra đường dẫn có nằm trong gốc lưu trữ không.
// storageRoot rỗng (test cũ, cấu hình thiếu) thì chỉ chấp nhận đường dẫn tuyệt đối.
func safeCleanupPath(storageRoot, path string) error {
	if path == "" {
		return fmt.Errorf("đường dẫn rỗng")
	}
	if storageRoot == "" {
		return nil
	}
	root, err := filepath.Abs(storageRoot)
	if err != nil {
		return err
	}
	target, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return err
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("đường dẫn %s nằm ngoài gốc lưu trữ", path)
	}
	return nil
}

// processCleanupTask xử lý một công việc. Trả về true nếu đã xong.
func (s *MeetingService) processCleanupTask(task models.CleanupTask) (bool, error) {
	if err := safeCleanupPath(s.storageRoot, task.Path); err != nil {
		// Không xoá: giữ lại dấu vết và đẩy lần thử tiếp theo ra xa.
		return false, err
	}
	if err := os.Remove(task.Path); err != nil && !os.IsNotExist(err) {
		return false, err
	}
	return true, nil
}

// ProcessCleanupTasks xử lý các công việc đến hạn. Idempotent: gọi lại nhiều
// lần không gây hại. Trả về số việc đã xử lý và số việc hoàn thành.
func (s *MeetingService) ProcessCleanupTasks(limit int) (processed, completed int, err error) {
	if limit <= 0 || limit > cleanupMaxBatch {
		limit = cleanupMaxBatch
	}
	var tasks []models.CleanupTask
	if err := s.db.Where("completed_at IS NULL AND next_run_at <= ?", time.Now()).
		Order("id ASC").Limit(limit).Find(&tasks).Error; err != nil {
		return 0, 0, err
	}
	for _, task := range tasks {
		processed++
		done, taskErr := s.processCleanupTask(task)
		updates := map[string]any{"attempts": task.Attempts + 1}
		if done {
			now := time.Now()
			updates["completed_at"] = now
			updates["last_error"] = ""
			completed++
		} else {
			backoff := cleanupBaseBackoff << min(task.Attempts, 8)
			if backoff > cleanupMaxBackoff {
				backoff = cleanupMaxBackoff
			}
			updates["next_run_at"] = time.Now().Add(backoff)
			if taskErr != nil {
				updates["last_error"] = taskErr.Error()
			}
			log.Printf("[cleanup] task=%d meeting=%d chưa xoá được %q (lần %d): %v",
				task.ID, task.MeetingID, filepath.Base(task.Path), task.Attempts+1, taskErr)
		}
		if uerr := s.db.Model(&models.CleanupTask{}).Where("id = ?", task.ID).
			Updates(updates).Error; uerr != nil {
			return processed, completed, uerr
		}
	}
	return processed, completed, nil
}

// StartCleanupWorker chạy một vòng ngay khi khởi động rồi lặp theo chu kỳ cho
// tới khi context bị huỷ. Dùng goroutine nền; mọi lỗi chỉ ghi log để không làm
// chết tiến trình chính.
func (s *MeetingService) StartCleanupWorker(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = cleanupWorkerTick
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			if _, _, err := s.ProcessCleanupTasks(cleanupMaxBatch); err != nil {
				log.Printf("[cleanup] vòng dọn file lỗi: %v", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

// PurgeCompletedCleanupTasks dọn các dòng đã xong quá lâu để bảng không phình.
func (s *MeetingService) PurgeCompletedCleanupTasks(olderThan time.Duration) (int64, error) {
	if olderThan <= 0 {
		olderThan = cleanupRetentionDays * 24 * time.Hour
	}
	res := s.db.Where("completed_at IS NOT NULL AND completed_at < ?", time.Now().Add(-olderThan)).
		Delete(&models.CleanupTask{})
	return res.RowsAffected, res.Error
}
