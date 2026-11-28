package services

import (
	"cohere-stt-backend/internal/models"
	"testing"
	"time"
)

func TestCompleteASRTaskAtomicAndIdempotent(t *testing.T) {
	db := setupMeetingTestDB(t)
	svc := NewMeetingService(db)
	m := models.Meeting{Title: "job", StartTime: time.Now(), Status: "processing", TaskID: "one", UserID: 1}
	if err := db.Create(&m).Error; err != nil {
		t.Fatal(err)
	}
	// A failing transcript write must roll back the status transition too.
	db.Exec(`CREATE TRIGGER reject_transcript BEFORE INSERT ON transcripts BEGIN SELECT RAISE(ABORT, 'disk failure'); END`)
	if _, err := svc.CompleteASRTask(m.ID, "one", "result", "[]", "[]", nil, time.Time{}); err == nil {
		t.Fatal("expected write failure")
	}
	db.First(&m, m.ID)
	if m.Status != "processing" {
		t.Fatal("failed write marked completed")
	}
	db.Exec(`DROP TRIGGER reject_transcript`)
	changed, err := svc.CompleteASRTask(m.ID, "one", "result", "[]", "[]", nil, time.Time{})
	if err != nil || !changed {
		t.Fatalf("complete: %v %v", changed, err)
	}
	changed, err = svc.CompleteASRTask(m.ID, "one", "duplicate", "[]", "[]", nil, time.Time{})
	if err != nil || changed {
		t.Fatalf("duplicate: %v %v", changed, err)
	}
	var tr models.Transcript
	db.Where("meeting_id = ?", m.ID).First(&tr)
	if tr.Text != "Result." {
		t.Fatalf("transcript = %q", tr.Text)
	}
}

func TestStaleASRResultCannotOverwriteNewTask(t *testing.T) {
	db := setupMeetingTestDB(t)
	svc := NewMeetingService(db)
	m := models.Meeting{Title: "job", StartTime: time.Now(), Status: "upgrading", TaskID: "new", UserID: 1}
	db.Create(&m)
	changed, err := svc.CompleteASRTask(m.ID, "old", "stale", "[]", "[]", nil, time.Time{})
	if err != nil || changed {
		t.Fatalf("stale result applied: %v %v", changed, err)
	}
}
