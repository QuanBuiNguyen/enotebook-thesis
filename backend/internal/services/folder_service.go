package services

import (
	"errors"
	"strings"

	"cohere-stt-backend/internal/models"

	"gorm.io/gorm"
)

// W12 (phần tổ chức dữ liệu) — thư mục cá nhân.
//
// Nguyên tắc có chủ ý:
//   - Thư mục là của RIÊNG một người dùng; không có chia sẻ ở bước này, nên quy tắc
//     nhìn thấy cuộc họp không đổi.
//   - Xoá thư mục chỉ BỎ GÁN, không xoá cuộc họp và không đụng file.
//   - Mọi thao tác với thư mục của người khác trả cùng một lỗi "không tìm thấy".
var (
	// ErrFolderNotFound — không có thư mục, hoặc không thuộc người gọi.
	ErrFolderNotFound = errors.New("không tìm thấy thư mục")
	// ErrFolderNameRequired — tên thư mục không được rỗng.
	ErrFolderNameRequired = errors.New("tên thư mục không được để trống")
	// ErrFolderDuplicateName — đã có thư mục cùng tên trong danh sách của người gọi.
	ErrFolderDuplicateName = errors.New("đã có thư mục cùng tên")
	// ErrFolderNameTooLong — tên dài quá giới hạn; từ chối chứ không cắt âm thầm.
	ErrFolderNameTooLong = errors.New("tên thư mục quá dài (tối đa 120 ký tự)")
)

const folderNameMaxLength = 120

// normalizeFolderName — chuẩn hoá để so trùng: bỏ khoảng trắng thừa, không phân
// biệt hoa/thường (người dùng không phân biệt "Quý 3" và "quý 3").
func normalizeFolderName(name string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(name)), " "))
}

// CreateFolder — tạo thư mục cho chính người gọi.
func (s *MeetingService) CreateFolder(userID, orgID uint, name string) (*models.Folder, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return nil, ErrFolderNameRequired
	}
	if len([]rune(trimmed)) > folderNameMaxLength {
		return nil, ErrFolderNameTooLong
	}

	var existing []models.Folder
	if err := s.db.Where("user_id = ?", userID).Find(&existing).Error; err != nil {
		return nil, err
	}
	for _, folder := range existing {
		if normalizeFolderName(folder.Name) == normalizeFolderName(trimmed) {
			return nil, ErrFolderDuplicateName
		}
	}

	folder := models.Folder{UserID: userID, OrgID: orgID, Name: trimmed}
	if err := s.db.Create(&folder).Error; err != nil {
		return nil, err
	}
	return &folder, nil
}

// ListFolders — thư mục của người gọi, kèm số cuộc họp (không đếm cuộc họp trong
// thùng rác và cuộc họp ngoài phạm vi của người gọi).
func (s *MeetingService) ListFolders(userID, orgID uint, role string) ([]models.FolderSummary, error) {
	var folders []models.Folder
	if err := s.db.Where("user_id = ?", userID).Order("name ASC").Find(&folders).Error; err != nil {
		return nil, err
	}

	summaries := make([]models.FolderSummary, 0, len(folders))
	for _, folder := range folders {
		var count int64
		// accessibleMeetingsQuery đã loại cuộc họp trong thùng rác và áp phạm vi.
		if err := s.accessibleMeetingsQuery(userID, orgID, role).
			Where("meetings.folder_id = ?", folder.ID).Count(&count).Error; err != nil {
			return nil, err
		}
		summaries = append(summaries, models.FolderSummary{Folder: folder, MeetingCount: count})
	}
	return summaries, nil
}

// RenameFolder — đổi tên thư mục của chính người gọi.
func (s *MeetingService) RenameFolder(folderID, userID uint, name string) (*models.Folder, error) {
	var folder models.Folder
	if err := s.db.Where("id = ? AND user_id = ?", folderID, userID).First(&folder).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrFolderNotFound
		}
		return nil, err
	}

	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return nil, ErrFolderNameRequired
	}
	if len([]rune(trimmed)) > folderNameMaxLength {
		return nil, ErrFolderNameTooLong
	}

	var others []models.Folder
	if err := s.db.Where("user_id = ? AND id <> ?", userID, folderID).Find(&others).Error; err != nil {
		return nil, err
	}
	for _, other := range others {
		if normalizeFolderName(other.Name) == normalizeFolderName(trimmed) {
			return nil, ErrFolderDuplicateName
		}
	}

	folder.Name = trimmed
	if err := s.db.Save(&folder).Error; err != nil {
		return nil, err
	}
	return &folder, nil
}

// DeleteFolder — xoá thư mục và BỎ GÁN cuộc họp trong đó (không xoá cuộc họp).
// Trả về số cuộc họp được bỏ gán để người dùng thấy việc gì đã xảy ra.
func (s *MeetingService) DeleteFolder(folderID, userID uint) (int64, error) {
	var folder models.Folder
	if err := s.db.Where("id = ? AND user_id = ?", folderID, userID).First(&folder).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, ErrFolderNotFound
		}
		return 0, err
	}

	var unfiled int64
	err := s.db.Transaction(func(tx *gorm.DB) error {
		// Bỏ gán bằng một câu lệnh nêu rõ bảng: cuộc họp chỉ mất chỗ xếp, không mất gì khác.
		res := hardTx(tx).Table("meetings").Where("folder_id = ?", folderID).Update("folder_id", nil)
		if res.Error != nil {
			return res.Error
		}
		unfiled = res.RowsAffected
		// Chia sẻ của thư mục bị xoá không được để lại mồ côi.
		if err := hardTx(tx).Where("folder_id = ?", folderID).Delete(&models.FolderShare{}).Error; err != nil {
			return err
		}
		return tx.Delete(&models.Folder{}, folderID).Error
	})
	if err != nil {
		return 0, err
	}
	return unfiled, nil
}

// AssignMeetingsToFolder — xếp một hoặc nhiều cuộc họp vào thư mục (folderID nil =
// bỏ khỏi thư mục). Toàn bộ cùng thành công hoặc không đổi gì.
func (s *MeetingService) AssignMeetingsToFolder(ids []uint, folderID *uint, userID, orgID uint, role string) (int, error) {
	unique, err := NormalizeMeetingIDs(ids)
	if err != nil {
		return 0, err
	}
	if folderID != nil {
		var folder models.Folder
		if err := s.db.Where("id = ? AND user_id = ?", *folderID, userID).First(&folder).Error; err != nil {
			return 0, ErrFolderNotFound
		}
	}

	var moved int
	err = s.db.Transaction(func(tx *gorm.DB) error {
		for _, id := range unique {
			// Xếp thư mục là đường ghi: người chỉ được XEM không được xếp.
			if _, err := meetingForEditTx(tx, id, userID, orgID, role); err != nil {
				return err
			}
		}
		for _, id := range unique {
			if err := tx.Model(&models.Meeting{}).Where("id = ?", id).
				Update("folder_id", folderID).Error; err != nil {
				return err
			}
			moved++
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return moved, nil
}

// MeetingListFilter — bộ lọc tuỳ chọn cho danh sách cuộc họp.
type MeetingListFilter struct {
	// FolderID: chỉ lấy cuộc họp trong thư mục này.
	FolderID *uint
	// Unfiled: chỉ lấy cuộc họp chưa xếp vào thư mục nào.
	Unfiled bool
	// Statuses: chỉ lấy cuộc họp có trạng thái nằm trong danh sách này (W09).
	//
	// Phải lọc Ở SQL, không lọc sau khi phân trang: lọc sau thì trang 2 của một bộ lọc
	// trạng thái sẽ là "trang 2 của toàn bộ danh sách, rồi lọc" — sai và thiếu dữ liệu.
	// Nhóm "đang xử lý" truyền hai giá trị {"processing","upgrading"}.
	Statuses []string
}

// apply — áp bộ lọc vào truy vấn (tách riêng để danh sách có phân trang và không
// phân trang dùng chung đúng một định nghĩa).
func (f MeetingListFilter) apply(query *gorm.DB) *gorm.DB {
	if f.FolderID != nil {
		query = query.Where("meetings.folder_id = ?", *f.FolderID)
	}
	if f.Unfiled {
		query = query.Where("meetings.folder_id IS NULL")
	}
	if len(f.Statuses) > 0 {
		query = query.Where("meetings.status IN ?", f.Statuses)
	}
	return query
}
