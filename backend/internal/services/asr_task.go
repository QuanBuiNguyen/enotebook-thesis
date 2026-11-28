package services

import (
	"cohere-stt-backend/internal/models"
	"gorm.io/gorm"
	"time"
)

// CompleteASRTask atomically claims this exact active task and saves its output.
// The conditional write serializes competing pollers and rejects stale results.
func (s *MeetingService) CompleteASRTask(id uint, taskID, text, segments, speakers string, names []models.Speaker, end time.Time) (bool, error) {
	applied := false
	err := s.db.Transaction(func(tx *gorm.DB) error {
		values := map[string]interface{}{"status": "completed", "task_error": "", "task_progress": 100}
		if !end.IsZero() {
			values["end_time"] = end
		}
		claim := tx.Model(&models.Meeting{}).Where("id = ? AND task_id = ? AND status IN ?", id, taskID, []string{"processing", "upgrading"}).Updates(values)
		if claim.Error != nil {
			return claim.Error
		}
		if claim.RowsAffected == 0 {
			return nil
		}
		for _, sp := range names {
			var count int64
			if err := tx.Model(&models.Speaker{}).Where("meeting_id = ? AND label = ?", id, sp.Label).Count(&count).Error; err != nil {
				return err
			}
			if count == 0 {
				sp.MeetingID = id
				if err := tx.Create(&sp).Error; err != nil {
					return err
				}
			}
		}
		svc := NewMeetingService(tx)
		if err := svc.ReplaceTranscript(id, text, segments, speakers); err != nil {
			return err
		}
		// A replacement invalidates any rich-text rendering of the old transcript.
		if err := tx.Model(&models.Transcript{}).Where("meeting_id = ?", id).Update("rich_text", "").Error; err != nil {
			return err
		}
		applied = true
		return nil
	})
	return applied && err == nil, err
}
