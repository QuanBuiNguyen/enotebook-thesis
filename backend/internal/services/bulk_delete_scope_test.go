package services

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"cohere-stt-backend/internal/models"
)

func TestNormalizeMeetingIDs(t *testing.T) {
	t.Run("dedupe giữ thứ tự", func(t *testing.T) {
		got, err := NormalizeMeetingIDs([]uint{3, 1, 3, 2, 1})
		if err != nil {
			t.Fatalf("err = %v", err)
		}
		want := []uint{3, 1, 2}
		if len(got) != len(want) {
			t.Fatalf("got %v, want %v", got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("got %v, want %v", got, want)
			}
		}
	})

	t.Run("rỗng và ID 0 bị từ chối", func(t *testing.T) {
		for _, ids := range [][]uint{nil, {}, {0}, {1, 0}} {
			if _, err := NormalizeMeetingIDs(ids); !errors.Is(err, ErrNoMeetingIDs) {
				t.Fatalf("ids=%v: err=%v, muốn ErrNoMeetingIDs", ids, err)
			}
		}
	})
}

// Fixture cấp service: hai tổ chức, member + admin, đủ bảng con để chứng minh
// batch bị từ chối thì không có bản ghi nào bị xoá.
func newScopedDeleteFixture(t *testing.T) (*MeetingService, models.User, models.User, models.User, *models.Meeting, *models.Meeting) {
	t.Helper()
	db := setupMeetingTestDB(t)
	if err := db.AutoMigrate(&models.ActionItem{}, &models.MeetingNote{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	ownerA := models.User{Username: "w01svc-owner-a-" + t.Name(), Role: "member", OrgID: 1}
	ownerB := models.User{Username: "w01svc-owner-b-" + t.Name(), Role: "member", OrgID: 2}
	adminA := models.User{Username: "w01svc-admin-a-" + t.Name(), Role: "admin", OrgID: 1}
	for _, u := range []*models.User{&ownerA, &ownerB, &adminA} {
		if err := db.Create(u).Error; err != nil {
			t.Fatalf("create user: %v", err)
		}
	}
	svc := NewMeetingService(db)
	mA, err := svc.CreateMeeting("svc A", "", time.Now(), time.Now(), ownerA.ID)
	if err != nil {
		t.Fatalf("create A: %v", err)
	}
	mB, err := svc.CreateMeeting("svc B", "", time.Now(), time.Now(), ownerB.ID)
	if err != nil {
		t.Fatalf("create B: %v", err)
	}

	// Bản ghi con + file cho cả hai cuộc họp.
	dir := t.TempDir()
	for _, m := range []*models.Meeting{mA, mB} {
		db.Create(&models.Transcript{MeetingID: m.ID, Text: "nội dung"})
		db.Create(&models.Speaker{MeetingID: m.ID, Label: "SPEAKER_00"})
		db.Create(&models.MeetingAISummary{MeetingID: m.ID})
		db.Create(&models.MeetingNote{MeetingID: m.ID, UserID: m.UserID, Content: "note"})
		db.Create(&models.ActionItem{MeetingID: m.ID, UserID: m.UserID, Text: "task"})
		p := filepath.Join(dir, "audio-"+strconv.FormatUint(uint64(m.ID), 10)+".wav")
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatalf("write audio: %v", err)
		}
		db.Create(&models.File{Path: p, MeetingID: m.ID})
	}
	return svc, ownerA, ownerB, adminA, mA, mB
}

func assertMeetingFullyIntact(t *testing.T, svc *MeetingService, meetingID uint, why string) {
	t.Helper()
	db := svc.GetDB()
	counts := map[string]int64{}
	for name, model := range map[string]interface{}{
		"meetings":     &models.Meeting{},
		"transcripts":  &models.Transcript{},
		"speakers":     &models.Speaker{},
		"summaries":    &models.MeetingAISummary{},
		"notes":        &models.MeetingNote{},
		"action_items": &models.ActionItem{},
	} {
		var n int64
		db.Model(model).Where("meeting_id = ?", meetingID).Count(&n)
		counts[name] = n
	}
	// meetings dùng id, các bảng khác dùng meeting_id.
	var meetings int64
	db.Model(&models.Meeting{}).Where("id = ?", meetingID).Count(&meetings)
	counts["meetings"] = meetings
	for name, n := range counts {
		if n != 1 {
			t.Fatalf("%s: %s của cuộc họp %d phải còn 1 hàng, đếm được %d", why, name, meetingID, n)
		}
	}
}

func TestBulkDeleteMeetingsScoped_RefusesWholeBatch(t *testing.T) {
	svc, ownerA, _, _, mA, mB := newScopedDeleteFixture(t)

	if _, err := svc.BulkDeleteMeetingsScoped([]uint{mA.ID, mB.ID}, ownerA.ID, ownerA.OrgID, ownerA.Role); !errors.Is(err, ErrMeetingOutOfScope) {
		t.Fatalf("batch trộn: err=%v, muốn ErrMeetingOutOfScope", err)
	}
	assertMeetingFullyIntact(t, svc, mA.ID, "batch trộn (của mình)")
	assertMeetingFullyIntact(t, svc, mB.ID, "batch trộn (ngoài phạm vi)")

	if _, err := svc.BulkDeleteMeetingsScoped([]uint{987654}, ownerA.ID, ownerA.OrgID, ownerA.Role); !errors.Is(err, ErrMeetingOutOfScope) {
		t.Fatalf("ID không tồn tại: err=%v, muốn ErrMeetingOutOfScope", err)
	}
	assertMeetingFullyIntact(t, svc, mA.ID, "sau batch chỉ có ID không tồn tại")
}

func TestBulkDeleteMeetingsScoped_MemberOwnMeetingOnly(t *testing.T) {
	svc, ownerA, _, _, mA, mB := newScopedDeleteFixture(t)

	deleted, err := svc.BulkDeleteMeetingsScoped([]uint{mA.ID}, ownerA.ID, ownerA.OrgID, ownerA.Role)
	if err != nil || deleted != 1 {
		t.Fatalf("member xoá cuộc họp của mình: deleted=%d err=%v", deleted, err)
	}
	var n int64
	svc.GetDB().Model(&models.Meeting{}).Where("id = ?", mA.ID).Count(&n)
	if n != 0 {
		t.Fatalf("cuộc họp của mình phải bị xoá, còn %d", n)
	}
	// Bảng con của cuộc họp đã xoá cũng phải đi theo (DATA-01 ghi nhận phần còn thiếu;
	// các bảng DeleteMeeting đã dọn phải sạch ở đây).
	for name, model := range map[string]interface{}{
		"transcripts": &models.Transcript{},
		"speakers":    &models.Speaker{},
		"summaries":   &models.MeetingAISummary{},
		"files":       &models.File{},
	} {
		var c int64
		svc.GetDB().Model(model).Where("meeting_id = ?", mA.ID).Count(&c)
		if c != 0 {
			t.Fatalf("%s của cuộc họp đã xoá phải bằng 0, còn %d", name, c)
		}
	}
	assertMeetingFullyIntact(t, svc, mB.ID, "member chỉ xoá đúng cuộc họp của mình")
}

func TestBulkDeleteMeetingsScoped_AdminBoundedByOrg(t *testing.T) {
	svc, ownerA, _, adminA, mA, mB := newScopedDeleteFixture(t)

	if _, err := svc.BulkDeleteMeetingsScoped([]uint{mB.ID}, adminA.ID, adminA.OrgID, adminA.Role); !errors.Is(err, ErrMeetingOutOfScope) {
		t.Fatalf("admin khác tổ chức: err=%v, muốn ErrMeetingOutOfScope", err)
	}
	assertMeetingFullyIntact(t, svc, mB.ID, "admin khác tổ chức")

	deleted, err := svc.BulkDeleteMeetingsScoped([]uint{mA.ID}, adminA.ID, adminA.OrgID, adminA.Role)
	if err != nil || deleted != 1 {
		t.Fatalf("admin cùng tổ chức: deleted=%d err=%v", deleted, err)
	}
	if ownerA.ID == 0 {
		t.Fatal("fixture vô lý")
	}
}

func TestBulkDeleteMeetingsScoped_DedupesAndRemovesFilesAfterCommit(t *testing.T) {
	svc, ownerA, _, _, mA, _ := newScopedDeleteFixture(t)

	var f models.File
	svc.GetDB().Where("meeting_id = ?", mA.ID).First(&f)
	if f.Path == "" {
		t.Fatal("fixture thiếu file")
	}

	deleted, err := svc.BulkDeleteMeetingsScoped([]uint{mA.ID, mA.ID, mA.ID}, ownerA.ID, ownerA.OrgID, ownerA.Role)
	if err != nil {
		t.Fatalf("dedupe: err=%v", err)
	}
	if deleted != 1 {
		t.Fatalf("ba ID trùng phải xoá 1 cuộc họp, deleted=%d", deleted)
	}
	if _, err := os.Stat(f.Path); !os.IsNotExist(err) {
		t.Fatalf("file phải bị xoá sau khi commit, stat err=%v", err)
	}
}

func TestBulkDeleteMeetingsScoped_RefusalKeepsFiles(t *testing.T) {
	svc, ownerA, _, _, mA, mB := newScopedDeleteFixture(t)

	files := map[uint]string{}
	for _, id := range []uint{mA.ID, mB.ID} {
		var f models.File
		svc.GetDB().Where("meeting_id = ?", id).First(&f)
		files[id] = f.Path
	}

	if _, err := svc.BulkDeleteMeetingsScoped([]uint{mA.ID, mB.ID}, ownerA.ID, ownerA.OrgID, ownerA.Role); err == nil {
		t.Fatal("batch trộn phải lỗi")
	}
	for id, path := range files {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("file của cuộc họp %d không được xoá khi batch bị từ chối: %v", id, err)
		}
	}
}
