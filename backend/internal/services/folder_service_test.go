package services

import (
	"errors"
	"strings"
	"testing"
	"time"

	"cohere-stt-backend/internal/models"
)

// W12 (tổ chức dữ liệu) — thư mục cá nhân: xếp cuộc họp, không đổi quy tắc nhìn
// thấy, và xoá thư mục KHÔNG xoá cuộc họp.

func setupFolders(t *testing.T) (*MeetingService, *models.Meeting) {
	t.Helper()
	db := setupMeetingTestDB(t)
	svc := NewMeetingServiceWithStorage(db, t.TempDir())
	meeting, err := svc.CreateMeeting("họp để xếp thư mục", "", time.Now(), time.Now(), 1)
	if err != nil {
		t.Fatalf("tạo cuộc họp: %v", err)
	}
	return svc, meeting
}

func TestCreateFolder_TrimsAndRejectsDuplicatesAndBadNames(t *testing.T) {
	svc, _ := setupFolders(t)

	folder, err := svc.CreateFolder(1, 1, "  Quý 3  ")
	if err != nil {
		t.Fatalf("tạo thư mục: %v", err)
	}
	if folder.Name != "Quý 3" {
		t.Fatalf("tên phải được cắt khoảng trắng thừa, nhận %q", folder.Name)
	}

	// Trùng tên chỉ khác hoa/thường và khoảng trắng vẫn là trùng.
	if _, err := svc.CreateFolder(1, 1, "quý   3"); !errors.Is(err, ErrFolderDuplicateName) {
		t.Fatalf("phải từ chối trùng tên, nhận %v", err)
	}
	if _, err := svc.CreateFolder(1, 1, "   "); !errors.Is(err, ErrFolderNameRequired) {
		t.Fatalf("phải từ chối tên rỗng, nhận %v", err)
	}
	if _, err := svc.CreateFolder(1, 1, strings.Repeat("x", 200)); !errors.Is(err, ErrFolderNameTooLong) {
		t.Fatalf("phải từ chối tên quá dài (không cắt âm thầm), nhận %v", err)
	}

	// Người khác được dùng cùng tên: thư mục là của riêng từng người.
	if _, err := svc.CreateFolder(2, 1, "Quý 3"); err != nil {
		t.Fatalf("người khác phải tạo được thư mục cùng tên: %v", err)
	}
}

func TestFolders_AreIsolatedPerUser(t *testing.T) {
	svc, _ := setupFolders(t)
	folder, err := svc.CreateFolder(1, 1, "Của tôi")
	if err != nil {
		t.Fatal(err)
	}

	list, err := svc.ListFolders(2, 1, "member")
	if err != nil {
		t.Fatalf("danh sách: %v", err)
	}
	for _, item := range list {
		if item.ID == folder.ID {
			t.Fatal("người khác không được thấy thư mục của tôi")
		}
	}
	if _, err := svc.RenameFolder(folder.ID, 2, "đổi trộm"); !errors.Is(err, ErrFolderNotFound) {
		t.Fatalf("người khác không được đổi tên thư mục, nhận %v", err)
	}
	if _, err := svc.DeleteFolder(folder.ID, 2); !errors.Is(err, ErrFolderNotFound) {
		t.Fatalf("người khác không được xoá thư mục, nhận %v", err)
	}
	var stillThere int64
	svc.GetDB().Model(&models.Folder{}).Where("id = ?", folder.ID).Count(&stillThere)
	if stillThere != 1 {
		t.Fatal("thư mục phải còn nguyên sau các lần bị từ chối")
	}
}

func TestAssignMeetingsToFolder_UsesScopeAndPersonalFolders(t *testing.T) {
	svc, meeting := setupFolders(t)
	mine, err := svc.CreateFolder(1, 1, "Việc cá nhân")
	if err != nil {
		t.Fatal(err)
	}
	theirs, err := svc.CreateFolder(2, 1, "Thư mục người khác")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := svc.AssignMeetingsToFolder([]uint{meeting.ID}, &mine.ID, 1, 1, "member"); err != nil {
		t.Fatalf("xếp cuộc họp của mình: %v", err)
	}
	var reloaded models.Meeting
	if err := svc.GetDB().First(&reloaded, meeting.ID).Error; err != nil {
		t.Fatal(err)
	}
	if reloaded.FolderID == nil || *reloaded.FolderID != mine.ID {
		t.Fatalf("cuộc họp phải nằm trong thư mục %d", mine.ID)
	}

	// Thư mục của người khác: không xếp được, kể cả khi cuộc họp trong phạm vi.
	if _, err := svc.AssignMeetingsToFolder([]uint{meeting.ID}, &theirs.ID, 1, 1, "member"); !errors.Is(err, ErrFolderNotFound) {
		t.Fatalf("phải từ chối thư mục của người khác, nhận %v", err)
	}
	// Cuộc họp ngoài phạm vi: người khác dùng thư mục CỦA HỌ để xếp cuộc họp của tôi
	// ⇒ từ chối, và không xếp phần nào.
	folderOfOther, err := svc.CreateFolder(2, 1, "Thư mục của người khác 2")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AssignMeetingsToFolder([]uint{meeting.ID}, &folderOfOther.ID, 2, 1, "member"); !errors.Is(err, ErrMeetingOutOfScope) {
		t.Fatalf("phải từ chối cuộc họp ngoài phạm vi, nhận %v", err)
	}
	if err := svc.GetDB().First(&reloaded, meeting.ID).Error; err != nil {
		t.Fatal(err)
	}
	if reloaded.FolderID == nil || *reloaded.FolderID != mine.ID {
		t.Fatal("lần bị từ chối không được đổi thư mục của cuộc họp")
	}
	// Bỏ khỏi thư mục.
	if _, err := svc.AssignMeetingsToFolder([]uint{meeting.ID}, nil, 1, 1, "member"); err != nil {
		t.Fatalf("bỏ khỏi thư mục: %v", err)
	}
	if err := svc.GetDB().First(&reloaded, meeting.ID).Error; err != nil {
		t.Fatal(err)
	}
	if reloaded.FolderID != nil {
		t.Fatal("sau khi bỏ, cuộc họp không được còn thư mục")
	}
}

func TestDeleteFolder_KeepsMeetings(t *testing.T) {
	svc, meeting := setupFolders(t)
	folder, err := svc.CreateFolder(1, 1, "Sắp xoá")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AssignMeetingsToFolder([]uint{meeting.ID}, &folder.ID, 1, 1, "member"); err != nil {
		t.Fatal(err)
	}

	unfiled, err := svc.DeleteFolder(folder.ID, 1)
	if err != nil {
		t.Fatalf("xoá thư mục: %v", err)
	}
	if unfiled != 1 {
		t.Fatalf("phải báo 1 cuộc họp được bỏ khỏi thư mục, nhận %d", unfiled)
	}
	// Cuộc họp PHẢI còn, chỉ mất chỗ xếp.
	kept, err := svc.GetMeeting(meeting.ID)
	if err != nil {
		t.Fatalf("xoá thư mục không được xoá cuộc họp: %v", err)
	}
	if kept.FolderID != nil {
		t.Fatal("cuộc họp phải được bỏ khỏi thư mục đã xoá")
	}
	var folders int64
	svc.GetDB().Model(&models.Folder{}).Where("id = ?", folder.ID).Count(&folders)
	if folders != 0 {
		t.Fatal("thư mục phải bị xoá")
	}
}

func TestListFolders_CountsOnlyVisibleAndNotTrashedMeetings(t *testing.T) {
	svc, meeting := setupFolders(t)
	folder, err := svc.CreateFolder(1, 1, "Đang dùng")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AssignMeetingsToFolder([]uint{meeting.ID}, &folder.ID, 1, 1, "member"); err != nil {
		t.Fatal(err)
	}

	countFor := func(userID uint) int64 {
		t.Helper()
		list, err := svc.ListFolders(userID, 1, "member")
		if err != nil {
			t.Fatalf("danh sách: %v", err)
		}
		for _, item := range list {
			if item.ID == folder.ID {
				return item.MeetingCount
			}
		}
		return -1
	}

	if got := countFor(1); got != 1 {
		t.Fatalf("chủ thư mục phải đếm 1 cuộc họp, nhận %d", got)
	}
	// Vào thùng rác thì không còn được đếm (thư mục không giữ lại thứ đã bị dọn khỏi tầm nhìn).
	if _, err := svc.TrashMeetingsScoped([]uint{meeting.ID}, 1, 1, "member", ""); err != nil {
		t.Fatalf("vào thùng rác: %v", err)
	}
	if got := countFor(1); got != 0 {
		t.Fatalf("cuộc họp trong thùng rác không được đếm vào thư mục, nhận %d", got)
	}
	if _, err := svc.RestoreMeetingsScoped([]uint{meeting.ID}, 1, 1, "member"); err != nil {
		t.Fatalf("khôi phục: %v", err)
	}
	if got := countFor(1); got != 1 {
		t.Fatalf("khôi phục xong phải được đếm lại, nhận %d", got)
	}
}

func TestMeetingListFilter_FiltersByFolderAndUnfiled(t *testing.T) {
	svc, meeting := setupFolders(t)
	other, err := svc.CreateMeeting("họp chưa xếp", "", time.Now(), time.Now(), 1)
	if err != nil {
		t.Fatal(err)
	}
	folder, err := svc.CreateFolder(1, 1, "Lọc thử")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AssignMeetingsToFolder([]uint{meeting.ID}, &folder.ID, 1, 1, "member"); err != nil {
		t.Fatal(err)
	}

	ids := func(filter MeetingListFilter) map[uint]bool {
		t.Helper()
		list, _, err := svc.GetMeetingsPaginatedInScope(1, 1, "member", 1, 500, "", "", filter)
		if err != nil {
			t.Fatalf("danh sách: %v", err)
		}
		out := map[uint]bool{}
		for _, m := range list {
			out[m.ID] = true
		}
		return out
	}

	inFolder := ids(MeetingListFilter{FolderID: &folder.ID})
	if !inFolder[meeting.ID] || inFolder[other.ID] {
		t.Fatalf("lọc theo thư mục sai: %v", inFolder)
	}
	unfiled := ids(MeetingListFilter{Unfiled: true})
	if unfiled[meeting.ID] || !unfiled[other.ID] {
		t.Fatalf("lọc 'chưa xếp' sai: %v", unfiled)
	}
	if !ids(MeetingListFilter{})[meeting.ID] {
		t.Fatal("không lọc thì phải thấy tất cả")
	}
}
