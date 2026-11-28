package services

import (
	"errors"
	"strings"

	"cohere-stt-backend/internal/models"

	"gorm.io/gorm"
)

// W12 (phần chia sẻ) — chia sẻ thư mục trong cùng tổ chức.
//
// Quy tắc có chủ ý:
//   - Chỉ chủ thư mục (hoặc admin trong tổ chức) được chia sẻ/thu hồi/đổi mức.
//   - Chỉ chia sẻ được cho người CÙNG tổ chức: chia sẻ ra ngoài là đường rò dữ liệu.
//   - Thu hồi là xoá dòng; không có bộ nhớ đệm nên hiệu lực ngay ở truy vấn kế tiếp.
//   - `view` đọc được, `comment` hiện chưa có tính năng bình luận nên hành xử như
//     `view`, chỉ `edit` mới cho sửa dữ liệu cuộc họp.
var (
	ErrFolderShareSelf        = errors.New("không chia sẻ thư mục cho chính mình")
	ErrFolderPermissionBad    = errors.New("mức quyền không hợp lệ (view, comment, edit)")
	ErrFolderGranteeUnknown   = errors.New("người được chia sẻ không tồn tại")
	ErrFolderGranteeOtherOrg  = errors.New("chỉ chia sẻ được cho người cùng tổ chức")
	ErrFolderShareNotFound    = errors.New("không tìm thấy dòng chia sẻ")
	ErrFolderShareNeedsFolder = errors.New("thư mục không hợp lệ")
)

// folderOwnedBy — thư mục có thuộc người gọi không (admin trong tổ chức cũng được).
func (s *MeetingService) folderOwnedBy(folderID, userID, orgID uint, role string) (*models.Folder, error) {
	var folder models.Folder
	if err := s.db.First(&folder, folderID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrFolderNotFound
		}
		return nil, err
	}
	if folder.UserID == userID {
		return &folder, nil
	}
	if role == "admin" && folder.OrgID == orgID {
		return &folder, nil
	}
	// Không tiết lộ thư mục của người khác có tồn tại hay không.
	return nil, ErrFolderNotFound
}

// ShareFolder — cấp quyền trên thư mục cho một người cùng tổ chức; gọi lại sẽ ĐỔI mức quyền.
func (s *MeetingService) ShareFolder(folderID, actorUserID, actorOrgID uint, actorRole string, granteeUserID uint, permission string) (*models.FolderShare, error) {
	if folderID == 0 {
		return nil, ErrFolderShareNeedsFolder
	}
	permission = strings.ToLower(strings.TrimSpace(permission))
	if !models.FolderPermissionValid(permission) {
		return nil, ErrFolderPermissionBad
	}

	folder, err := s.folderOwnedBy(folderID, actorUserID, actorOrgID, actorRole)
	if err != nil {
		return nil, err
	}
	if granteeUserID == 0 {
		return nil, ErrFolderGranteeUnknown
	}
	if granteeUserID == folder.UserID {
		return nil, ErrFolderShareSelf
	}

	var grantee models.User
	if err := s.db.First(&grantee, granteeUserID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrFolderGranteeUnknown
		}
		return nil, err
	}
	if grantee.OrgID != folder.OrgID {
		return nil, ErrFolderGranteeOtherOrg
	}

	var share models.FolderShare
	err = s.db.Where("folder_id = ? AND user_id = ?", folder.ID, grantee.ID).First(&share).Error
	switch {
	case err == nil:
		share.Permission = permission
		share.GrantedBy = actorUserID
		if saveErr := s.db.Save(&share).Error; saveErr != nil {
			return nil, saveErr
		}
	case errors.Is(err, gorm.ErrRecordNotFound):
		share = models.FolderShare{FolderID: folder.ID, UserID: grantee.ID, Permission: permission, GrantedBy: actorUserID}
		if createErr := s.db.Create(&share).Error; createErr != nil {
			return nil, createErr
		}
	default:
		return nil, err
	}
	return &share, nil
}

// RevokeFolderShare — thu hồi quyền; trả về true nếu đã xoá một dòng.
func (s *MeetingService) RevokeFolderShare(folderID, actorUserID, actorOrgID uint, actorRole string, granteeUserID uint) (bool, error) {
	if folderID == 0 {
		return false, ErrFolderShareNeedsFolder
	}
	folder, err := s.folderOwnedBy(folderID, actorUserID, actorOrgID, actorRole)
	if err != nil {
		return false, err
	}
	result := s.db.Where("folder_id = ? AND user_id = ?", folder.ID, granteeUserID).Delete(&models.FolderShare{})
	if result.Error != nil {
		return false, result.Error
	}
	if result.RowsAffected == 0 {
		return false, ErrFolderShareNotFound
	}
	return true, nil
}

// ListFolderShares — danh sách người đang được chia sẻ thư mục (kèm tên).
func (s *MeetingService) ListFolderShares(folderID, actorUserID, actorOrgID uint, actorRole string) ([]models.FolderShareView, error) {
	if folderID == 0 {
		return nil, ErrFolderShareNeedsFolder
	}
	folder, err := s.folderOwnedBy(folderID, actorUserID, actorOrgID, actorRole)
	if err != nil {
		return nil, err
	}

	var shares []models.FolderShare
	if err := s.db.Where("folder_id = ?", folder.ID).Order("id ASC").Find(&shares).Error; err != nil {
		return nil, err
	}
	views := make([]models.FolderShareView, 0, len(shares))
	for _, share := range shares {
		view := models.FolderShareView{FolderShare: share}
		var user models.User
		if err := s.db.First(&user, share.UserID).Error; err == nil {
			view.Username = user.Username
			view.FullName = user.FullName
		}
		views = append(views, view)
	}
	return views, nil
}

// FolderPermissionFor — mức quyền của một người trên một thư mục (rỗng nếu không được chia sẻ).
func (s *MeetingService) FolderPermissionFor(folderID, userID uint) (string, error) {
	if folderID == 0 || userID == 0 {
		return "", nil
	}
	var share models.FolderShare
	if err := s.db.Where("folder_id = ? AND user_id = ?", folderID, userID).First(&share).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", nil
		}
		return "", err
	}
	return share.Permission, nil
}

// ListFoldersSharedWithMe — thư mục người khác chia sẻ cho người gọi.
//
// Lọc lại theo tổ chức ở ĐÂY chứ không tin dữ liệu: quy tắc đã chặn chia sẻ khác tổ chức, nhưng
// dữ liệu cũ/di trú có thể còn dòng lạc, và chia sẻ khác tổ chức chính là đường rò dữ liệu.
// Số cuộc họp đếm bằng accessibleMeetingsQuery — đúng định nghĩa "cuộc họp người này được thấy".
func (s *MeetingService) ListFoldersSharedWithMe(userID, orgID uint) ([]models.SharedFolderView, error) {
	if userID == 0 {
		return nil, nil
	}
	var shares []models.FolderShare
	if err := s.db.Where("user_id = ?", userID).Order("folder_id ASC").Find(&shares).Error; err != nil {
		return nil, err
	}

	views := make([]models.SharedFolderView, 0, len(shares))
	for _, share := range shares {
		var folder models.Folder
		if err := s.db.First(&folder, share.FolderID).Error; err != nil {
			continue // thư mục đã bị xoá: dòng chia sẻ mồ côi, bỏ qua chứ không lỗi cả danh sách
		}
		if orgID != 0 && folder.OrgID != orgID {
			continue
		}
		if !models.FolderPermissionValid(share.Permission) {
			continue // dữ liệu bẩn không được coi là một mức quyền
		}

		view := models.SharedFolderView{Folder: folder, Permission: strings.ToLower(share.Permission)}
		var owner models.User
		if err := s.db.First(&owner, folder.UserID).Error; err == nil {
			view.OwnerUsername = owner.Username
			view.OwnerName = owner.FullName
		}
		var count int64
		if err := s.accessibleMeetingsQuery(userID, orgID, "member").
			Where("meetings.folder_id = ?", folder.ID).Count(&count).Error; err != nil {
			return nil, err
		}
		view.MeetingCount = count
		views = append(views, view)
	}
	return views, nil
}

// ListSharingCandidates — người cùng tổ chức để CHỌN khi chia sẻ thư mục.
//
// Đây chỉ là danh sách gợi ý, KHÔNG phải cấp quyền: việc cấp vẫn qua ShareFolder, nơi kiểm tra
// cùng tổ chức và "không chia sẻ cho chính mình" lần nữa — nên sửa biểu mẫu cũng không lách được.
func (s *MeetingService) ListSharingCandidates(orgID uint) ([]models.User, error) {
	var users []models.User
	if err := s.db.Where("org_id = ?", orgID).Order("username ASC").Find(&users).Error; err != nil {
		return nil, err
	}
	return users, nil
}
