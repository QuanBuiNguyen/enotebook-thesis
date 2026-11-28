package services

import (
	"cohere-stt-backend/internal/models"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"

	"gorm.io/gorm"
)

func TranscriptHash(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// ErrSummaryStale — biên bản đã lưu ứng với phiên bản bản ghi CŨ hơn bản ghi hiện tại.
var ErrSummaryStale = errors.New("biên bản đọc phiên bản bản ghi cũ hơn bản ghi hiện tại")

// MarkAISummaryReviewed — đặt/bỏ trạng thái "đã kiểm" cho biên bản đã lưu.
//
// Đây là MỘT nút tự đánh dấu của người đọc biên bản (không phải chuỗi phê duyệt nhiều cấp), nhưng
// nó không được phép nói dối: bản ghi đã đổi sau khi biên bản được tạo thì đánh dấu "đã kiểm"
// nghĩa là xác nhận một nội dung không còn tồn tại. Trường hợp đó phải tạo lại biên bản trước.
func (s *MeetingService) MarkAISummaryReviewed(meetingID uint, verified bool) (*models.MeetingAISummary, error) {
	var saved models.MeetingAISummary
	if err := s.db.Where("meeting_id = ?", meetingID).First(&saved).Error; err != nil {
		return nil, err
	}
	if verified {
		current := NewTranscriptRevisionService(s.db).CurrentRevisionNumber(meetingID)
		if current > 0 && saved.TranscriptRevision > 0 && saved.TranscriptRevision != current {
			return nil, ErrSummaryStale
		}
	}
	next := ReviewStatusUnverified
	if verified {
		next = ReviewStatusVerified
	}
	if saved.ReviewStatus == next {
		// Đã đúng trạng thái mong muốn: không ghi lại, không đổi UpdatedAt (idempotent).
		return &saved, nil
	}
	if err := s.db.Model(&saved).Update("review_status", next).Error; err != nil {
		return nil, err
	}
	saved.ReviewStatus = next
	return &saved, nil
}

func (s *MeetingService) GetSavedAISummary(meetingID uint) (*MeetingAISummary, *models.MeetingAISummary, error) {
	var saved models.MeetingAISummary
	if err := s.db.Where("meeting_id = ?", meetingID).First(&saved).Error; err != nil {
		return nil, nil, err
	}
	summary := &MeetingAISummary{Overview: saved.Overview}
	_ = json.Unmarshal([]byte(saved.KeyPointsJSON), &summary.KeyPoints)
	_ = json.Unmarshal([]byte(saved.DecisionsJSON), &summary.Decisions)
	_ = json.Unmarshal([]byte(saved.ActionItemsJSON), &summary.ActionItems)
	_ = json.Unmarshal([]byte(saved.CitationsJSON), &summary.Citations)
	return summary, &saved, nil
}

func (s *MeetingService) SaveAISummary(meetingID, userID uint, modelName, transcriptText string, summary *MeetingAISummary) (*models.MeetingAISummary, error) {
	// W08: đối chiếu trích dẫn với transcript THẬT trước khi lưu, ghi lại phiên
	// bản đã đọc và đặt trạng thái duyệt. Job chạy xong không có nghĩa là biên bản
	// đã được duyệt.
	revisions := NewTranscriptRevisionService(s.db)
	revisionNumber := 0
	rejected := 0
	unverified := 0
	var transcript models.Transcript
	if err := s.db.Where("meeting_id = ?", meetingID).First(&transcript).Error; err == nil {
		var segments []models.Segment
		_ = json.Unmarshal([]byte(transcript.Segments), &segments)
		check := VerifyCitations(summary.Citations, segments)
		summary.Citations = check.Citations
		rejected = check.Rejected
		for _, cite := range check.Citations {
			if !cite.Verified {
				unverified++
			}
		}
		if revision, err := revisions.RecordRevision(&transcript, RevisionSourceASR); err != nil {
			log.Printf("Không ghi được phiên bản transcript của cuộc họp %d: %v", meetingID, err)
		} else if revision != nil {
			revisionNumber = revision.Revision
		}
	}
	keyPointsJSON, _ := json.Marshal(summary.KeyPoints)
	decisionsJSON, _ := json.Marshal(summary.Decisions)
	actionItemsJSON, _ := json.Marshal(summary.ActionItems)
	citationsJSON, _ := json.Marshal(summary.Citations)

	var saved models.MeetingAISummary
	result := s.db.Where("meeting_id = ?", meetingID).First(&saved)
	if result.Error != nil && result.Error != gorm.ErrRecordNotFound {
		return nil, result.Error
	}

	saved.MeetingID = meetingID
	saved.UserID = userID
	saved.Model = modelName
	saved.ProviderID = summary.ProviderID
	saved.TranscriptHash = TranscriptHash(transcriptText)
	previousRevision := saved.TranscriptRevision
	previousStatus := saved.ReviewStatus
	saved.TranscriptRevision = revisionNumber
	saved.RejectedCitations = rejected
	saved.UnverifiedQuotes = unverified
	// Giữ trạng thái "đã duyệt" chỉ khi vẫn đúng phiên bản transcript đã duyệt;
	// nội dung đổi thì phải duyệt lại.
	if previousStatus == ReviewStatusVerified && revisionNumber > 0 && revisionNumber == previousRevision {
		saved.ReviewStatus = ReviewStatusVerified
	} else {
		saved.ReviewStatus = ReviewStatusUnverified
	}
	saved.Overview = summary.Overview
	saved.KeyPointsJSON = string(keyPointsJSON)
	saved.DecisionsJSON = string(decisionsJSON)
	saved.ActionItemsJSON = string(actionItemsJSON)
	saved.CitationsJSON = string(citationsJSON)

	var saveErr error
	if result.Error == gorm.ErrRecordNotFound {
		saveErr = s.db.Create(&saved).Error
	} else {
		saveErr = s.db.Save(&saved).Error
	}
	if saveErr != nil {
		return &saved, saveErr
	}
	if _, err := s.SyncActionItems(meetingID, userID, summary.ActionItems); err != nil {
		return &saved, err
	}
	return &saved, nil
}

func (s *MeetingService) SaveManualAISummary(meetingID, userID uint, modelName, transcriptText string, overview string, keyPoints []string, decisions []string, actionItems []string) (*models.MeetingAISummary, error) {
	return s.SaveAISummary(meetingID, userID, modelName, transcriptText, &MeetingAISummary{
		Overview:    overview,
		KeyPoints:   keyPoints,
		Decisions:   decisions,
		ActionItems: actionItems,
	})
}
