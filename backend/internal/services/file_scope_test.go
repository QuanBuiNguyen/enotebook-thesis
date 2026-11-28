package services

import (
	"errors"
	"path/filepath"
	"testing"

	"cohere-stt-backend/internal/models"

	"gorm.io/gorm"
)

// Vá lỗ phạm vi ở đường tệp/audio (W12: "mọi export phải kiểm tra scope").
//
// Vì sao cần lớp này: `/files/:id` là id số nguyên nhỏ nên dò được. Trước khi vá, hàm tra tệp
// không hề kiểm tra người gọi có được thấy cuộc họp chứa tệp hay không — nghĩa là bất kỳ tài khoản
// nào, kể cả khác tổ chức, cũng tải/phát được audio của mọi cuộc họp.
//
// Dùng lại fixture `newShareFixture` của W12 (chủ + người cùng tổ chức + người NGOÀI tổ chức +
// admin cùng tổ chức, một thư mục và một cuộc họp trong thư mục đó).

func fileServiceWithFixture(t *testing.T, f *shareFixture, path string) *FileService {
	t.Helper()
	dir := t.TempDir()
	if path == "" {
		path = filepath.Join(dir, "audio.wav")
	}
	file := models.File{Filename: "audio.wav", Path: path, MeetingID: f.meetingID}
	if err := f.svc.GetDB().Create(&file).Error; err != nil {
		t.Fatalf("tạo bản ghi tệp: %v", err)
	}
	return NewFileService(f.svc.GetDB(), dir)
}

func newFileServiceWithFixture(t *testing.T, f *shareFixture) *FileService {
	t.Helper()
	return fileServiceWithFixture(t, f, "")
}

func TestGetFileForUser_Scope(t *testing.T) {
	f := newShareFixture(t)
	svc := newFileServiceWithFixture(t, f)

	var file models.File
	if err := f.svc.GetDB().Where("meeting_id = ?", f.meetingID).First(&file).Error; err != nil {
		t.Fatalf("đọc bản ghi tệp: %v", err)
	}

	// Chủ sở hữu: đọc được.
	if _, err := svc.GetFileForUser(file.ID, f.owner.ID, f.owner.OrgID, f.owner.Role); err != nil {
		t.Fatalf("chủ sở hữu phải đọc được tệp của mình, nhận: %v", err)
	}
	// Admin cùng tổ chức: đọc được (quy tắc giống danh sách/tìm kiếm).
	if _, err := svc.GetFileForUser(file.ID, f.admin.ID, f.admin.OrgID, f.admin.Role); err != nil {
		t.Fatalf("admin cùng tổ chức phải đọc được, nhận: %v", err)
	}
	// Người cùng tổ chức NHƯNG không được chia sẻ: KHÔNG đọc được, và phải là "không tìm thấy".
	if _, err := svc.GetFileForUser(file.ID, f.viewer.ID, f.viewer.OrgID, f.viewer.Role); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("người không được chia sẻ phải nhận ErrRecordNotFound, nhận: %v", err)
	}
	// Người NGOÀI tổ chức: không đọc được.
	if _, err := svc.GetFileForUser(file.ID, f.other.ID, f.other.OrgID, f.other.Role); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("người ngoài tổ chức phải nhận ErrRecordNotFound, nhận: %v", err)
	}

	// Được chia sẻ thư mục ở mức xem: đọc được (nhất quán với danh sách/tìm kiếm/chat).
	if _, err := f.svc.ShareFolder(f.folder.ID, f.owner.ID, f.owner.OrgID, "member", f.viewer.ID, "view"); err != nil {
		t.Fatalf("chia sẻ thư mục: %v", err)
	}
	if _, err := svc.GetFileForUser(file.ID, f.viewer.ID, f.viewer.OrgID, f.viewer.Role); err != nil {
		t.Fatalf("người được chia sẻ phải nghe được audio, nhận: %v", err)
	}

	// Thu hồi: mất quyền NGAY.
	if _, err := f.svc.RevokeFolderShare(f.folder.ID, f.owner.ID, f.owner.OrgID, "member", f.viewer.ID); err != nil {
		t.Fatalf("thu hồi: %v", err)
	}
	if _, err := svc.GetFileForUser(file.ID, f.viewer.ID, f.viewer.OrgID, f.viewer.Role); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("sau thu hồi phải mất quyền ngay, nhận: %v", err)
	}
}

// Bản ghi trỏ ra ngoài thư mục tải lên thì không được phục vụ, kể cả với chủ sở hữu.
func TestGetFileForUser_RejectsPathOutsideRoot(t *testing.T) {
	f := newShareFixture(t)
	svc := fileServiceWithFixture(t, f, filepath.Join(string(filepath.Separator)+"etc", "passwd"))

	var file models.File
	if err := f.svc.GetDB().Where("meeting_id = ?", f.meetingID).First(&file).Error; err != nil {
		t.Fatalf("đọc bản ghi tệp: %v", err)
	}
	if _, err := svc.GetFileForUser(file.ID, f.owner.ID, f.owner.OrgID, f.owner.Role); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("đường dẫn ngoài gốc lưu trữ phải bị từ chối, nhận: %v", err)
	}
}

func TestMeetingWritableByUser(t *testing.T) {
	f := newShareFixture(t)
	svc := newFileServiceWithFixture(t, f)

	if !svc.MeetingWritableByUser(f.meetingID, f.owner.ID, f.owner.OrgID, f.owner.Role) {
		t.Fatal("chủ sở hữu phải ghi được")
	}
	if svc.MeetingWritableByUser(f.meetingID, f.viewer.ID, f.viewer.OrgID, f.viewer.Role) {
		t.Fatal("người chưa được chia sẻ không được ghi")
	}
	if svc.MeetingWritableByUser(f.meetingID, f.other.ID, f.other.OrgID, f.other.Role) {
		t.Fatal("người ngoài tổ chức không được ghi")
	}

	// Chia sẻ mức XEM: vẫn không được ghi — quyền ghi phải là `edit`.
	if _, err := f.svc.ShareFolder(f.folder.ID, f.owner.ID, f.owner.OrgID, "member", f.viewer.ID, "view"); err != nil {
		t.Fatalf("chia sẻ mức xem: %v", err)
	}
	if svc.MeetingWritableByUser(f.meetingID, f.viewer.ID, f.viewer.OrgID, f.viewer.Role) {
		t.Fatal("chia sẻ mức xem thì KHÔNG được ghi vào cuộc họp")
	}

	if _, err := f.svc.ShareFolder(f.folder.ID, f.owner.ID, f.owner.OrgID, "member", f.viewer.ID, "edit"); err != nil {
		t.Fatalf("chia sẻ mức sửa: %v", err)
	}
	if !svc.MeetingWritableByUser(f.meetingID, f.viewer.ID, f.viewer.OrgID, f.viewer.Role) {
		t.Fatal("chia sẻ mức sửa thì phải ghi được")
	}

	// Cuộc họp không tồn tại: không ghi được.
	if svc.MeetingWritableByUser(999999, f.owner.ID, f.owner.OrgID, f.owner.Role) {
		t.Fatal("cuộc họp không tồn tại thì không được ghi")
	}
}
