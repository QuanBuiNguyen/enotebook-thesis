package services

import (
	"errors"
	"strings"
	"testing"
	"time"

	"cohere-stt-backend/internal/database"
	"cohere-stt-backend/internal/models"
)

// W12 (phần chia sẻ) — chia sẻ thư mục: đọc thì được (kể cả tìm kiếm/trích đoạn),
// ghi thì không, thu hồi có hiệu lực ngay, và không rò dữ liệu ra ngoài tổ chức.

type shareFixture struct {
	svc       *MeetingService
	owner     models.User
	viewer    models.User
	other     models.User
	admin     models.User
	folder    models.Folder
	term      string
	meetingID uint
}

func newShareFixture(t *testing.T) *shareFixture {
	t.Helper()
	db := setupMeetingTestDB(t)
	if err := database.EnsureTranscriptFTS(db); err != nil {
		t.Fatalf("EnsureTranscriptFTS: %v", err)
	}
	svc := NewMeetingService(db)
	// DB test dùng chung trong cả gói, nên tên đăng nhập phải riêng cho từng ca
	// (username có ràng buộc duy nhất) và từ khóa tìm kiếm cũng phải riêng.
	suffix := strings.Map(func(r rune) rune {
		if r == '/' || r == ' ' {
			return '-'
		}
		return r
	}, strings.TrimPrefix(t.Name(), "Test"))
	f := &shareFixture{svc: svc, term: "chiasew12" + strings.ToLower(suffix)}

	f.owner = models.User{Username: "share-owner-" + suffix, OrgID: 1, Role: "member"}
	f.viewer = models.User{Username: "share-viewer-" + suffix, OrgID: 1, Role: "member"}
	f.other = models.User{Username: "share-other-org-" + suffix, OrgID: 2, Role: "member"}
	f.admin = models.User{Username: "share-admin-" + suffix, OrgID: 1, Role: "admin"}
	for _, u := range []*models.User{&f.owner, &f.viewer, &f.other, &f.admin} {
		if err := db.Create(u).Error; err != nil {
			t.Fatalf("tạo người dùng: %v", err)
		}
	}

	folder, err := svc.CreateFolder(f.owner.ID, f.owner.OrgID, "Thư mục chia sẻ")
	if err != nil {
		t.Fatalf("tạo thư mục: %v", err)
	}
	f.folder = *folder

	meeting, err := svc.CreateMeeting("họp trong thư mục chia sẻ", "", time.Now(), time.Now(), f.owner.ID)
	if err != nil {
		t.Fatalf("tạo cuộc họp: %v", err)
	}
	if _, err := svc.AssignMeetingsToFolder([]uint{meeting.ID}, &f.folder.ID, f.owner.ID, f.owner.OrgID, "member"); err != nil {
		t.Fatalf("xếp cuộc họp vào thư mục: %v", err)
	}
	if err := db.Create(&models.Transcript{MeetingID: meeting.ID, Text: f.term + " nội dung biên bản", Segments: `[]`}).Error; err != nil {
		t.Fatalf("tạo biên bản: %v", err)
	}
	f.meetingID = meeting.ID
	return f
}

func (f *shareFixture) meeting() *models.Meeting {
	meeting, err := f.svc.GetMeeting(f.meetingID)
	if err != nil {
		panic(err)
	}
	return meeting
}

func (f *shareFixture) searchHits(user models.User) int {
	hits, err := f.svc.SearchTranscripts(user.ID, user.OrgID, user.Role, f.term, 10)
	if err != nil {
		panic(err)
	}
	n := 0
	for _, hit := range hits {
		if hit.MeetingID == f.meetingID {
			n++
		}
	}
	return n
}

func (f *shareFixture) canRead(user models.User) bool {
	_, err := f.svc.GetMeetingForScope(f.meetingID, user.ID, user.OrgID, user.Role)
	return err == nil
}

func TestShareFolder_RulesAndSharingDisabledByDefault(t *testing.T) {
	f := newShareFixture(t)

	// Chưa chia sẻ: người khác cùng tổ chức không thấy gì.
	if f.canRead(f.viewer) {
		t.Fatal("chưa chia sẻ thì người khác không được thấy cuộc họp")
	}

	// Mức quyền sai, tự chia sẻ cho mình, người không tồn tại, khác tổ chức.
	if _, err := f.svc.ShareFolder(f.folder.ID, f.owner.ID, 1, "member", f.viewer.ID, "owner"); !errors.Is(err, ErrFolderPermissionBad) {
		t.Fatalf("mức quyền lạ phải bị từ chối, nhận %v", err)
	}
	if _, err := f.svc.ShareFolder(f.folder.ID, f.owner.ID, 1, "member", f.owner.ID, "view"); !errors.Is(err, ErrFolderShareSelf) {
		t.Fatalf("chia sẻ cho chính mình phải bị từ chối, nhận %v", err)
	}
	if _, err := f.svc.ShareFolder(f.folder.ID, f.owner.ID, 1, "member", 999999, "view"); !errors.Is(err, ErrFolderGranteeUnknown) {
		t.Fatalf("người không tồn tại phải bị từ chối, nhận %v", err)
	}
	if _, err := f.svc.ShareFolder(f.folder.ID, f.owner.ID, 1, "member", f.other.ID, "view"); !errors.Is(err, ErrFolderGranteeOtherOrg) {
		t.Fatalf("chia sẻ ra ngoài tổ chức phải bị từ chối, nhận %v", err)
	}
	// Người khác không được chia sẻ thư mục của tôi (không tiết lộ là có tồn tại).
	if _, err := f.svc.ShareFolder(f.folder.ID, f.viewer.ID, 1, "member", f.viewer.ID, "edit"); !errors.Is(err, ErrFolderNotFound) {
		t.Fatalf("người không phải chủ phải bị từ chối, nhận %v", err)
	}

	// Chia sẻ lại cùng người = ĐỔI mức quyền, không tạo dòng thứ hai.
	if _, err := f.svc.ShareFolder(f.folder.ID, f.owner.ID, 1, "member", f.viewer.ID, "view"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ShareFolder(f.folder.ID, f.owner.ID, 1, "member", f.viewer.ID, "edit"); err != nil {
		t.Fatal(err)
	}
	shares, err := f.svc.ListFolderShares(f.folder.ID, f.owner.ID, 1, "member")
	if err != nil {
		t.Fatal(err)
	}
	if len(shares) != 1 || shares[0].Permission != "edit" || shares[0].Username != f.viewer.Username {
		t.Fatalf("danh sách chia sẻ sai: %+v", shares)
	}
}

func TestShareFolder_ViewReadsButCannotWrite(t *testing.T) {
	f := newShareFixture(t)
	if _, err := f.svc.ShareFolder(f.folder.ID, f.owner.ID, 1, "member", f.viewer.ID, models.FolderPermissionView); err != nil {
		t.Fatal(err)
	}

	if !f.canRead(f.viewer) {
		t.Fatal("người được chia sẻ ở mức view phải thấy cuộc họp")
	}
	// Tìm kiếm/trích đoạn cũng phải thấy, nếu không thì "chia sẻ" chỉ đúng nửa vời.
	if f.searchHits(f.viewer) != 1 {
		t.Fatal("mức view phải tìm thấy đoạn biên bản trong thư mục được chia sẻ")
	}

	// Nhưng mọi đường ghi đều bị từ chối, và không thay đổi dữ liệu.
	if _, err := f.svc.GetMeetingForEdit(f.meetingID, f.viewer.ID, 1, "member"); !errors.Is(err, ErrMeetingEditDenied) {
		t.Fatalf("view không được có quyền sửa, nhận %v", err)
	}
	if _, err := f.svc.TrashMeetingsScoped([]uint{f.meetingID}, f.viewer.ID, 1, "member", ""); !errors.Is(err, ErrMeetingEditDenied) {
		t.Fatalf("view không được xoá, nhận %v", err)
	}
	if _, err := f.svc.AssignMeetingsToFolder([]uint{f.meetingID}, nil, f.viewer.ID, 1, "member"); !errors.Is(err, ErrMeetingEditDenied) {
		t.Fatalf("view không được bỏ khỏi thư mục, nhận %v", err)
	}
	item := models.ActionItem{MeetingID: f.meetingID, UserID: f.owner.ID, Text: "việc trong họp"}
	if err := f.svc.GetDB().Create(&item).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.svc.ToggleActionItemDone(item.ID, f.viewer.ID, 1, "member", true); !errors.Is(err, ErrMeetingEditDenied) {
		t.Fatalf("view không được đánh dấu việc, nhận %v", err)
	}

	if f.meeting().DeletedAt.Valid {
		t.Fatal("cuộc họp không được bị xoá")
	}
	var reloaded models.ActionItem
	f.svc.GetDB().First(&reloaded, item.ID)
	if reloaded.Done {
		t.Fatal("việc không được bị đánh dấu xong")
	}

	// comment hiện chưa có tính năng bình luận nên hành xử như view — ghi rõ để không
	// ai tưởng nhầm là đã cho sửa.
	if _, err := f.svc.ShareFolder(f.folder.ID, f.owner.ID, 1, "member", f.viewer.ID, models.FolderPermissionComment); err != nil {
		t.Fatal(err)
	}
	if !f.canRead(f.viewer) {
		t.Fatal("mức comment vẫn phải đọc được")
	}
	if _, err := f.svc.GetMeetingForEdit(f.meetingID, f.viewer.ID, 1, "member"); !errors.Is(err, ErrMeetingEditDenied) {
		t.Fatalf("mức comment chưa cho sửa dữ liệu, nhận %v", err)
	}
}

func TestShareFolder_EditCanWriteAndRevokeIsImmediate(t *testing.T) {
	f := newShareFixture(t)
	if _, err := f.svc.ShareFolder(f.folder.ID, f.owner.ID, 1, "member", f.viewer.ID, models.FolderPermissionEdit); err != nil {
		t.Fatal(err)
	}

	if _, err := f.svc.GetMeetingForEdit(f.meetingID, f.viewer.ID, 1, "member"); err != nil {
		t.Fatalf("mức edit phải được sửa: %v", err)
	}
	if err := f.svc.ToggleActionItemDone(0, f.viewer.ID, 1, "member", true); err == nil {
		t.Fatal("ID việc không tồn tại phải lỗi")
	}

	// Thu hồi: mất quyền đọc ngay, và cuộc họp vẫn nguyên vẹn.
	revoked, err := f.svc.RevokeFolderShare(f.folder.ID, f.owner.ID, 1, "member", f.viewer.ID)
	if err != nil || !revoked {
		t.Fatalf("thu hồi: %v (%v)", revoked, err)
	}
	if f.canRead(f.viewer) {
		t.Fatal("thu hồi xong phải mất quyền đọc ngay")
	}
	if f.searchHits(f.viewer) != 0 {
		t.Fatal("thu hồi xong tìm kiếm không được trả về đoạn của cuộc họp")
	}
	if _, err := f.svc.GetMeetingForEdit(f.meetingID, f.viewer.ID, 1, "member"); !errors.Is(err, ErrMeetingOutOfScope) {
		t.Fatalf("thu hồi xong phải là ngoài phạm vi, nhận %v", err)
	}
	if _, err := f.svc.RevokeFolderShare(f.folder.ID, f.owner.ID, 1, "member", f.viewer.ID); !errors.Is(err, ErrFolderShareNotFound) {
		t.Fatalf("thu hồi lần hai phải báo không có dòng chia sẻ, nhận %v", err)
	}
	if f.meeting().DeletedAt.Valid {
		t.Fatal("thu hồi quyền không được đụng tới cuộc họp")
	}
}

func TestShareFolder_AccessFollowsFolderMembershipAndTrash(t *testing.T) {
	f := newShareFixture(t)
	if _, err := f.svc.ShareFolder(f.folder.ID, f.owner.ID, 1, "member", f.viewer.ID, models.FolderPermissionEdit); err != nil {
		t.Fatal(err)
	}
	if !f.canRead(f.viewer) {
		t.Fatal("phải thấy khi cuộc họp nằm trong thư mục được chia sẻ")
	}

	// Bỏ khỏi thư mục ⇒ mất quyền (quyền đi theo THƯ MỤC, không theo người).
	if _, err := f.svc.AssignMeetingsToFolder([]uint{f.meetingID}, nil, f.owner.ID, 1, "member"); err != nil {
		t.Fatal(err)
	}
	if f.canRead(f.viewer) {
		t.Fatal("ra khỏi thư mục thì phải mất quyền")
	}
	// Vào lại thư mục ⇒ có quyền lại.
	if _, err := f.svc.AssignMeetingsToFolder([]uint{f.meetingID}, &f.folder.ID, f.owner.ID, 1, "member"); err != nil {
		t.Fatal(err)
	}
	if !f.canRead(f.viewer) {
		t.Fatal("vào lại thư mục thì phải có quyền lại")
	}

	// Cuộc họp vào thùng rác thì người được chia sẻ cũng không thấy.
	if _, err := f.svc.TrashMeetingsScoped([]uint{f.meetingID}, f.owner.ID, 1, "member", ""); err != nil {
		t.Fatal(err)
	}
	if f.canRead(f.viewer) {
		t.Fatal("cuộc họp trong thùng rác không được lộ cho người được chia sẻ")
	}
	if f.searchHits(f.viewer) != 0 {
		t.Fatal("tìm kiếm không được trả về cuộc họp trong thùng rác")
	}
	// Chủ thư mục vẫn khôi phục được.
	if _, err := f.svc.RestoreMeetingsScoped([]uint{f.meetingID}, f.owner.ID, 1, "member"); err != nil {
		t.Fatalf("khôi phục: %v", err)
	}
	if !f.canRead(f.viewer) {
		t.Fatal("khôi phục xong phải thấy lại")
	}
}

func TestShareFolder_AdminScopeUnchangedAndFolderDeleteDropsShares(t *testing.T) {
	f := newShareFixture(t)
	if _, err := f.svc.ShareFolder(f.folder.ID, f.owner.ID, 1, "member", f.viewer.ID, models.FolderPermissionView); err != nil {
		t.Fatal(err)
	}

	// Admin trong tổ chức vẫn sửa được như trước (không bị thắt lại vì chia sẻ).
	if _, err := f.svc.GetMeetingForEdit(f.meetingID, f.admin.ID, 1, "admin"); err != nil {
		t.Fatalf("admin trong tổ chức phải giữ quyền sửa: %v", err)
	}
	// Admin tổ chức KHÁC thì không.
	if f.canRead(f.admin) && f.admin.OrgID != 1 {
		t.Fatal("admin tổ chức khác không được thấy")
	}
	var otherAdmin models.User
	if err := f.svc.GetDB().Where("username = ?", f.other.Username).First(&otherAdmin).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.GetMeetingForEdit(f.meetingID, otherAdmin.ID, otherAdmin.OrgID, "admin"); !errors.Is(err, ErrMeetingOutOfScope) {
		t.Fatalf("admin tổ chức khác phải bị từ chối, nhận %v", err)
	}

	// Xoá thư mục: dòng chia sẻ không được để lại mồ côi.
	if _, err := f.svc.DeleteFolder(f.folder.ID, f.owner.ID); err != nil {
		t.Fatal(err)
	}
	var orphan int64
	f.svc.GetDB().Model(&models.FolderShare{}).Where("folder_id = ?", f.folder.ID).Count(&orphan)
	if orphan != 0 {
		t.Fatalf("còn %d dòng chia sẻ mồ côi", orphan)
	}
	if f.canRead(f.viewer) {
		t.Fatal("thư mục bị xoá thì quyền phải hết")
	}
}
