package services

import (
	"cohere-stt-backend/internal/models"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type FileService struct {
	db        *gorm.DB
	uploadDir string
}

func NewFileService(db *gorm.DB, uploadDir string) *FileService {
	if _, err := os.Stat(uploadDir); os.IsNotExist(err) {
		if mkErr := os.Mkdir(uploadDir, 0755); mkErr != nil {
			log.Printf("Không tạo được thư mục tải lên %s: %v", uploadDir, mkErr)
		}
	}
	return &FileService{db: db, uploadDir: uploadDir}
}

func (s *FileService) SaveFile(filename string, src io.Reader, meetingID uint) (*models.File, error) {
	originalName := cleanDisplayFilename(filename)
	ext := strings.ToLower(filepath.Ext(originalName))

	allowedExts := map[string]bool{
		".wav": true, ".mp3": true, ".m4a": true, ".mp4": true,
		".webm": true, ".ogg": true, ".flac": true, ".aac": true,
		".wma": true, ".opus": true, ".pcm": true,
	}
	if !allowedExts[ext] {
		return nil, fmt.Errorf("file type %s not allowed", ext)
	}

	storedName := uuid.NewString() + ext
	path := filepath.Join(s.uploadDir, storedName)
	dst, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	defer dst.Close()

	if _, err := io.Copy(dst, src); err != nil {
		return nil, err
	}

	file := &models.File{
		Filename:  originalName,
		Path:      path,
		MeetingID: meetingID,
	}
	if err := s.db.Create(file).Error; err != nil {
		return nil, err
	}
	return file, nil
}

func cleanDisplayFilename(filename string) string {
	name := strings.TrimSpace(filepath.Base(filename))
	replacer := strings.NewReplacer(
		"<", " ", ">", " ", ":", " ", `"`, " ", "/", " ", `\`, " ",
		"|", " ", "?", " ", "*", " ", "\r", " ", "\n", " ", "\t", " ",
	)
	name = replacer.Replace(name)
	name = strings.Join(strings.Fields(name), "_")
	name = strings.Trim(name, "._- ")
	if name == "" {
		return "tep_dinh_kem"
	}
	runes := []rune(name)
	if len(runes) > 120 {
		ext := filepath.Ext(name)
		base := strings.TrimSuffix(name, ext)
		baseRunes := []rune(base)
		maxBase := 120 - len([]rune(ext))
		if maxBase < 20 {
			maxBase = 20
		}
		if len(baseRunes) > maxBase {
			base = string(baseRunes[:maxBase])
		}
		name = strings.Trim(base, "._- ") + ext
	}
	return name
}

// GetFile — tra tệp theo id, KHÔNG kiểm tra phạm vi. Chỉ dùng cho việc nội bộ đã biết
// trước là có quyền (ví dụ liệt kê tệp của một cuộc họp vừa được kiểm phạm vi).
// Mọi đường phục vụ người dùng PHẢI dùng GetFileForUser.
func (s *FileService) GetFile(id uint) (*models.File, error) {
	var file models.File
	if err := s.db.First(&file, id).Error; err != nil {
		return nil, err
	}
	return &file, nil
}

// GetFileForUser — tệp nằm TRONG PHẠM VI người gọi: tệp thuộc cuộc họp họ được thấy
// (chủ sở hữu, hoặc cuộc họp trong thư mục được chia sẻ, hoặc admin cùng tổ chức).
//
// Vì sao phải làm ở tầng này: `/files/:id` là id số nguyên nhỏ, dò được. Không kiểm phạm vi thì
// bất kỳ tài khoản nào cũng tải được audio của mọi cuộc họp — kể cả khác tổ chức.
//
// Ngoài phạm vi trả gorm.ErrRecordNotFound, ĐÚNG như tệp không tồn tại: người dò id không phân
// biệt được "không có" với "không được xem".
func (s *FileService) GetFileForUser(fileID, userID, orgID uint, role string) (*models.File, error) {
	var file models.File
	if err := s.db.First(&file, fileID).Error; err != nil {
		return nil, err
	}
	var visible int64
	if err := accessibleMeetingsQuery(s.db, userID, orgID, role).
		Where("meetings.id = ?", file.MeetingID).Count(&visible).Error; err != nil {
		return nil, err
	}
	if visible == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	if !s.PathWithinUploadRoot(file.Path) {
		// Bản ghi trỏ ra ngoài thư mục tải lên (dữ liệu bẩn hoặc can thiệp): không phục vụ,
		// và coi như không có tệp — không đọc được gì ngoài gốc lưu trữ.
		return nil, gorm.ErrRecordNotFound
	}
	return &file, nil
}

// MeetingWritableByUser — người gọi có quyền GHI vào cuộc họp không (dùng cho tải tệp lên).
// Dùng lại đúng quy tắc của các đường ghi khác (`meetingForEditTx`), nên không thể lệch luật.
func (s *FileService) MeetingWritableByUser(meetingID, userID, orgID uint, role string) bool {
	if meetingID == 0 {
		return false
	}
	_, err := meetingForEditTx(s.db, meetingID, userID, orgID, role)
	return err == nil
}

// PathWithinUploadRoot — đường dẫn phải nằm trong thư mục tải lên.
func (s *FileService) PathWithinUploadRoot(path string) bool {
	root, err := filepath.Abs(s.uploadDir)
	if err != nil {
		return false
	}
	target, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
