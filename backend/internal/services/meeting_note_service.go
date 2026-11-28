package services

import (
	"cohere-stt-backend/internal/models"

	"gorm.io/gorm"
)

type NoteService struct {
	db *gorm.DB
}

func NewNoteService(db *gorm.DB) *NoteService {
	return &NoteService{db: db}
}

func (s *NoteService) CreateNote(meetingID, userID uint, timestamp float64, content string) (*models.MeetingNote, error) {
	note := &models.MeetingNote{
		MeetingID: meetingID,
		UserID:    userID,
		Timestamp: timestamp,
		Content:   content,
	}
	if err := s.db.Create(note).Error; err != nil {
		return nil, err
	}
	return note, nil
}

func (s *NoteService) ListNotesByMeeting(meetingID uint) ([]models.MeetingNote, error) {
	var notes []models.MeetingNote
	if err := s.db.Where("meeting_id = ?", meetingID).Order("timestamp ASC, id ASC").Find(&notes).Error; err != nil {
		return nil, err
	}
	return notes, nil
}

func (s *NoteService) GetNote(noteID uint) (*models.MeetingNote, error) {
	var note models.MeetingNote
	if err := s.db.First(&note, noteID).Error; err != nil {
		return nil, err
	}
	return &note, nil
}

func (s *NoteService) UpdateNote(noteID uint, content string, timestamp *float64) (*models.MeetingNote, error) {
	var note models.MeetingNote
	if err := s.db.First(&note, noteID).Error; err != nil {
		return nil, err
	}
	if content != "" {
		note.Content = content
	}
	if timestamp != nil {
		note.Timestamp = *timestamp
	}
	if err := s.db.Save(&note).Error; err != nil {
		return nil, err
	}
	return &note, nil
}

func (s *NoteService) DeleteNote(noteID uint) error {
	return s.db.Delete(&models.MeetingNote{}, noteID).Error
}
