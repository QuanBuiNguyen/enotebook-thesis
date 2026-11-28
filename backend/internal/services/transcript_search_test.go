package services

import (
	"testing"
	"time"

	"cohere-stt-backend/internal/database"
	"cohere-stt-backend/internal/models"
)

func TestSearchTranscripts(t *testing.T) {
	db := setupMeetingTestDB(t)
	if err := database.EnsureTranscriptFTS(db); err != nil {
		t.Fatalf("EnsureTranscriptFTS: %v", err)
	}
	svc := NewMeetingService(db)

	user := models.User{Username: "searcher", OrgID: 1, Role: "member"}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	other := models.User{Username: "other", OrgID: 1, Role: "member"}
	if err := db.Create(&other).Error; err != nil {
		t.Fatal(err)
	}

	mine, err := svc.CreateMeeting("Giao ban", "Desc", time.Now(), time.Now(), user.ID)
	if err != nil {
		t.Fatal(err)
	}
	theirs, err := svc.CreateMeeting("Hop khac", "Desc", time.Now(), time.Now(), other.ID)
	if err != nil {
		t.Fatal(err)
	}

	seed := func(mid uint, text, segments string) {
		t.Helper()
		if err := db.Create(&models.Transcript{MeetingID: mid, Text: text, Segments: segments}).Error; err != nil {
			t.Fatal(err)
		}
	}
	seed(mine.ID,
		"du an Cau Giay nghiem thu giai doan hai",
		`[{"text":"du an Cau Giay nghiem thu giai doan hai","start":12.5,"end":18.0,"speaker":"SPEAKER_1","confidence":0.9}]`)
	seed(theirs.ID, "nghiem thu cong trinh khac", `[]`)

	hits, err := svc.SearchTranscripts(user.ID, 1, "member", "nghiem thu", 10)
	if err != nil {
		t.Fatalf("SearchTranscripts: %v", err)
	}
	if len(hits) != 1 {
		t.Fatalf("expected 1 hit (scope member), got %d: %+v", len(hits), hits)
	}
	if hits[0].MeetingID != mine.ID {
		t.Fatalf("hit meeting = %d, want %d", hits[0].MeetingID, mine.ID)
	}
	if hits[0].Timestamp != 12.5 {
		t.Fatalf("hit timestamp = %v, want 12.5", hits[0].Timestamp)
	}

	adminHits, err := svc.SearchTranscripts(user.ID, 1, "admin", "nghiem thu", 10)
	if err != nil {
		t.Fatalf("SearchTranscripts admin: %v", err)
	}
	if len(adminHits) != 2 {
		t.Fatalf("expected 2 hits (scope admin cung org), got %d", len(adminHits))
	}
}

func TestFTSBackfillsExistingTranscriptsIdempotently(t *testing.T) {
	db := setupMeetingTestDB(t)
	tr := models.Transcript{MeetingID: 1, Text: "lichsu migration"}
	if err := db.Create(&tr).Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := database.EnsureTranscriptFTS(db); err != nil {
			t.Fatal(err)
		}
	}
	var count int64
	if err := db.Raw("SELECT count(*) FROM transcripts_fts WHERE transcripts_fts MATCH ?", "lichsu").Scan(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("existing transcript indexed %d times, want 1", count)
	}
	if err := db.Model(&tr).Update("text", "updatedhistory").Error; err != nil {
		t.Fatal(err)
	}
	db.Raw("SELECT count(*) FROM transcripts_fts WHERE transcripts_fts MATCH ?", "updatedhistory").Scan(&count)
	if count != 1 {
		t.Fatal("update trigger did not maintain index")
	}
}

// W12 — cuộc họp trong thùng rác không được xuất hiện trong tìm kiếm: truy vấn FTS
// viết bằng SQL thô nên không được GORM tự lọc, phải tự lọc deleted_at.
func TestSearchTranscripts_ExcludesTrashedMeetings(t *testing.T) {
	db := setupMeetingTestDB(t)
	if err := database.EnsureTranscriptFTS(db); err != nil {
		t.Fatalf("EnsureTranscriptFTS: %v", err)
	}
	svc := NewMeetingService(db)

	user := models.User{Username: "trash-searcher", OrgID: 1, Role: "member"}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	meeting, err := svc.CreateMeeting("Hop sap xoa", "Desc", time.Now(), time.Now(), user.ID)
	if err != nil {
		t.Fatal(err)
	}
	term := "thungracw12"
	if err := db.Create(&models.Transcript{MeetingID: meeting.ID, Text: term + " noi dung", Segments: `[]`}).Error; err != nil {
		t.Fatal(err)
	}

	hitsFor := func(why string) int {
		t.Helper()
		hits, err := svc.SearchTranscripts(user.ID, 1, "member", term, 10)
		if err != nil {
			t.Fatalf("SearchTranscripts (%s): %v", why, err)
		}
		n := 0
		for _, hit := range hits {
			if hit.MeetingID == meeting.ID {
				n++
			}
		}
		return n
	}

	if n := hitsFor("trước khi xoá"); n != 1 {
		t.Fatalf("trước khi xoá phải tìm thấy cuộc họp, thấy %d", n)
	}
	if _, err := svc.TrashMeetingsScoped([]uint{meeting.ID}, user.ID, 1, "member", ""); err != nil {
		t.Fatalf("vào thùng rác: %v", err)
	}
	if n := hitsFor("trong thùng rác"); n != 0 {
		t.Fatalf("cuộc họp trong thùng rác không được xuất hiện trong tìm kiếm, thấy %d", n)
	}
	if _, err := svc.RestoreMeetingsScoped([]uint{meeting.ID}, user.ID, 1, "member"); err != nil {
		t.Fatalf("khôi phục: %v", err)
	}
	if n := hitsFor("sau khôi phục"); n != 1 {
		t.Fatalf("sau khôi phục phải tìm thấy lại cuộc họp, thấy %d", n)
	}
}
