package services

import (
	"cohere-stt-backend/internal/models"
	"encoding/json"
	"os"
	"time"

	"gorm.io/gorm"
)

type StatsService struct {
	db *gorm.DB
}

func NewStatsService(db *gorm.DB) *StatsService {
	return &StatsService{db: db}
}

type DashboardStats struct {
	TotalMeetings int     `json:"total_meetings"`
	TotalDuration float64 `json:"total_duration"` // in seconds
	StorageUsage  float64 `json:"storage_usage"`  // in bytes
}

func (s *StatsService) GetDashboardStats(userID uint) (*DashboardStats, error) {
	var totalMeetings int64
	if err := s.db.Model(&models.Meeting{}).Where("user_id = ?", userID).Count(&totalMeetings).Error; err != nil {
		return nil, err
	}

	var meetings []models.Meeting
	if err := s.db.Where("user_id = ?", userID).Find(&meetings).Error; err != nil {
		return nil, err
	}

	transcriptByMeeting := make(map[uint]models.Transcript)
	if len(meetings) > 0 {
		meetingIDs := make([]uint, 0, len(meetings))
		for _, meeting := range meetings {
			meetingIDs = append(meetingIDs, meeting.ID)
		}
		var transcripts []models.Transcript
		if err := s.db.Where("meeting_id IN ?", meetingIDs).Find(&transcripts).Error; err == nil {
			for _, t := range transcripts {
				transcriptByMeeting[t.MeetingID] = t
			}
		}
	}

	var totalDuration time.Duration
	for _, meeting := range meetings {
		if t, ok := transcriptByMeeting[meeting.ID]; ok && t.Segments != "" {
			var segs []models.Segment
			if err := json.Unmarshal([]byte(t.Segments), &segs); err == nil {
				var maxEnd float64
				for _, seg := range segs {
					if seg.End > maxEnd {
						maxEnd = seg.End
					}
				}
				if maxEnd > 0 {
					totalDuration += time.Duration(maxEnd * float64(time.Second))
					continue
				}
			}
		}
		if !meeting.EndTime.IsZero() && meeting.EndTime.After(meeting.StartTime) {
			totalDuration += meeting.EndTime.Sub(meeting.StartTime)
		}
	}

	return &DashboardStats{
		TotalMeetings: int(totalMeetings),
		TotalDuration: totalDuration.Seconds(),
		StorageUsage:  float64(s.computeStorageBytes()),
	}, nil
}

func (s *StatsService) computeStorageBytes() int64 {
	var total int64
	var files []models.File
	if err := s.db.Find(&files).Error; err == nil {
		seen := make(map[string]bool)
		for _, file := range files {
			if file.Path == "" || seen[file.Path] {
				continue
			}
			seen[file.Path] = true
			if info, err := os.Stat(file.Path); err == nil && !info.IsDir() {
				total += info.Size()
			}
		}
	}

	var transcripts []models.Transcript
	if err := s.db.Find(&transcripts).Error; err == nil {
		for _, transcript := range transcripts {
			total += int64(len(transcript.Text) + len(transcript.Segments) + len(transcript.Speakers))
		}
	}
	return total
}
