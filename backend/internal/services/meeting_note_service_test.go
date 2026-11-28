package services

import (
	"cohere-stt-backend/internal/models"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func setupNoteTestDB(t *testing.T) *gorm.DB {
	db, err := gorm.Open(sqlite.Open("file::memory:?cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("Failed to open in-memory sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("Failed to get sql.DB: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)

	if err := db.AutoMigrate(
		&models.Meeting{},
		&models.Folder{},
		&models.FolderShare{},
		&models.MeetingNote{},
	); err != nil {
		t.Fatalf("Failed to auto-migrate: %v", err)
	}
	return db
}

func TestNoteService(t *testing.T) {
	db := setupNoteTestDB(t)
	service := NewNoteService(db)

	meeting := &models.Meeting{Title: "Note Test Meeting", UserID: 1, Source: "meeting"}
	if err := db.Create(meeting).Error; err != nil {
		t.Fatalf("Failed to create meeting: %v", err)
	}

	t.Run("CreateNote", func(t *testing.T) {
		note, err := service.CreateNote(meeting.ID, 1, 12.5, "Điểm quan trọng")
		if err != nil {
			t.Fatalf("CreateNote failed: %v", err)
		}
		if note.MeetingID != meeting.ID {
			t.Fatalf("want MeetingID %d, got %d", meeting.ID, note.MeetingID)
		}
		if note.Timestamp != 12.5 {
			t.Fatalf("want Timestamp 12.5, got %v", note.Timestamp)
		}
		if note.Content != "Điểm quan trọng" {
			t.Fatalf("want Content 'Điểm quan trọng', got %q", note.Content)
		}
	})

	t.Run("ListNotesByMeeting", func(t *testing.T) {
		service.CreateNote(meeting.ID, 1, 3.0, "Note sớm")
		service.CreateNote(meeting.ID, 1, 30.0, "Note muộn")
		service.CreateNote(999, 1, 5.0, "Note cuộc họp khác")

		notes, err := service.ListNotesByMeeting(meeting.ID)
		if err != nil {
			t.Fatalf("ListNotesByMeeting failed: %v", err)
		}
		if len(notes) != 3 {
			t.Fatalf("want 3 notes, got %d", len(notes))
		}
		if notes[0].Timestamp != 3.0 {
			t.Fatalf("want first note timestamp 3.0 (asc order), got %v", notes[0].Timestamp)
		}
	})

	t.Run("GetNote", func(t *testing.T) {
		note, _ := service.CreateNote(meeting.ID, 1, 7.0, "Note tra cứu")
		got, err := service.GetNote(note.ID)
		if err != nil {
			t.Fatalf("GetNote failed: %v", err)
		}
		if got.ID != note.ID {
			t.Fatalf("want note ID %d, got %d", note.ID, got.ID)
		}
		_, err = service.GetNote(99999)
		if err == nil {
			t.Fatal("GetNote should fail for missing note")
		}
	})

	t.Run("UpdateNote", func(t *testing.T) {
		note, _ := service.CreateNote(meeting.ID, 1, 10.0, "Nội dung cũ")
		ts := 20.0
		updated, err := service.UpdateNote(note.ID, "Nội dung mới", &ts)
		if err != nil {
			t.Fatalf("UpdateNote failed: %v", err)
		}
		if updated.Content != "Nội dung mới" {
			t.Fatalf("want Content 'Nội dung mới', got %q", updated.Content)
		}
		if updated.Timestamp != 20.0 {
			t.Fatalf("want Timestamp 20.0, got %v", updated.Timestamp)
		}
	})

	t.Run("DeleteNote", func(t *testing.T) {
		note, _ := service.CreateNote(meeting.ID, 1, 15.0, "Note xóa")
		if err := service.DeleteNote(note.ID); err != nil {
			t.Fatalf("DeleteNote failed: %v", err)
		}
		if _, err := service.GetNote(note.ID); err == nil {
			t.Fatal("GetNote should fail after delete")
		}
	})
}
