package services

import (
	"cohere-stt-backend/internal/models"
	"encoding/json"
	"testing"
	"time"
)

func TestRenameSpeakerAcrossMeeting(t *testing.T) {
	db := setupMeetingTestDB(t)
	service := NewMeetingService(db)

	user := models.User{Username: "renameuser", OrgID: 1, Role: "member"}
	db.Create(&user)
	meeting, _ := service.CreateMeeting("T", "D", time.Now(), time.Now().Add(time.Hour), user.ID)

	segs := `[{"text":"xin chao","start":0,"end":2,"speaker":"SPEAKER_1","confidence":0.9},` +
		`{"text":"vang a","start":2,"end":4,"speaker":"SPEAKER_2","confidence":0.8},` +
		`{"text":"tiep tuc","start":4,"end":6,"speaker":"SPEAKER_1","confidence":0.9}]`
	if err := service.UpdateTranscript(meeting.ID, "xin chao", segs, ""); err != nil {
		t.Fatalf("UpdateTranscript failed: %v", err)
	}

	n, err := service.RenameSpeakerAcrossMeeting(meeting.ID, user.ID, 1, "member", "SPEAKER_1", "Anh Tuan")
	if err != nil {
		t.Fatalf("RenameSpeakerAcrossMeeting failed: %v", err)
	}
	if n != 2 {
		t.Fatalf("want 2 segments renamed, got %d", n)
	}

	var transcript models.Transcript
	db.Where("meeting_id = ?", meeting.ID).First(&transcript)
	var segments []models.Segment
	if err := json.Unmarshal([]byte(transcript.Segments), &segments); err != nil {
		t.Fatalf("segments not valid JSON: %v", err)
	}
	for _, sg := range segments {
		if sg.Speaker == "SPEAKER_1" {
			t.Fatalf("label cu van con: %+v", sg)
		}
	}
	if segments[0].Speaker != "Anh Tuan" || segments[2].Speaker != "Anh Tuan" {
		t.Fatalf("rename chua lan het: %+v", segments)
	}
	if segments[1].Speaker != "SPEAKER_2" {
		t.Fatalf("dong khong lien quan bi doi: %+v", segments[1])
	}

	if _, err := service.RenameSpeakerAcrossMeeting(meeting.ID, 9999, 1, "member", "SPEAKER_2", "X"); err == nil {
		t.Fatal("doi ten meeting cua user khac phai loi scope")
	}

	if _, err := service.RenameSpeakerAcrossMeeting(meeting.ID, user.ID, 1, "member", "  ", "X"); err == nil {
		t.Fatal("label rong phai bao loi")
	}
}
