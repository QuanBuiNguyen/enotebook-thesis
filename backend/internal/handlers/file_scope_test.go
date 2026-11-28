package handlers

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cohere-stt-backend/internal/models"
	"cohere-stt-backend/internal/services"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// Vá lỗ phạm vi ở đường tệp/audio — kiểm ở tầng HTTP.
//
// Trước khi vá: `GET /files/:id` và `/files/:id/stream` tra tệp theo id rồi phát luôn, không kiểm
// người gọi có được thấy cuộc họp hay không ⇒ bất kỳ tài khoản nào cũng nghe được audio của mọi
// cuộc họp. `POST /files/upload` nhận `meeting_id` tuỳ ý nên gắn được tệp vào cuộc họp người khác.
//
// Ba điều khoá bằng test: ngoài phạm vi ⇒ 404 (KHÔNG phải 403 — không tiết lộ tệp có tồn tại);
// trong phạm vi ⇒ phát bình thường; tải lên vào cuộc họp không có quyền ghi ⇒ 404 và KHÔNG tạo dòng.

type fileScopeFixture struct {
	db     *gorm.DB
	app    *fiber.App
	auth   *services.AuthService
	svc    *services.MeetingService
	files  *services.FileService
	dir    string
	owner  models.User
	viewer models.User
	other  models.User
	meet   models.Meeting
	file   models.File
	binary []byte
}

func newFileScopeFixture(t *testing.T) *fileScopeFixture {
	t.Helper()
	db := setupHandlerTestDB(t)
	svc := services.NewMeetingService(db)
	// KHÔNG dùng t.TempDir(): trên Windows, Fiber giữ tay cầm tệp sau khi phục vụ nên bước dọn
	// của testing sẽ báo "file is being used by another process" và làm hỏng ca kiểm tra (dù
	// khẳng định đã đúng). Tự tạo thư mục và dọn theo kiểu cố gắng hết sức.
	dir, err := os.MkdirTemp("", "w12l-files-")
	if err != nil {
		t.Fatalf("tạo thư mục tạm: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	files := services.NewFileService(db, dir)
	auth := services.NewAuthService("w12l-file-local")
	suffix := strings.TrimPrefix(t.Name(), "Test")

	f := &fileScopeFixture{db: db, svc: svc, files: files, dir: dir, auth: auth}
	f.owner = models.User{Username: "w12l-owner-" + suffix, Role: "member", OrgID: 9621}
	f.viewer = models.User{Username: "w12l-viewer-" + suffix, Role: "member", OrgID: 9621}
	f.other = models.User{Username: "w12l-other-" + suffix, Role: "member", OrgID: 9622}
	for _, user := range []*models.User{&f.owner, &f.viewer, &f.other} {
		if err := db.Create(user).Error; err != nil {
			t.Fatalf("tạo người dùng: %v", err)
		}
	}

	meeting, err := svc.CreateMeeting("w12l cuộc họp có audio "+suffix, "", time.Now(), time.Now(), f.owner.ID)
	if err != nil {
		t.Fatalf("tạo cuộc họp: %v", err)
	}
	f.meet = *meeting

	f.binary = []byte("RIFF....WAVEfmt audio gia lap cho kiem thu pham vi")
	path := filepath.Join(dir, "audio.wav")
	if err := os.WriteFile(path, f.binary, 0o644); err != nil {
		t.Fatalf("ghi tệp audio giả: %v", err)
	}
	file := models.File{Filename: "audio.wav", Path: path, MeetingID: f.meet.ID}
	if err := db.Create(&file).Error; err != nil {
		t.Fatalf("tạo bản ghi tệp: %v", err)
	}
	f.file = file

	h := NewFileHandler(files)
	f.app = fiber.New()
	f.app.Get("/files/:id", AuthMiddleware(auth), h.DownloadFile)
	f.app.Get("/files/:id/stream", AuthMiddleware(auth), h.StreamFile)
	f.app.Post("/files/upload", AuthMiddleware(auth), h.UploadFile)
	return f
}

func (f *fileScopeFixture) token(t *testing.T, user models.User) string {
	t.Helper()
	token, err := f.auth.GenerateToken(user.ID, user.Username, user.Role, user.OrgID)
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	return token
}

func (f *fileScopeFixture) get(t *testing.T, user models.User, path string) (int, []byte, http.Header) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+f.token(t, user))
	resp, err := f.app.Test(req, -1)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, body, resp.Header
}

func (f *fileScopeFixture) upload(t *testing.T, user models.User, filename string, payload []byte, meetingID uint) int {
	t.Helper()
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(payload); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteField("meeting_id", itoa(meetingID)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	req, err := http.NewRequest(http.MethodPost, "/files/upload", &buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+f.token(t, user))
	req.Header.Set("Content-Type", writer.FormDataContentType())
	resp, err := f.app.Test(req, -1)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	return resp.StatusCode
}

func (f *fileScopeFixture) fileCount(t *testing.T) int64 {
	t.Helper()
	var count int64
	if err := f.db.Model(&models.File{}).Where("meeting_id = ?", f.meet.ID).Count(&count).Error; err != nil {
		t.Fatalf("đếm tệp: %v", err)
	}
	return count
}

// Chủ sở hữu: tải và phát bình thường (không được vá quá tay làm hỏng đường đang chạy).
func TestFileScope_OwnerCanDownloadAndStream(t *testing.T) {
	f := newFileScopeFixture(t)

	code, body, _ := f.get(t, f.owner, "/files/"+itoa(f.file.ID))
	if code != http.StatusOK || !bytes.Equal(body, f.binary) {
		t.Fatalf("chủ sở hữu phải tải được tệp (200 + đúng nội dung), nhận %d", code)
	}

	code, body, header := f.get(t, f.owner, "/files/"+itoa(f.file.ID)+"/stream")
	if code != http.StatusOK || !bytes.Equal(body, f.binary) {
		t.Fatalf("chủ sở hữu phải phát được audio, nhận %d", code)
	}
	if contentType := header.Get("Content-Type"); !strings.HasPrefix(contentType, "audio/") {
		t.Fatalf("phát audio phải trả Content-Type audio/*, nhận %q", contentType)
	}
}

// Người cùng tổ chức không được chia sẻ, và người khác tổ chức: 404 như tệp không tồn tại.
func TestFileScope_OutOfScopeGetsNotFound(t *testing.T) {
	f := newFileScopeFixture(t)

	for _, user := range []models.User{f.viewer, f.other} {
		code, body, _ := f.get(t, user, "/files/"+itoa(f.file.ID))
		if code != http.StatusNotFound {
			t.Fatalf("%s không được tải tệp ngoài phạm vi, nhận %d", user.Username, code)
		}
		if bytes.Contains(body, f.binary) {
			t.Fatalf("%s nhận được nội dung audio ngoài phạm vi — đây là lỗ rò dữ liệu", user.Username)
		}
		code, body, _ = f.get(t, user, "/files/"+itoa(f.file.ID)+"/stream")
		if code != http.StatusNotFound {
			t.Fatalf("%s không được phát audio ngoài phạm vi, nhận %d", user.Username, code)
		}
		if bytes.Contains(body, f.binary) {
			t.Fatalf("%s nhận được nội dung audio ngoài phạm vi — đây là lỗ rò dữ liệu", user.Username)
		}
	}
}

// Được chia sẻ thư mục mức xem: nghe được audio (nhất quán với danh sách/tìm kiếm/chat).
func TestFileScope_SharedFolderGrantsAudio(t *testing.T) {
	f := newFileScopeFixture(t)

	folder, err := f.svc.CreateFolder(f.owner.ID, f.owner.OrgID, "w12l thư mục audio")
	if err != nil {
		t.Fatalf("tạo thư mục: %v", err)
	}
	if _, err := f.svc.AssignMeetingsToFolder([]uint{f.meet.ID}, &folder.ID, f.owner.ID, f.owner.OrgID, f.owner.Role); err != nil {
		t.Fatalf("xếp cuộc họp vào thư mục: %v", err)
	}
	if _, err := f.svc.ShareFolder(folder.ID, f.owner.ID, f.owner.OrgID, f.owner.Role, f.viewer.ID, "view"); err != nil {
		t.Fatalf("chia sẻ thư mục: %v", err)
	}

	code, body, _ := f.get(t, f.viewer, "/files/"+itoa(f.file.ID)+"/stream")
	if code != http.StatusOK || !bytes.Equal(body, f.binary) {
		t.Fatalf("người được chia sẻ phải nghe được audio, nhận %d", code)
	}

	if _, err := f.svc.RevokeFolderShare(folder.ID, f.owner.ID, f.owner.OrgID, f.owner.Role, f.viewer.ID); err != nil {
		t.Fatalf("thu hồi: %v", err)
	}
	if code, _, _ := f.get(t, f.viewer, "/files/"+itoa(f.file.ID)+"/stream"); code != http.StatusNotFound {
		t.Fatalf("thu hồi rồi phải mất quyền nghe ngay, nhận %d", code)
	}
}

// Tải lên: ngoài quyền ghi ⇒ 404 và KHÔNG tạo dòng; chủ sở hữu ⇒ tạo được.
func TestFileScope_UploadRequiresWriteScope(t *testing.T) {
	f := newFileScopeFixture(t)
	before := f.fileCount(t)

	if code := f.upload(t, f.viewer, "len-len.wav", []byte("du lieu gia"), f.meet.ID); code != http.StatusNotFound {
		t.Fatalf("tải tệp vào cuộc họp không có quyền ghi phải là 404, nhận %d", code)
	}
	if code := f.upload(t, f.other, "len-len.wav", []byte("du lieu gia"), f.meet.ID); code != http.StatusNotFound {
		t.Fatalf("người khác tổ chức tải tệp phải là 404, nhận %d", code)
	}
	if after := f.fileCount(t); after != before {
		t.Fatalf("tải tệp ngoài phạm vi không được tạo dòng: %d → %d", before, after)
	}

	if code := f.upload(t, f.owner, "cua-chu.wav", []byte("du lieu gia"), f.meet.ID); code != http.StatusCreated {
		t.Fatalf("chủ sở hữu phải tải tệp lên được, nhận %d", code)
	}
	if after := f.fileCount(t); after != before+1 {
		t.Fatalf("tải tệp hợp lệ phải tạo đúng một dòng: %d → %d", before, after)
	}
}
