package services

import (
	"cohere-stt-backend/internal/models"
	"encoding/json"
	"strings"
)

type SearchHit struct {
	MeetingID uint    `json:"meeting_id"`
	Snippet   string  `json:"snippet"`
	Timestamp float64 `json:"timestamp"`
}

type ftsRow struct {
	MeetingID uint
	Snippet   string
	Segments  string
}

func (s *MeetingService) SearchTranscripts(userID, orgID uint, role, query string, limit int) ([]SearchHit, error) {
	query = strings.TrimSpace(query)
	if query == "" || limit <= 0 {
		return nil, nil
	}
	if limit > 50 {
		limit = 50
	}
	match := ftsMatchExpression(query)

	db := s.db.Table("transcripts_fts AS f").
		Select("f.meeting_id AS meeting_id, snippet(transcripts_fts, 1, '', '', '...', 24) AS snippet, t.segments AS segments").
		Joins("JOIN transcripts t ON t.rowid = f.rowid").
		Joins("JOIN meetings m ON m.id = f.meeting_id").
		// W12: truy vấn này viết bằng SQL thô nên không được GORM tự lọc — cuộc
		// họp trong thùng rác không được xuất hiện trong tìm kiếm/snippet.
		Where("m.deleted_at IS NULL").
		Where("transcripts_fts MATCH ?", match)
	if role == "admin" {
		db = db.Joins("JOIN users u ON u.id = m.user_id").
			Where("u.org_id = ? OR "+sharedFolderClauseFTS, orgID, userID)
	} else {
		db = db.Where("m.user_id = ? OR "+sharedFolderClauseFTS, userID, userID)
	}
	var rows []ftsRow
	if err := db.Order("rank").Limit(limit).Scan(&rows).Error; err != nil {
		return nil, err
	}
	hits := make([]SearchHit, 0, len(rows))
	for _, r := range rows {
		hits = append(hits, SearchHit{
			MeetingID: r.MeetingID,
			Snippet:   r.Snippet,
			Timestamp: timestampOfMatch(r.Segments, query),
		})
	}
	return hits, nil
}

// ftsMatchExpression đổi câu người dùng gõ thành một BIỂU THỨC FTS5 đúng cú pháp.
//
// Một cặp nháy kép bọc lấy cả câu ⇒ FTS5 hiểu là "phrase": các từ phải đứng cạnh
// nhau, và mọi cú pháp điều khiển (AND, OR, NOT, NEAR, `*`, `col:`) bị vô hiệu —
// người dùng không thể tự chế biểu thức. Nháy kép bên trong phải nhân đôi, đó là
// cách FTS5 thoát ký tự này; bọc ngoài + nhân đôi luôn cho ra số nháy CHẴN nên
// chuỗi không bao giờ bị "hở" (fuzz test khoá tính chất này).
func ftsMatchExpression(query string) string {
	// Byte NUL làm SQLite cắt câu lệnh tại đó ⇒ FTS5 báo "unterminated string".
	// Người dùng gửi được NUL qua URL (`?q=%00`) nên phải xử lý ngay ở đây. Đổi thành
	// DẤU CÁCH chứ không xoá: NUL là dấu ngăn cách, xoá đi sẽ dính hai từ thành một
	// ("họp\0giao" ⇒ "họpgiao") và câu tìm không còn khớp gì.
	query = strings.ReplaceAll(query, "\x00", " ")
	return `"` + strings.ReplaceAll(query, `"`, `""`) + `"`
}

func timestampOfMatch(segmentsJSON, query string) float64 {
	var segs []models.Segment
	if err := json.Unmarshal([]byte(segmentsJSON), &segs); err != nil {
		return 0
	}
	// Fields có thể rỗng nếu câu chỉ gồm ký tự được TrimSpace coi là khoảng trắng
	// nhưng Fields lại tách khác — chặn panic thay vì tin vào suy luận.
	words := strings.Fields(query)
	if len(words) == 0 {
		return 0
	}
	firstWord := strings.ToLower(words[0])
	for _, sg := range segs {
		if strings.Contains(strings.ToLower(sg.Text), firstWord) {
			return sg.Start
		}
	}
	return 0
}
