package handlers

import (
	"cohere-stt-backend/internal/models"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type asrTaskResult struct {
	Status   string  `json:"status"`
	Progress float64 `json:"progress"`
	Error    string  `json:"error"`
	Result   *struct {
		Transcript string        `json:"transcript"`
		Segments   []interface{} `json:"segments"`
		Speakers   []interface{} `json:"speakers"`
	} `json:"result"`
}

// RunTaskReconciler owns completion independently of any open browser tab.
// Meeting rows are the durable work list, including across backend restarts.
func (h *MeetingHandler) RunTaskReconciler(ctx context.Context) {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		if err := h.ReconcileTasks(ctx); err != nil {
			log.Printf("ASR reconciliation: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (h *MeetingHandler) ReconcileTasks(ctx context.Context) error {
	var meetings []models.Meeting
	if err := h.service.GetDB().Where("status IN ? AND task_id <> ''", []string{"processing", "upgrading"}).Order("task_checked_at ASC, id ASC").Limit(100).Find(&meetings).Error; err != nil {
		return err
	}
	for _, m := range meetings {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if m.TaskStartedAt == nil {
			started := m.UpdatedAt
			if err := h.service.GetDB().Model(&models.Meeting{}).Where("id = ? AND task_id = ? AND task_started_at IS NULL", m.ID, m.TaskID).Update("task_started_at", started).Error; err != nil {
				return err
			}
			m.TaskStartedAt = &started
		}
		if err := h.reconcileTask(ctx, m); err != nil {
			log.Printf("ASR meeting=%d task=%s: %v", m.ID, m.TaskID, err)
		}
		if err := h.service.GetDB().Model(&models.Meeting{}).Where("id = ? AND task_id = ?", m.ID, m.TaskID).Update("task_checked_at", time.Now()).Error; err != nil {
			return err
		}
	}
	return nil
}

func (h *MeetingHandler) reconcileTask(ctx context.Context, m models.Meeting) error {
	started := m.UpdatedAt
	if m.TaskStartedAt != nil {
		started = *m.TaskStartedAt
	}
	if time.Since(started) > 24*time.Hour {
		return h.failASRTask(m, "Tác vụ quá 24 giờ. Hãy thử nhận dạng lại từ bản ghi âm.")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(h.sttClient.ServiceURL, "/")+"/transcription_tasks/"+url.PathEscape(m.TaskID), nil)
	if err != nil {
		return err
	}
	resp, err := h.pollClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return h.failASRTask(m, "Không tìm thấy tác vụ ASR. Bản ghi âm vẫn được giữ; hãy thử lại.")
	}
	if resp.StatusCode >= 400 {
		return fmt.Errorf("ASR HTTP %d", resp.StatusCode)
	}
	var task asrTaskResult
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<20)).Decode(&task); err != nil {
		return err
	}
	if task.Status == "failed" {
		if task.Error == "" {
			task.Error = "Nhận dạng không thành công"
		}
		return h.failASRTask(m, task.Error)
	}
	if task.Status != "completed" {
		if task.Progress < 0 {
			task.Progress = 0
		}
		if task.Progress > 99 {
			task.Progress = 99
		}
		return h.service.GetDB().Model(&models.Meeting{}).Where("id = ? AND task_id = ? AND status = ?", m.ID, m.TaskID, m.Status).Updates(map[string]interface{}{"task_progress": task.Progress, "task_started_at": started}).Error
	}
	if task.Result == nil {
		return h.failASRTask(m, "ASR báo hoàn thành nhưng thiếu kết quả. Hãy thử lại.")
	}
	merged := mergeSegmentsWithSpeakers(task.Result.Segments, task.Result.Speakers)
	var owner models.User
	if err := h.service.GetDB().First(&owner, m.UserID).Error; err != nil {
		return err
	}
	var names []models.Speaker
	resolve := h.newVoiceprintResolver(owner.OrgID)
	for _, raw := range task.Result.Speakers {
		sp, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		label, _ := sp["speaker"].(string)
		if label == "" {
			label, _ = sp["id"].(string)
		}
		if label == "" {
			continue
		}
		name := label
		if h.speakerMemory != nil {
			if vec, ok := coerceFloatVector(sp["embedding"]); ok {
				if resolved := resolve(label, vec); resolved != "" {
					name = resolved
				}
			}
		}
		names = append(names, models.Speaker{Label: label, Name: name})
	}
	var end time.Time
	if sec := maxSegmentEndSec(merged); sec > 0 {
		end = m.StartTime.Add(time.Duration(sec * float64(time.Second)))
	}
	applied, err := h.service.CompleteASRTask(m.ID, m.TaskID, task.Result.Transcript, mustJSON(merged), mustJSON(task.Result.Speakers), names, end)
	if err != nil {
		return err
	}
	if applied && h.aiService != nil {
		// Việc nặng đi qua hàng đợi có trần (W05) thay vì goroutine rời.
		taskMeetingID := m.ID
		h.enqueueBackground("tom-tat-sau-go-bang", func(context.Context) error {
			h.persistAndSummarizeFileTurns(taskMeetingID, owner.ID, owner.OrgID, owner.Role, merged)
			return nil
		})
		// Bản ghi đã chốt -> tự sinh tóm tắt + việc cần làm, không đợi người dùng bấm tab.
		h.enqueueAutoSummary(m.ID, owner.ID)
	}
	return nil
}

func (h *MeetingHandler) failASRTask(m models.Meeting, message string) error {
	status := "failed"
	if m.Status == "upgrading" {
		var count int64
		if err := h.service.GetDB().Model(&models.Transcript{}).Where("meeting_id = ? AND text <> ''", m.ID).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			status = "completed"
		}
	}
	return h.service.GetDB().Model(&models.Meeting{}).Where("id = ? AND task_id = ? AND status = ?", m.ID, m.TaskID, m.Status).Updates(map[string]interface{}{"status": status, "task_error": message}).Error
}
