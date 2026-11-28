package services

import (
	"cohere-stt-backend/internal/models"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"reflect"
	"regexp"
	"strings"
	"time"
	"unicode"

	"gorm.io/gorm"
)

func escapeLike(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return s
}

type MeetingService struct {
	db *gorm.DB
	// storageRoot — gốc thư mục lưu file; dùng để chặn hàng đợi dọn file xoá
	// nhầm file ngoài phạm vi lưu trữ. Rỗng = không kiểm tra (đường dẫn cũ).
	storageRoot string
}

func NewMeetingService(db *gorm.DB) *MeetingService {
	return &MeetingService{db: db}
}

// NewMeetingServiceWithStorage — bản dùng ở production, biết gốc lưu trữ.
func NewMeetingServiceWithStorage(db *gorm.DB, storageRoot string) *MeetingService {
	return &MeetingService{db: db, storageRoot: storageRoot}
}

// MinTurnSeconds — turn ngắn hơn ngưỡng này ("Ừ", "Đồng ý"...) được gộp
// vào turn trước thay vì tạo record riêng, tránh spam tóm tắt per-turn.
const MinTurnSeconds = 2.0

func (s *MeetingService) GetDB() *gorm.DB {
	return s.db
}

func (s *MeetingService) GetMeetingByID(id uint, userID, orgID uint, role string) (*models.Meeting, error) {
	var meeting models.Meeting
	query := s.accessibleMeetingsQuery(userID, orgID, role)
	if err := query.Where("meetings.id = ?", id).First(&meeting).Error; err != nil {
		return nil, err
	}
	return &meeting, nil
}

func (s *MeetingService) GetTranscriptsByMeeting(meetingID uint) ([]models.Transcript, error) {
	var transcripts []models.Transcript
	if err := s.db.Where("meeting_id = ?", meetingID).Find(&transcripts).Error; err != nil {
		return nil, err
	}
	return transcripts, nil
}

func (s *MeetingService) CreateMeeting(title, description string, startTime, endTime time.Time, userID uint, source ...string) (*models.Meeting, error) {
	meetingSource := "meeting"
	if len(source) > 0 && source[0] != "" {
		meetingSource = source[0]
	}
	meeting := &models.Meeting{
		Title:       title,
		Description: description,
		StartTime:   startTime,
		EndTime:     endTime,
		UserID:      userID,
		Source:      meetingSource,
	}
	if err := s.db.Create(meeting).Error; err != nil {
		return nil, err
	}
	return meeting, nil
}

func (s *MeetingService) GetMeetings(userID uint) ([]models.Meeting, error) {
	var meetings []models.Meeting
	if err := s.db.Where("user_id = ?", userID).Order("start_time DESC").Find(&meetings).Error; err != nil {
		return nil, err
	}
	return meetings, nil
}

// ReplaceAttendees — ghi danh sách người tham dự của meeting (xóa cũ, thêm mới).
// names[i] tương ứng optional userIDs[i] (0 = khách ngoài hệ thống).
func (s *MeetingService) ReplaceAttendees(meetingID uint, names []string, userIDs []uint) error {
	if err := s.db.Where("meeting_id = ?", meetingID).Delete(&models.MeetingAttendee{}).Error; err != nil {
		return err
	}
	for i, name := range names {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		attendee := models.MeetingAttendee{MeetingID: meetingID, DisplayName: name, SortOrder: i}
		if i < len(userIDs) && userIDs[i] > 0 {
			uid := userIDs[i]
			attendee.UserID = &uid
		}
		if err := s.db.Create(&attendee).Error; err != nil {
			return err
		}
	}
	return nil
}

func (s *MeetingService) GetAttendees(meetingID uint) ([]models.MeetingAttendee, error) {
	var attendees []models.MeetingAttendee
	if err := s.db.Where("meeting_id = ?", meetingID).Order("sort_order ASC").Find(&attendees).Error; err != nil {
		return nil, err
	}
	return attendees, nil
}

// OpenTurn — mở TurnRecord mới cho một lượt phát biểu.
func (s *MeetingService) OpenTurn(meetingID uint, attendeeName string) (*models.TurnRecord, error) {
	turn := &models.TurnRecord{
		MeetingID:    meetingID,
		AttendeeName: attendeeName,
		StartedAt:    time.Now(),
	}
	if err := s.db.Create(turn).Error; err != nil {
		return nil, err
	}
	return turn, nil
}

// CloseTurn — đóng turn: lưu text snapshot + thời điểm kết thúc.
// Turn rỗng hoặc quá ngắn (< MinTurnSeconds, vd "Ừ", "Đồng ý") được gộp
// vào turn trước của cùng meeting thay vì tạo record riêng.
func (s *MeetingService) CloseTurn(turnID uint, textSnapshot string) error {
	var turn models.TurnRecord
	if err := s.db.First(&turn, turnID).Error; err != nil {
		return err
	}

	trimmed := strings.TrimSpace(textSnapshot)
	shortOrEmpty := trimmed == "" || time.Since(turn.StartedAt).Seconds() < MinTurnSeconds
	if shortOrEmpty {
		var prev models.TurnRecord
		err := s.db.Where("meeting_id = ? AND started_at < ?", turn.MeetingID, turn.StartedAt).
			Order("started_at DESC").First(&prev).Error
		if err == nil {
			if trimmed != "" {
				merged := strings.TrimSpace(prev.TextSnapshot)
				if merged != "" {
					merged += " " + trimmed
				} else {
					merged = trimmed
				}
				if err := s.db.Model(&prev).Update("text_snapshot", merged).Error; err != nil {
					return err
				}
			}
			return s.db.Delete(&turn).Error
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		// Không có turn trước để gộp: đóng như turn bình thường
	}

	return s.db.Model(&models.TurnRecord{}).Where("id = ?", turnID).
		Updates(map[string]interface{}{
			"ended_at":      time.Now(),
			"text_snapshot": textSnapshot,
		}).Error
}

func (s *MeetingService) GetTurns(meetingID uint) ([]models.TurnRecord, error) {
	var turns []models.TurnRecord
	if err := s.db.Where("meeting_id = ?", meetingID).Order("started_at ASC").Find(&turns).Error; err != nil {
		return nil, err
	}
	return turns, nil
}

// SetTurnSummary — lưu kết quả tóm tắt per-turn (phase 2).
func (s *MeetingService) SetTurnSummary(turnID uint, summary string) error {
	return s.db.Model(&models.TurnRecord{}).Where("id = ?", turnID).
		Update("summary_text", summary).Error
}

// GetTurnSummaries — toàn bộ summary_text của meeting (cho secretary pulse).
func (s *MeetingService) GetTurnSummaries(meetingID uint) ([]string, error) {
	var turns []models.TurnRecord
	if err := s.db.Where("meeting_id = ? AND summary_text != ''", meetingID).
		Order("started_at ASC").Find(&turns).Error; err != nil {
		return nil, err
	}
	out := make([]string, 0, len(turns))
	for _, t := range turns {
		out = append(out, fmt.Sprintf("%s: %s", t.AttendeeName, t.SummaryText))
	}
	return out, nil
}

// CountTurnSummaries — số turn đã có summary (trigger debounce theo count).
func (s *MeetingService) CountTurnSummaries(meetingID uint) (int64, error) {
	var n int64
	err := s.db.Model(&models.TurnRecord{}).
		Where("meeting_id = ? AND summary_text != ''", meetingID).Count(&n).Error
	return n, err
}

// SaveInsight — lưu một secretary insight.
func (s *MeetingService) SaveInsight(meetingID uint, kind, text string) (*models.SecretaryInsight, error) {
	insight := &models.SecretaryInsight{MeetingID: meetingID, Kind: kind, Text: text}
	if err := s.db.Create(insight).Error; err != nil {
		return nil, err
	}
	return insight, nil
}

// GetInsights — danh sách insight của meeting theo thời gian.
func (s *MeetingService) GetInsights(meetingID uint) ([]models.SecretaryInsight, error) {
	var insights []models.SecretaryInsight
	if err := s.db.Where("meeting_id = ?", meetingID).Order("created_at ASC").Find(&insights).Error; err != nil {
		return nil, err
	}
	return insights, nil
}

func (s *MeetingService) GetMeetingsPaginated(userID uint, page, limit int, search string) ([]models.Meeting, int64, error) {
	var meetings []models.Meeting
	var total int64

	db := s.db.Model(&models.Meeting{}).Where("user_id = ?", userID)

	if search != "" {
		escaped := escapeLike(search)
		db = db.Where("title LIKE ? ESCAPE '\\'", "%"+escaped+"%")
	}

	countDb := db.Session(&gorm.Session{})
	countDb.Count(&total)

	offset := (page - 1) * limit
	err := db.Order("start_time DESC").Offset(offset).Limit(limit).Find(&meetings).Error

	return meetings, total, err
}

func (s *MeetingService) GetMeetingsForScope(userID, orgID uint, role string, search string, source ...string) ([]models.Meeting, error) {
	first := ""
	if len(source) > 0 {
		first = source[0]
	}
	return s.GetMeetingsInScope(userID, orgID, role, search, first, MeetingListFilter{})
}

// GetMeetingsInScope — như trên nhưng có bộ lọc (W12: thư mục).
func (s *MeetingService) GetMeetingsInScope(userID, orgID uint, role, search, source string, filter MeetingListFilter) ([]models.Meeting, error) {
	var meetings []models.Meeting
	query := s.accessibleMeetingsQuery(userID, orgID, role)
	if search != "" {
		escaped := escapeLike(search)
		query = query.Where("meetings.title LIKE ? ESCAPE '\\'", "%"+escaped+"%")
	}
	if source != "" {
		query = query.Where("meetings.source = ?", source)
	}
	query = filter.apply(query)
	if err := query.Order("meetings.start_time DESC").Find(&meetings).Error; err != nil {
		return nil, err
	}
	return meetings, nil
}

func (s *MeetingService) GetMeetingsPaginatedForScope(userID, orgID uint, role string, page, limit int, search string, source ...string) ([]models.Meeting, int64, error) {
	first := ""
	if len(source) > 0 {
		first = source[0]
	}
	return s.GetMeetingsPaginatedInScope(userID, orgID, role, page, limit, search, first, MeetingListFilter{})
}

// GetMeetingsPaginatedInScope — như trên nhưng có bộ lọc (W12: thư mục).
func (s *MeetingService) GetMeetingsPaginatedInScope(userID, orgID uint, role string, page, limit int, search, source string, filter MeetingListFilter) ([]models.Meeting, int64, error) {
	var meetings []models.Meeting
	var total int64

	query := s.accessibleMeetingsQuery(userID, orgID, role)
	if search != "" {
		escaped := escapeLike(search)
		query = query.Where("meetings.title LIKE ? ESCAPE '\\'", "%"+escaped+"%")
	}
	if source != "" {
		query = query.Where("meetings.source = ?", source)
	}
	query = filter.apply(query)

	countQuery := query.Session(&gorm.Session{})
	countQuery.Count(&total)
	offset := (page - 1) * limit
	err := query.Order("meetings.start_time DESC").Offset(offset).Limit(limit).Find(&meetings).Error
	return meetings, total, err
}

func (s *MeetingService) GetMeetingForScope(id, userID, orgID uint, role string) (*models.Meeting, error) {
	var meeting models.Meeting
	query := s.accessibleMeetingsQuery(userID, orgID, role)
	if err := query.Where("meetings.id = ?", id).First(&meeting).Error; err != nil {
		return nil, err
	}
	return &meeting, nil
}

// sharedFolderClause — cuộc họp nằm trong thư mục được chia sẻ cho người gọi.
// Mọi đường đọc (danh sách, tìm kiếm, chi tiết, biên bản, chat, xuất) đều phải đi
// qua đây hoặc qua SearchTranscripts; sửa một nơi mà quên nơi kia là đường rò dữ liệu.
const sharedFolderClause = "meetings.folder_id IN (SELECT folder_shares.folder_id FROM folder_shares WHERE folder_shares.user_id = ?)"

const sharedFolderClauseFTS = "m.folder_id IN (SELECT folder_shares.folder_id FROM folder_shares WHERE folder_shares.user_id = ?)"

func accessibleMeetingsQuery(db *gorm.DB, userID, orgID uint, role string) *gorm.DB {
	query := db.Model(&models.Meeting{})
	if role == "admin" {
		return query.Joins("JOIN users ON users.id = meetings.user_id").
			Where("users.org_id = ? OR "+sharedFolderClause, orgID, userID)
	}
	return query.Where("meetings.user_id = ? OR "+sharedFolderClause, userID, userID)
}

// ErrMeetingEditDenied — cuộc họp đọc được (thư mục được chia sẻ ở mức view/comment)
// nhưng KHÔNG được sửa. Trả cùng 404 như ngoài phạm vi để không tiết lộ sự tồn tại.
var ErrMeetingEditDenied = errors.New("meeting not found")

// meetingForEditTx — lấy cuộc họp kèm KIỂM QUYỀN SỬA, dùng cho mọi đường ghi:
// chủ sở hữu, admin trong tổ chức, hoặc người được chia sẻ thư mục ở mức `edit`.
func meetingForEditTx(tx *gorm.DB, id, userID, orgID uint, role string, extra ...string) (*models.Meeting, error) {
	var meeting models.Meeting
	query := accessibleMeetingsQuery(tx, userID, orgID, role).Where("meetings.id = ?", id)
	for _, condition := range extra {
		if condition != "" {
			query = query.Where(condition)
		}
	}
	if err := query.First(&meeting).Error; err != nil {
		return nil, ErrMeetingOutOfScope
	}
	if meeting.UserID == userID || role == "admin" {
		return &meeting, nil
	}
	if meeting.FolderID == nil {
		return nil, ErrMeetingEditDenied
	}
	permission, err := FolderPermissionForTx(tx, *meeting.FolderID, userID)
	if err != nil {
		return nil, err
	}
	if models.FolderPermissionRank(permission) < models.FolderPermissionRank(models.FolderPermissionEdit) {
		return nil, ErrMeetingEditDenied
	}
	return &meeting, nil
}

// GetMeetingForEdit — bản dùng ngoài transaction.
func (s *MeetingService) GetMeetingForEdit(id, userID, orgID uint, role string) (*models.Meeting, error) {
	return meetingForEditTx(s.db, id, userID, orgID, role)
}

// FolderPermissionForTx — mức quyền đọc trong cùng phiên (dùng nội bộ transaction).
func FolderPermissionForTx(tx *gorm.DB, folderID, userID uint) (string, error) {
	if folderID == 0 || userID == 0 {
		return "", nil
	}
	var share models.FolderShare
	if err := tx.Where("folder_id = ? AND user_id = ?", folderID, userID).First(&share).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", nil
		}
		return "", err
	}
	return share.Permission, nil
}

func (s *MeetingService) accessibleMeetingsQuery(userID, orgID uint, role string) *gorm.DB {
	return accessibleMeetingsQuery(s.db, userID, orgID, role)
}

func (s *MeetingService) GetMeeting(id uint) (*models.Meeting, error) {
	var meeting models.Meeting
	if err := s.db.First(&meeting, id).Error; err != nil {
		return nil, err
	}
	return &meeting, nil
}

func (s *MeetingService) UpdateMeeting(id uint, title, description string, endTime time.Time, status string) (*models.Meeting, error) {
	var meeting models.Meeting
	if err := s.db.First(&meeting, id).Error; err != nil {
		return nil, err
	}
	if title != "" {
		meeting.Title = title
	}
	if description != "" {
		meeting.Description = description
	}
	if !endTime.IsZero() {
		meeting.EndTime = endTime
	}
	if status != "" {
		meeting.Status = status
	}
	if err := s.db.Save(&meeting).Error; err != nil {
		return nil, err
	}
	return &meeting, nil
}

// ErrMeetingOutOfScope — dùng CHUNG cho "không tồn tại" và "ngoài phạm vi" để
// phản hồi không tiết lộ cuộc họp có tồn tại hay không (W01).
var ErrMeetingOutOfScope = errors.New("meeting not found")

// ErrNoMeetingIDs — request không có ID hợp lệ nào.
var ErrNoMeetingIDs = errors.New("no valid meeting ids provided")

// NormalizeMeetingIDs — bỏ ID trùng (giữ thứ tự), từ chối danh sách rỗng hoặc ID 0.
func NormalizeMeetingIDs(ids []uint) ([]uint, error) {
	if len(ids) == 0 {
		return nil, ErrNoMeetingIDs
	}
	seen := make(map[uint]struct{}, len(ids))
	unique := make([]uint, 0, len(ids))
	for _, id := range ids {
		if id == 0 {
			return nil, ErrNoMeetingIDs
		}
		if _, duplicate := seen[id]; duplicate {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	if len(unique) == 0 {
		return nil, ErrNoMeetingIDs
	}
	return unique, nil
}

func (s *MeetingService) meetingFiles(meetingID uint) ([]models.File, error) {
	var files []models.File
	if err := s.db.Where("meeting_id = ?", meetingID).Find(&files).Error; err != nil {
		return nil, err
	}
	return files, nil
}

// deleteMeetingTx — thân xoá dữ liệu của một cuộc họp, dùng chung cho xoá đơn và
// xoá hàng loạt. Không xoá file ở đây: file chỉ được xoá sau khi transaction commit.
// deleteMeetingTx xoá cuộc họp và TOÀN BỘ dữ liệu con của nó trong một
// transaction. Danh sách bảng con phải khớp mọi bảng có cột meeting_id; thiếu
// một bảng là orphan vĩnh viễn (finding DATA-01).
func deleteMeetingTx(tx *gorm.DB, id uint) error {
	// hard: bỏ lọc xoá mềm (purge phải xoá thật) và mỗi câu lệnh nêu RÕ tên bảng.
	// Không dựa vào việc suy tên bảng từ model: GORM giữ Table của statement trước
	// trong cùng phiên, nên vòng lặp xoá bảng con rất dễ xoá nhầm bảng (đã gặp
	// thật khi purge: bảng con đầu tiên "thắng", các bảng sau không được xoá).
	var transcripts []models.Transcript
	if err := hardTx(tx).Table("transcripts").Where("meeting_id = ?", id).Find(&transcripts).Error; err != nil {
		return err
	}
	transcriptIDs := make([]uint, 0, len(transcripts))
	for _, transcript := range transcripts {
		transcriptIDs = append(transcriptIDs, transcript.ID)
	}
	if len(transcriptIDs) > 0 {
		if err := hardTx(tx).Table("corrections").Where("transcript_id IN ?", transcriptIDs).Delete(&models.Correction{}).Error; err != nil {
			return err
		}
	}
	// Bảng con theo meeting_id. Thứ tự không quan trọng về khoá ngoại (SQLite
	// hiện không bật FK), nhưng liệt kê tường minh để dễ soát khi thêm bảng mới.
	children := []any{
		&models.Transcript{},
		&models.Speaker{},
		&models.MeetingAISummary{},
		&models.MeetingNote{},
		&models.ActionItem{},
		&models.MeetingAttendee{},
		&models.TurnRecord{},
		&models.SecretaryInsight{},
		&models.File{},
	}
	for _, child := range children {
		table := tx.NamingStrategy.TableName(reflect.TypeOf(child).Elem().Name())
		if err := hardTx(tx).Table(table).Where("meeting_id = ?", id).Delete(child).Error; err != nil {
			return err
		}
	}
	// Xoá thật cuộc họp: đây là đường purge/DeleteMeeting, không phải thùng rác.
	if err := hardTx(tx).Table("meetings").Where("id = ?", id).Delete(&models.Meeting{}).Error; err != nil {
		return err
	}
	return nil
}

func (s *MeetingService) DeleteMeeting(id uint) error {
	files, err := s.meetingFiles(id)
	if err != nil {
		return err
	}

	if err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := deleteMeetingTx(tx, id); err != nil {
			return err
		}
		// Hàng đợi dọn file nằm trong cùng transaction: commit thành công thì
		// chắc chắn không quên file, dù xoá file lúc này có lỗi.
		return EnqueueFileCleanup(tx, id, files)
	}); err != nil {
		return err
	}

	// Xoá ngay trong request là best-effort; phần còn lại do worker lo.
	if _, _, err := s.ProcessCleanupTasks(cleanupMaxBatch); err != nil {
		log.Printf("[cleanup] xử lý ngay sau khi xoá cuộc họp %d lỗi: %v", id, err)
	}
	return nil
}

// BulkDeleteMeetingsScoped — xoá hàng loạt TRONG PHẠM VI người gọi (W01).
//
// Hợp đồng: member chỉ cuộc họp của mình; admin trong tổ chức của mình. Toàn bộ
// batch được kiểm tra phạm vi trong cùng transaction trước khi xoá, nên một ID
// ngoài phạm vi/không tồn tại làm cả batch bị từ chối và không có xoá một phần.
// File chỉ bị xoá sau khi transaction commit thành công.
func (s *MeetingService) BulkDeleteMeetingsScoped(ids []uint, userID, orgID uint, role string) (int, error) {
	unique, err := NormalizeMeetingIDs(ids)
	if err != nil {
		return 0, err
	}

	var files []models.File
	err = s.db.Transaction(func(tx *gorm.DB) error {
		for _, id := range unique {
			// Xoá vĩnh viễn là đường ghi: cần quyền SỬA, không chỉ quyền xem.
			if _, err := meetingForEditTx(tx, id, userID, orgID, role); err != nil {
				return err
			}
		}
		if err := tx.Where("meeting_id IN ?", unique).Find(&files).Error; err != nil {
			return err
		}
		for _, id := range unique {
			if err := deleteMeetingTx(tx, id); err != nil {
				return err
			}
			if err := EnqueueFileCleanup(tx, id, filesOfMeeting(files, id)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}

	// DB đã commit; file được dọn qua hàng đợi bền vững (thử ngay, lỗi thì retry).
	if _, _, err := s.ProcessCleanupTasks(cleanupMaxBatch); err != nil {
		log.Printf("[cleanup] xử lý ngay sau khi xoá hàng loạt lỗi: %v", err)
	}
	return len(unique), nil
}

// filesOfMeeting lọc file thuộc một cuộc họp trong tập đã nạp sẵn.
func filesOfMeeting(files []models.File, meetingID uint) []models.File {
	out := make([]models.File, 0, 4)
	for _, file := range files {
		if file.MeetingID == meetingID {
			out = append(out, file)
		}
	}
	return out
}

func (s *MeetingService) AddCorrection(transcriptID uint, original, corrected string) (*models.Correction, error) {
	correction := NewCorrectionRecord(transcriptID, original, corrected, nil, "", nil, nil)
	if err := s.db.Create(correction).Error; err != nil {
		return nil, err
	}
	return correction, nil
}

func (s *MeetingService) AddSegmentCorrection(transcriptID uint, segmentIndex int, original, corrected, speaker string, start, end float64) (*models.Correction, error) {
	correction := NewCorrectionRecord(transcriptID, original, corrected, &segmentIndex, speaker, &start, &end)
	if err := s.db.Create(correction).Error; err != nil {
		return nil, err
	}
	return correction, nil
}

func NewCorrectionRecord(transcriptID uint, original, corrected string, segmentIndex *int, speaker string, start, end *float64) *models.Correction {
	original = strings.TrimSpace(original)
	corrected = strings.TrimSpace(corrected)
	wer, cer := correctionErrorRates(original, corrected)
	return &models.Correction{
		TranscriptID:  transcriptID,
		OriginalText:  original,
		CorrectedText: corrected,
		SegmentIndex:  segmentIndex,
		Speaker:       strings.TrimSpace(speaker),
		Start:         start,
		End:           end,
		ErrorType:     classifyCorrection(original, corrected),
		DeltaChars:    len([]rune(corrected)) - len([]rune(original)),
		DeltaWords:    len(strings.Fields(corrected)) - len(strings.Fields(original)),
		WER:           wer,
		CER:           cer,
	}
}

func classifyCorrection(original, corrected string) string {
	original = strings.TrimSpace(original)
	corrected = strings.TrimSpace(corrected)
	if original == "" || corrected == "" {
		return "empty_or_insert"
	}
	if strings.EqualFold(original, corrected) && original != corrected {
		return "capitalization"
	}
	originalNoPunct := stripCorrectionPunctuation(original)
	correctedNoPunct := stripCorrectionPunctuation(corrected)
	if strings.EqualFold(originalNoPunct, correctedNoPunct) && originalNoPunct != "" {
		return "punctuation"
	}
	if len(strings.Fields(original)) != len(strings.Fields(corrected)) {
		return "word_count"
	}
	return "wording"
}

func stripCorrectionPunctuation(value string) string {
	replacer := strings.NewReplacer(
		".", "", ",", "", ";", "", ":", "", "!", "", "?", "",
		"(", "", ")", "", "[", "", "]", "", "{", "", "}", "",
		`"`, "", "'", "",
	)
	return strings.Join(strings.Fields(replacer.Replace(value)), " ")
}

func correctionErrorRates(original, corrected string) (float64, float64) {
	originalNorm := normalizeCorrectionForMetric(original)
	correctedNorm := normalizeCorrectionForMetric(corrected)

	originalWords := strings.Fields(originalNorm)
	correctedWords := strings.Fields(correctedNorm)
	wer := normalizedEditRate(originalWords, correctedWords)

	originalRunes := runeStrings(strings.ReplaceAll(originalNorm, " ", ""))
	correctedRunes := runeStrings(strings.ReplaceAll(correctedNorm, " ", ""))
	cer := normalizedEditRate(originalRunes, correctedRunes)

	return wer, cer
}

func normalizeCorrectionForMetric(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	value = stripCorrectionPunctuation(value)
	return strings.Join(strings.Fields(value), " ")
}

func runeStrings(value string) []string {
	runes := []rune(value)
	result := make([]string, 0, len(runes))
	for _, r := range runes {
		result = append(result, string(r))
	}
	return result
}

func normalizedEditRate(reference, hypothesis []string) float64 {
	if len(reference) == 0 {
		if len(hypothesis) == 0 {
			return 0
		}
		return 1
	}
	return float64(levenshteinDistance(reference, hypothesis)) / float64(len(reference))
}

func levenshteinDistance(a, b []string) int {
	if len(a) == 0 {
		return len(b)
	}
	if len(b) == 0 {
		return len(a)
	}

	prev := make([]int, len(b)+1)
	curr := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}

	for i := 1; i <= len(a); i++ {
		curr[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			curr[j] = minInt(
				prev[j]+1,
				curr[j-1]+1,
				prev[j-1]+cost,
			)
		}
		prev, curr = curr, prev
	}
	return prev[len(b)]
}

func minInt(values ...int) int {
	minValue := values[0]
	for _, value := range values[1:] {
		if value < minValue {
			minValue = value
		}
	}
	return minValue
}

// recordTranscriptRevision — ghi phiên bản transcript sau khi nội dung đổi
// (W08). Best-effort: lỗi ghi phiên bản không được làm hỏng thao tác lưu
// transcript, nhưng có log để không im lặng.
func (s *MeetingService) recordTranscriptRevision(transcriptID uint, source string) {
	if transcriptID == 0 {
		return
	}
	if _, err := NewTranscriptRevisionService(s.db).RecordTranscriptRevisionByID(transcriptID, source); err != nil {
		log.Printf("Không ghi được phiên bản transcript %d: %v", transcriptID, err)
	}
}

func (s *MeetingService) UpdateTranscript(meetingID uint, text string, segments string, speakers string) error {
	var transcript models.Transcript
	result := s.db.Where("meeting_id = ?", meetingID).First(&transcript)

	if result.Error != nil {
		// Tạo mới nếu chưa có
		initialSegments := segments
		var newSeg interface{}
		if err := json.Unmarshal([]byte(segments), &newSeg); err == nil && !strings.HasPrefix(strings.TrimSpace(segments), "[") {
			segmentsList := []interface{}{newSeg}
			if segmentsJson, err := json.Marshal(segmentsList); err == nil {
				initialSegments = string(segmentsJson)
			}
		}

		initialText := s.buildReadableTranscriptTextForMeeting(meetingID, text, initialSegments)
		transcript = models.Transcript{
			MeetingID: meetingID,
			Text:      initialText,
			Segments:  initialSegments,
			Speakers:  speakers,
		}
		if err := s.db.Create(&transcript).Error; err != nil {
			return err
		}
		s.recordTranscriptRevision(transcript.ID, RevisionSourceASR)
		return nil
	}

	// Cập nhật (Append text)
	if transcript.Text == "" {
		transcript.Text = normalizeTranscriptSentence(text)
	} else {
		transcript.Text += " " + normalizeTranscriptSentence(text)
	}

	// Lưu segments (Append vào JSON array)
	var segmentsList []interface{}
	if transcript.Segments != "" {
		if err := json.Unmarshal([]byte(transcript.Segments), &segmentsList); err != nil {
			// Segments hỏng: ghi đè bằng đoạn mới thay vì bỏ lặng — nếu không,
			// đoạn mới sẽ được nối thêm vào sau một mảng không đọc được.
			log.Printf("Segments hỏng (transcript=%d), dựng lại từ đoạn mới: %v", transcript.ID, err)
			segmentsList = nil
		}
	}

	var newSeg interface{}
	trimmedSegments := strings.TrimSpace(segments)
	if strings.HasPrefix(trimmedSegments, "[") {
		var newSegments []interface{}
		if err := json.Unmarshal([]byte(segments), &newSegments); err == nil {
			segmentsList = append(segmentsList, newSegments...)
		}
	} else if err := json.Unmarshal([]byte(segments), &newSeg); err == nil {
		segmentsList = append(segmentsList, newSeg)
	} else {
		// Fallback nếu không phải JSON
		segmentsList = append(segmentsList, segments)
	}

	newSegmentsJson, _ := json.Marshal(segmentsList)
	transcript.Segments = string(newSegmentsJson)
	if readableText := s.buildReadableTranscriptTextForMeeting(meetingID, transcript.Text, transcript.Segments); readableText != "" {
		transcript.Text = readableText
	}
	if speakers != "" {
		transcript.Speakers = speakers
	}
	if err := s.db.Save(&transcript).Error; err != nil {
		return err
	}
	s.recordTranscriptRevision(transcript.ID, RevisionSourceASR)
	return nil
}

func (s *MeetingService) UpdateSegment(transcriptID uint, index int, newText string) error {
	var transcript models.Transcript
	if err := s.db.First(&transcript, transcriptID).Error; err != nil {
		return err
	}

	var segments []models.Segment
	if err := json.Unmarshal([]byte(transcript.Segments), &segments); err != nil {
		return err
	}

	if index < 0 || index >= len(segments) {
		return fmt.Errorf("index out of range")
	}

	segments[index].Text = newText

	transcript.Text = s.formatSegmentsAsReadableTranscriptForMeeting(transcript.MeetingID, segments)

	newSegmentsJson, _ := json.Marshal(segments)
	transcript.Segments = string(newSegmentsJson)
	if err := s.db.Save(&transcript).Error; err != nil {
		return err
	}
	s.recordTranscriptRevision(transcript.ID, RevisionSourceCorrection)
	return nil
}

func (s *MeetingService) RenameSpeakerAcrossMeeting(meetingID, userID, orgID uint, role, oldLabel, newLabel string) (int, error) {
	oldLabel = strings.TrimSpace(oldLabel)
	newLabel = strings.TrimSpace(newLabel)
	if oldLabel == "" || newLabel == "" {
		return 0, fmt.Errorf("label cu va ten moi khong duoc rong")
	}
	if oldLabel == newLabel {
		return 0, nil
	}
	if _, err := s.GetMeetingForScope(meetingID, userID, orgID, role); err != nil {
		return 0, err
	}

	var transcript models.Transcript
	if err := s.db.Where("meeting_id = ?", meetingID).First(&transcript).Error; err != nil {
		return 0, err
	}
	var segments []models.Segment
	if err := json.Unmarshal([]byte(transcript.Segments), &segments); err != nil {
		return 0, err
	}

	renamed := 0
	for i := range segments {
		if segments[i].Speaker == oldLabel {
			segments[i].Speaker = newLabel
			renamed++
		}
	}
	if renamed == 0 {
		return 0, nil
	}

	newSegmentsJson, _ := json.Marshal(segments)
	transcript.Segments = string(newSegmentsJson)
	if readable := s.buildReadableTranscriptTextForMeeting(meetingID, transcript.Text, transcript.Segments); readable != "" {
		transcript.Text = readable
	}
	if err := s.db.Save(&transcript).Error; err != nil {
		return renamed, err
	}
	s.recordTranscriptRevision(transcript.ID, RevisionSourceCorrection)
	return renamed, nil
}

// ReplaceTranscript ghi đè TOÀN BỘ transcript của meeting — dùng cho luồng
// re-ASR (nâng cấp chất lượng sau cuộc họp) thay vì append như UpdateTranscript.
func (s *MeetingService) ReplaceTranscript(meetingID uint, text string, segments string, speakers string) error {
	var transcript models.Transcript
	if err := s.db.Where("meeting_id = ?", meetingID).First(&transcript).Error; err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		created := models.Transcript{
			MeetingID: meetingID,
			Text:      text,
			Segments:  segments,
			Speakers:  speakers,
		}
		if err := s.db.Create(&created).Error; err != nil {
			return err
		}
		s.recordTranscriptRevision(created.ID, RevisionSourceASR)
		return s.RefreshTranscriptSpeakerNames(meetingID)
	}
	transcript.Segments = segments
	transcript.Speakers = speakers
	if readableText := s.buildReadableTranscriptTextForMeeting(meetingID, text, segments); readableText != "" {
		transcript.Text = readableText
	} else {
		transcript.Text = normalizeTranscriptSentence(text)
	}
	if err := s.db.Save(&transcript).Error; err != nil {
		return err
	}
	s.recordTranscriptRevision(transcript.ID, RevisionSourceASR)
	return nil
}

func (s *MeetingService) UpdateTranscriptDocument(transcriptID uint, plainText string, richText string) error {
	var transcript models.Transcript
	if err := s.db.First(&transcript, transcriptID).Error; err != nil {
		return err
	}

	transcript.Text = strings.TrimSpace(plainText)
	transcript.RichText = strings.TrimSpace(richText)
	if err := s.db.Save(&transcript).Error; err != nil {
		return err
	}
	s.recordTranscriptRevision(transcript.ID, RevisionSourceDocument)
	return nil
}

func (s *MeetingService) EnsureReadableTranscriptText(transcript *models.Transcript) error {
	if transcript == nil || strings.TrimSpace(transcript.RichText) != "" || strings.TrimSpace(transcript.Segments) == "" {
		return nil
	}
	readableText := s.buildReadableTranscriptTextForMeeting(transcript.MeetingID, transcript.Text, transcript.Segments)
	if readableText == "" || readableText == transcript.Text {
		return nil
	}
	transcript.Text = readableText
	return s.db.Model(&models.Transcript{}).Where("id = ?", transcript.ID).Update("text", readableText).Error
}

func (s *MeetingService) RefreshTranscriptSpeakerNames(meetingID uint) error {
	var transcript models.Transcript
	if err := s.db.Where("meeting_id = ?", meetingID).First(&transcript).Error; err != nil {
		return err
	}
	return s.EnsureReadableTranscriptText(&transcript)
}

// AITranscriptWithSegmentIndex — transcript đưa cho AI để trích dẫn (W08).
//
// Mỗi đoạn một dòng, số trong [] là CHỈ SỐ ĐOẠN trong bảng segments (không phải
// số dòng của văn bản hiển thị, vì văn bản hiển thị gộp các đoạn ngắn). Nhờ vậy
// citations trỏ thẳng về đoạn, kèm mốc thời gian để người đọc bấm vào nghe lại.
func (s *MeetingService) AITranscriptWithSegmentIndex(meetingID uint, fallbackText, segmentsJSON string) string {
	var segments []models.Segment
	if err := json.Unmarshal([]byte(segmentsJSON), &segments); err != nil || len(segments) == 0 {
		return normalizeTranscriptSentence(fallbackText)
	}
	nameByLabel := map[string]string{}
	var speakers []models.Speaker
	if err := s.db.Where("meeting_id = ?", meetingID).Find(&speakers).Error; err == nil {
		for _, speaker := range speakers {
			if strings.TrimSpace(speaker.Name) != "" {
				nameByLabel[speaker.Label] = speaker.Name
			}
		}
	}
	lines := make([]string, 0, len(segments))
	for i, segment := range segments {
		text := strings.Join(strings.Fields(segment.Text), " ")
		if text == "" {
			continue
		}
		label := strings.TrimSpace(nameByLabel[segment.Speaker])
		if label == "" {
			label = strings.TrimSpace(segment.Speaker)
		}
		if label == "" {
			label = "Người nói"
		}
		lines = append(lines, fmt.Sprintf("[%d] %s: %s", i, label, text))
	}
	if len(lines) == 0 {
		return normalizeTranscriptSentence(fallbackText)
	}
	return strings.Join(lines, "\n")
}

func (s *MeetingService) buildReadableTranscriptTextForMeeting(meetingID uint, fallbackText string, segmentsJSON string) string {
	var segments []models.Segment
	if err := json.Unmarshal([]byte(segmentsJSON), &segments); err == nil && len(segments) > 0 {
		if text := s.formatSegmentsAsReadableTranscriptForMeeting(meetingID, segments); text != "" {
			return text
		}
	}
	return normalizeTranscriptSentence(fallbackText)
}

func (s *MeetingService) formatSegmentsAsReadableTranscriptForMeeting(meetingID uint, segments []models.Segment) string {
	nameByLabel := map[string]string{}
	var speakers []models.Speaker
	if err := s.db.Where("meeting_id = ?", meetingID).Find(&speakers).Error; err == nil {
		for _, speaker := range speakers {
			if strings.TrimSpace(speaker.Name) != "" {
				nameByLabel[speaker.Label] = speaker.Name
			}
		}
	}
	return formatSegmentsAsReadableTranscriptWithNames(segments, nameByLabel)
}

func formatSegmentsAsReadableTranscript(segments []models.Segment) string {
	return formatSegmentsAsReadableTranscriptWithNames(segments, nil)
}

// mergeShortSegments — gộp các segment ngắn liên tiếp CÙNG speaker thành
// câu hoàn chỉnh. Realtime sinh segment theo chunk 3-6s nên một câu nói
// thường bị xé thành nhiều mảnh ("Bước vào" + "trạng thái này trong...");
// gộp lại đến khi gặp dấu kết câu thì xuống dòng mới.
func mergeShortSegments(segments []models.Segment, maxRunes int) []models.Segment {
	merged := make([]models.Segment, 0, len(segments))
	for _, seg := range segments {
		text := strings.TrimSpace(seg.Text)
		if text == "" {
			continue
		}
		if n := len(merged); n > 0 {
			prev := &merged[n-1]
			prevText := strings.TrimSpace(prev.Text)
			sameSpeaker := strings.TrimSpace(prev.Speaker) == strings.TrimSpace(seg.Speaker)
			prevComplete := hasTerminalPunctuation(prevText)
			combinedLen := len([]rune(prevText)) + 1 + len([]rune(text))
			// Gộp khi: cùng người nói + câu trước chưa kết thúc + không quá dài
			if sameSpeaker && !prevComplete && combinedLen <= maxRunes {
				sep := " "
				if strings.HasSuffix(prevText, "-") || strings.HasPrefix(text, "-") {
					sep = ""
				}
				prev.Text = prevText + sep + text
				if seg.End > prev.End {
					prev.End = seg.End
				}
				continue
			}
		}
		cp := seg
		merged = append(merged, cp)
	}
	return merged
}

func formatSegmentsAsReadableTranscriptWithNames(segments []models.Segment, nameByLabel map[string]string) string {
	// Gộp mảnh câu realtime trước khi format — bản lưu liền mạch như file
	segments = mergeShortSegments(segments, 600)
	lines := make([]string, 0, len(segments))
	for _, seg := range segments {
		text := normalizeTranscriptSentence(seg.Text)
		if text == "" {
			continue
		}
		speaker := strings.TrimSpace(seg.Speaker)
		if speaker == "" {
			speaker = "Người nói"
		}
		if displayName := strings.TrimSpace(nameByLabel[speaker]); displayName != "" {
			speaker = displayName
		}
		lines = append(lines, fmt.Sprintf("%s: %s", speaker, text))
	}
	return strings.Join(lines, "\n\n")
}

func normalizeTranscriptSentence(text string) string {
	text = strings.Join(strings.Fields(strings.TrimSpace(text)), " ")
	if text == "" {
		return ""
	}

	text = normalizePunctuationSpacing(text)
	text = capitalizeFirstLetter(text)
	if !hasTerminalPunctuation(text) {
		if looksLikeQuestion(text) {
			text += "?"
		} else {
			text += "."
		}
	}
	return text
}

func normalizePunctuationSpacing(text string) string {
	text = regexp.MustCompile(`\s+([,.;:!?])`).ReplaceAllString(text, "$1")
	text = regexp.MustCompile(`([,.;:!?])([^\s,.;:!?])`).ReplaceAllString(text, "$1 $2")
	text = regexp.MustCompile(`([.!?]){2,}`).ReplaceAllString(text, "$1")
	return strings.Join(strings.Fields(text), " ")
}

func capitalizeFirstLetter(text string) string {
	runes := []rune(text)
	for i, r := range runes {
		if unicode.IsLetter(r) {
			runes[i] = unicode.ToUpper(r)
			return string(runes)
		}
	}
	return text
}

func hasTerminalPunctuation(text string) bool {
	text = strings.TrimSpace(text)
	if text == "" {
		return false
	}
	last := []rune(text)[len([]rune(text))-1]
	return last == '.' || last == '?' || last == '!' || last == ':' || last == ';'
}

func looksLikeQuestion(text string) bool {
	lower := strings.ToLower(strings.TrimSpace(text))
	endMarkers := []string{
		"không", "khong", "chưa", "chua", "à", "ạ", "nhỉ", "nhi", "sao",
		"phải không", "phai khong", "đúng không", "dung khong",
	}
	for _, marker := range endMarkers {
		if lower == marker || strings.HasSuffix(lower, " "+marker) {
			return true
		}
	}
	startMarkers := []string{
		"tại sao", "vì sao", "bao giờ", "khi nào", "ở đâu", "ai ", "ai là",
		"cái gì", "thế nào", "như thế nào", "làm sao",
		"tai sao", "vi sao", "bao gio", "khi nao", "o dau", "ai la",
		"cai gi", "the nao", "nhu the nao", "lam sao",
	}
	for _, marker := range startMarkers {
		if strings.HasPrefix(lower, marker) {
			return true
		}
	}
	return false
}
