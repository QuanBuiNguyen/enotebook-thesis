package services

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"cohere-stt-backend/internal/models"
	"gorm.io/gorm"
)

// W08 — phiên bản transcript và trạng thái biên bản.
//
// Quy tắc:
//   - Mỗi khi transcript đổi nội dung thật (segments/tài liệu), ghi thêm một
//     phiên bản. Nội dung không đổi thì KHÔNG tạo phiên bản mới (idempotent).
//   - Biên bản AI lưu lại số phiên bản nó đã đọc. Phiên bản hiện tại khác số đó
//     ⇒ biên bản cũ (stale) và phải hiển thị là cũ.
//   - Trạng thái duyệt tách khỏi trạng thái job: job xong vẫn là "chưa duyệt".

const (
	RevisionSourceASR        = "asr"
	RevisionSourceCorrection = "correction"
	RevisionSourceDocument   = "document"
	RevisionSourceImport     = "import"

	// ReviewStatusLegacy — biên bản có trước khi có khái niệm duyệt: KHÔNG được
	// coi là đã duyệt, chỉ là dữ liệu cũ.
	ReviewStatusLegacy     = "legacy"
	ReviewStatusUnverified = "unverified"
	ReviewStatusVerified   = "verified"
)

// TranscriptRevisionService ghi và đọc phiên bản transcript.
type TranscriptRevisionService struct {
	db *gorm.DB
}

func NewTranscriptRevisionService(db *gorm.DB) *TranscriptRevisionService {
	return &TranscriptRevisionService{db: db}
}

// CanonicalSegmentsHash — băm nội dung đã chuẩn hoá của transcript: thứ tự
// segment, người nói, mốc thời gian và nội dung; thêm cả văn bản tài liệu để
// sửa tài liệu cũng tính là một phiên bản mới.
func CanonicalSegmentsHash(segmentsJSON, text string) string {
	var segments []models.Segment
	_ = json.Unmarshal([]byte(segmentsJSON), &segments)

	var sb strings.Builder
	fmt.Fprintf(&sb, "n=%d\n", len(segments))
	for i, segment := range segments {
		fmt.Fprintf(&sb, "%d|%s|%.2f|%.2f|%s\n", i, normalizeTranscriptText(segment.Speaker), segment.Start, segment.End, normalizeTranscriptText(segment.Text))
	}
	sb.WriteString("---\n")
	sb.WriteString(normalizeTranscriptText(text))

	sum := sha256.Sum256([]byte(sb.String()))
	return hex.EncodeToString(sum[:])
}

// normalizeTranscriptText — gộp khoảng trắng, cắt đầu cuối, bỏ khác biệt hoa
// thường; KHÔNG bỏ dấu tiếng Việt (bỏ dấu sẽ làm hai câu khác nghĩa trùng nhau).
func normalizeTranscriptText(value string) string {
	return strings.ToLower(strings.Join(strings.Fields(value), " "))
}

// RecordRevision ghi phiên bản mới nếu nội dung transcript đã đổi. Trả về phiên
// bản hiện hành (mới hoặc đang có).
func (s *TranscriptRevisionService) RecordRevision(transcript *models.Transcript, source string) (*models.TranscriptRevision, error) {
	if transcript == nil {
		return nil, fmt.Errorf("thiếu transcript")
	}
	hash := CanonicalSegmentsHash(transcript.Segments, transcript.Text)

	latest, err := s.LatestRevision(transcript.MeetingID)
	if err != nil && err != gorm.ErrRecordNotFound {
		return nil, err
	}
	if latest != nil && latest.SegmentsHash == hash {
		return latest, nil
	}

	var count int64
	if err := s.db.Model(&models.TranscriptRevision{}).Where("meeting_id = ?", transcript.MeetingID).Count(&count).Error; err != nil {
		return nil, err
	}

	var segmentCount int
	var segments []models.Segment
	if err := json.Unmarshal([]byte(transcript.Segments), &segments); err == nil {
		segmentCount = len(segments)
	}

	snapshot, snapshotTruncated := buildRevisionSnapshot(transcript)

	revision := &models.TranscriptRevision{
		MeetingID:         transcript.MeetingID,
		TranscriptID:      transcript.ID,
		Revision:          int(count) + 1,
		Source:            source,
		SegmentsHash:      hash,
		SegmentCount:      segmentCount,
		SnapshotText:      snapshot,
		SnapshotTruncated: snapshotTruncated,
	}
	if err := s.db.Create(revision).Error; err != nil {
		return nil, err
	}
	return revision, nil
}

// LatestRevision trả về phiên bản mới nhất của một cuộc họp.
func (s *TranscriptRevisionService) LatestRevision(meetingID uint) (*models.TranscriptRevision, error) {
	var revision models.TranscriptRevision
	err := s.db.Where("meeting_id = ?", meetingID).Order("revision DESC").First(&revision).Error
	if err != nil {
		return nil, err
	}
	return &revision, nil
}

// CurrentRevisionNumber trả về số phiên bản hiện tại (0 nếu chưa có).
func (s *TranscriptRevisionService) CurrentRevisionNumber(meetingID uint) int {
	latest, err := s.LatestRevision(meetingID)
	if err != nil || latest == nil {
		return 0
	}
	return latest.Revision
}

// RecordTranscriptRevisionByID — tiện cho tầng service khác: tự đọc transcript
// rồi ghi phiên bản. Không tìm thấy transcript thì bỏ qua (không phải lỗi chặn).
func (s *TranscriptRevisionService) RecordTranscriptRevisionByID(transcriptID uint, source string) (*models.TranscriptRevision, error) {
	if transcriptID == 0 {
		return nil, nil
	}
	var transcript models.Transcript
	if err := s.db.First(&transcript, transcriptID).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, err
	}
	return s.RecordRevision(&transcript, source)
}

// AISummaryStatus — trạng thái biên bản để hiển thị: biên bản thuộc phiên bản
// nào, hiện tại là phiên bản nào, có cũ không, số trích dẫn không kiểm chứng
// được, và trạng thái duyệt (tách hẳn khỏi trạng thái job).
type AISummaryStatus struct {
	SummaryRevision   int    `json:"summary_revision"`
	CurrentRevision   int    `json:"current_revision"`
	Stale             bool   `json:"stale"`
	ReviewStatus      string `json:"review_status"`
	UnverifiedQuotes  int    `json:"unverified_quotes"`
	RejectedCitations int    `json:"rejected_citations"`
}

func (s *TranscriptRevisionService) AISummaryStatus(meetingID uint) (*AISummaryStatus, error) {
	var summary models.MeetingAISummary
	err := s.db.Where("meeting_id = ?", meetingID).First(&summary).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, err
	}
	status := &AISummaryStatus{
		SummaryRevision:   summary.TranscriptRevision,
		CurrentRevision:   s.CurrentRevisionNumber(meetingID),
		ReviewStatus:      summary.ReviewStatus,
		UnverifiedQuotes:  summary.UnverifiedQuotes,
		RejectedCitations: summary.RejectedCitations,
	}
	status.Stale = status.CurrentRevision > 0 && status.SummaryRevision > 0 && status.CurrentRevision != status.SummaryRevision
	return status, nil
}

// SortedRevisionsForTest — chỉ dùng trong test để so sánh nhanh.
func (s *TranscriptRevisionService) SortedRevisionsForTest(meetingID uint) ([]int, error) {
	var revisions []models.TranscriptRevision
	if err := s.db.Where("meeting_id = ?", meetingID).Order("revision ASC").Find(&revisions).Error; err != nil {
		return nil, err
	}
	out := make([]int, 0, len(revisions))
	for _, r := range revisions {
		out = append(out, r.Revision)
	}
	sort.Ints(out)
	return out, nil
}

// ─────────────────────────────────────────────────────────────────────────────
// W08 — lịch sử và so sánh phiên bản bản ghi.
//
// Ảnh chụp nội dung chỉ có từ bản ghi SAU khi cột này ra đời: phiên bản cũ không
// hồi tố được, và giao diện phải nói thẳng là thiếu ảnh chụp thay vì dựng diff từ
// nội dung hiện tại (làm vậy là đem hai phiên bản khác nhau ra so với nhau).
// ─────────────────────────────────────────────────────────────────────────────

// revisionSnapshotMaxChars — trần ảnh chụp. Vượt trần thì cắt và ĐÁNH DẤU là đã
// cắt, để diff không âm thầm thiếu phần đuôi mà người đọc không biết.
const revisionSnapshotMaxChars = 200000

// buildRevisionSnapshot — văn bản đọc được của bản ghi tại thời điểm ghi phiên bản.
//
// Bản ghi có HAI mặt: các đoạn (bản máy nhận dạng, có người nói) và văn bản tài liệu
// (người dùng sửa trực tiếp). Người đọc thấy cả hai trên giao diện, nên ảnh chụp phải
// có cả hai khi chúng khác nhau — nếu chỉ lấy đoạn thì một lần sửa văn bản tài liệu sẽ
// hiện ra là "không đổi", tức là diff nói dối. Không có đoạn thì dùng văn bản tài liệu.
func buildRevisionSnapshot(transcript *models.Transcript) (string, bool) {
	if transcript == nil {
		return "", false
	}
	var segmentLines, segmentPlain []string
	var segments []models.Segment
	if err := json.Unmarshal([]byte(transcript.Segments), &segments); err == nil {
		for _, segment := range segments {
			text := strings.TrimSpace(segment.Text)
			if text == "" {
				continue
			}
			segmentPlain = append(segmentPlain, text)
			if speaker := strings.TrimSpace(segment.Speaker); speaker != "" {
				segmentLines = append(segmentLines, speaker+": "+text)
			} else {
				segmentLines = append(segmentLines, text)
			}
		}
	}

	documentText := strings.TrimSpace(transcript.Text)
	lines := segmentLines
	if len(segmentLines) > 0 && documentText != "" &&
		normalizeTranscriptText(documentText) != normalizeTranscriptText(strings.Join(segmentPlain, "\n")) {
		lines = append(append([]string{}, segmentLines...), "", "-- Văn bản tài liệu --")
		lines = append(lines, strings.Split(strings.ReplaceAll(documentText, "\r\n", "\n"), "\n")...)
	}
	if len(lines) == 0 && documentText != "" {
		for _, line := range strings.Split(strings.ReplaceAll(documentText, "\r\n", "\n"), "\n") {
			if trimmed := strings.TrimSpace(line); trimmed != "" {
				lines = append(lines, trimmed)
			}
		}
	}

	out := strings.Join(lines, "\n")
	runes := []rune(out)
	if len(runes) > revisionSnapshotMaxChars {
		return string(runes[:revisionSnapshotMaxChars]) + "\n… (ảnh chụp bị cắt bớt)", true
	}
	return out, false
}

// RevisionInfo — một dòng trong danh sách phiên bản.
type RevisionInfo struct {
	Revision     int       `json:"revision"`
	Source       string    `json:"source"`
	SegmentCount int       `json:"segment_count"`
	CreatedAt    time.Time `json:"created_at"`
	HasSnapshot  bool      `json:"has_snapshot"`
	IsCurrent    bool      `json:"is_current"`
}

// ListRevisions — danh sách phiên bản của một cuộc họp, mới nhất trước.
func (s *TranscriptRevisionService) ListRevisions(meetingID uint) ([]RevisionInfo, error) {
	var revisions []models.TranscriptRevision
	if err := s.db.Where("meeting_id = ?", meetingID).Order("revision DESC").Find(&revisions).Error; err != nil {
		return nil, err
	}
	out := make([]RevisionInfo, 0, len(revisions))
	for i, revision := range revisions {
		out = append(out, RevisionInfo{
			Revision:     revision.Revision,
			Source:       revision.Source,
			SegmentCount: revision.SegmentCount,
			CreatedAt:    revision.CreatedAt,
			HasSnapshot:  strings.TrimSpace(revision.SnapshotText) != "",
			IsCurrent:    i == 0,
		})
	}
	return out, nil
}

// DiffWord — một mẩu văn bản trong dòng đã đổi, kèm loại (same|add|del).
type DiffWord struct {
	Text string `json:"text"`
	Type string `json:"type"`
}

// DiffLine — một dòng của kết quả so sánh.
type DiffLine struct {
	Type  string     `json:"type"` // same | add | del
	Text  string     `json:"text"`
	Words []DiffWord `json:"words,omitempty"`
}

// RevisionDiff — kết quả so sánh hai phiên bản.
type RevisionDiff struct {
	From        int    `json:"from"`
	To          int    `json:"to"`
	FromSource  string `json:"from_source"`
	ToSource    string `json:"to_source"`
	MissingFrom bool   `json:"missing_from_snapshot"`
	MissingTo   bool   `json:"missing_to_snapshot"`
	Truncated   bool   `json:"truncated"`
	// LargeChange — phần thay đổi quá lớn để so từng dòng, đã lùi về "thay cả khối";
	// giao diện phải nói rõ để người đọc không tưởng mọi dòng đều bị sửa.
	LargeChange  bool       `json:"large_change"`
	AddedLines   int        `json:"added_lines"`
	RemovedLines int        `json:"removed_lines"`
	Lines        []DiffLine `json:"lines"`
}

// trần ô bảng quy hoạch động — chặn kiểu tệp khổng lồ làm nghẽn máy chủ.
const (
	diffLineMaxDPCells = 4000000
	diffWordMaxDPCells = 250000
)

// W08DiffFromTo — so sánh hai phiên bản. Không tìm thấy phiên bản ⇒ lỗi.
// Thiếu ảnh chụp ⇒ trả về cờ thiếu (KHÔNG dựng diff giả).
func (s *TranscriptRevisionService) W08DiffFromTo(meetingID uint, from, to int) (*RevisionDiff, error) {
	fromRevision, err := s.revisionByNumber(meetingID, from)
	if err != nil {
		return nil, err
	}
	toRevision, err := s.revisionByNumber(meetingID, to)
	if err != nil {
		return nil, err
	}
	diff := &RevisionDiff{
		From:        from,
		To:          to,
		FromSource:  fromRevision.Source,
		ToSource:    toRevision.Source,
		MissingFrom: strings.TrimSpace(fromRevision.SnapshotText) == "",
		MissingTo:   strings.TrimSpace(toRevision.SnapshotText) == "",
		Truncated:   fromRevision.SnapshotTruncated || toRevision.SnapshotTruncated,
	}
	if diff.MissingFrom || diff.MissingTo {
		return diff, nil
	}
	diff.Lines, diff.LargeChange = diffSnapshotText(fromRevision.SnapshotText, toRevision.SnapshotText)
	for _, line := range diff.Lines {
		switch line.Type {
		case "add":
			diff.AddedLines++
		case "del":
			diff.RemovedLines++
		}
	}
	return diff, nil
}

func (s *TranscriptRevisionService) revisionByNumber(meetingID uint, number int) (*models.TranscriptRevision, error) {
	var revision models.TranscriptRevision
	err := s.db.Where("meeting_id = ? AND revision = ?", meetingID, number).First(&revision).Error
	if err != nil {
		return nil, err
	}
	return &revision, nil
}

func splitSnapshotLines(value string) []string {
	value = strings.ReplaceAll(value, "\r\n", "\n")
	lines := strings.Split(value, "\n")
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func sameLine(text string) DiffLine { return DiffLine{Type: "same", Text: text} }
func delLine(text string) DiffLine  { return DiffLine{Type: "del", Text: text} }
func addLine(text string) DiffLine  { return DiffLine{Type: "add", Text: text} }

// diffSnapshotText — so sánh hai ảnh chụp theo dòng, rồi tô sáng ở mức TỪ cho các
// dòng bị thay thế (cặp xoá/thêm nằm cạnh nhau). Trả về thêm cờ "thay cả khối" khi
// phần khác biệt quá lớn để so từng dòng.
func diffSnapshotText(a, b string) ([]DiffLine, bool) {
	left, right := splitSnapshotLines(a), splitSnapshotLines(b)

	// cắt tiền tố/hậu tố giống nhau: đường sửa nhỏ (phổ biến nhất) thành gần như tức thời.
	prefix := 0
	for prefix < len(left) && prefix < len(right) && left[prefix] == right[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(left)-prefix && suffix < len(right)-prefix &&
		left[len(left)-1-suffix] == right[len(right)-1-suffix] {
		suffix++
	}
	midLeft := left[prefix : len(left)-suffix]
	midRight := right[prefix : len(right)-suffix]

	largeChange := false
	out := make([]DiffLine, 0, len(left)+len(right))
	for _, line := range left[:prefix] {
		out = append(out, sameLine(line))
	}
	if len(midLeft)*len(midRight) > diffLineMaxDPCells {
		// Quá lớn để so từng dòng: nói thẳng là thay cả khối, không giả vờ chính xác.
		largeChange = true
		for _, line := range midLeft {
			out = append(out, delLine(line))
		}
		for _, line := range midRight {
			out = append(out, addLine(line))
		}
	} else {
		out = append(out, lcsDiffLines(midLeft, midRight)...)
	}
	for _, line := range left[len(left)-suffix:] {
		out = append(out, sameLine(line))
	}
	return highlightChangedWords(out), largeChange
}

// lcsDiffLines — dãy con chung dài nhất trên dòng, chuẩn LCS.
func lcsDiffLines(left, right []string) []DiffLine {
	n, m := len(left), len(right)
	table := make([][]int32, n+1)
	for i := range table {
		table[i] = make([]int32, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			switch {
			case left[i] == right[j]:
				table[i][j] = table[i+1][j+1] + 1
			case table[i+1][j] >= table[i][j+1]:
				table[i][j] = table[i+1][j]
			default:
				table[i][j] = table[i][j+1]
			}
		}
	}
	out := make([]DiffLine, 0, n+m)
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case left[i] == right[j]:
			out = append(out, sameLine(left[i]))
			i++
			j++
		case table[i+1][j] >= table[i][j+1]:
			out = append(out, delLine(left[i]))
			i++
		default:
			out = append(out, addLine(right[j]))
			j++
		}
	}
	for ; i < n; i++ {
		out = append(out, delLine(left[i]))
	}
	for ; j < m; j++ {
		out = append(out, addLine(right[j]))
	}
	return out
}

// highlightChangedWords — với mỗi khối xoá ngay trước khối thêm, ghép từng cặp dòng
// theo thứ tự và tính khác biệt ở mức từ, để giao diện tô sáng đúng chỗ đổi.
func highlightChangedWords(lines []DiffLine) []DiffLine {
	i := 0
	for i < len(lines) {
		if lines[i].Type != "del" {
			i++
			continue
		}
		delStart := i
		for i < len(lines) && lines[i].Type == "del" {
			i++
		}
		addStart := i
		for i < len(lines) && lines[i].Type == "add" {
			i++
		}
		pairs := addStart - delStart
		if adds := i - addStart; adds < pairs {
			pairs = adds
		}
		for p := 0; p < pairs; p++ {
			leftWords, rightWords := diffWords(lines[delStart+p].Text, lines[addStart+p].Text)
			lines[delStart+p].Words = leftWords
			lines[addStart+p].Words = rightWords
		}
	}
	return lines
}

// diffWords — khác biệt mức từ giữa hai dòng; trả về (bản bên trái, bản bên phải).
// Gộp các từ liền kề cùng loại để HTML gọn.
func diffWords(a, b string) ([]DiffWord, []DiffWord) {
	leftTokens, rightTokens := strings.Fields(a), strings.Fields(b)
	n, m := len(leftTokens), len(rightTokens)
	if n == 0 && m == 0 {
		return nil, nil
	}
	if n*m > diffWordMaxDPCells {
		return wholeRun(leftTokens, "del"), wholeRun(rightTokens, "add")
	}
	table := make([][]int32, n+1)
	for i := range table {
		table[i] = make([]int32, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			switch {
			case leftTokens[i] == rightTokens[j]:
				table[i][j] = table[i+1][j+1] + 1
			case table[i+1][j] >= table[i][j+1]:
				table[i][j] = table[i+1][j]
			default:
				table[i][j] = table[i][j+1]
			}
		}
	}
	var leftWords, rightWords []DiffWord
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case leftTokens[i] == rightTokens[j]:
			leftWords = appendWord(leftWords, leftTokens[i], "same")
			rightWords = appendWord(rightWords, rightTokens[j], "same")
			i++
			j++
		case table[i+1][j] >= table[i][j+1]:
			leftWords = appendWord(leftWords, leftTokens[i], "del")
			i++
		default:
			rightWords = appendWord(rightWords, rightTokens[j], "add")
			j++
		}
	}
	for ; i < n; i++ {
		leftWords = appendWord(leftWords, leftTokens[i], "del")
	}
	for ; j < m; j++ {
		rightWords = appendWord(rightWords, rightTokens[j], "add")
	}
	return leftWords, rightWords
}

func wholeRun(tokens []string, kind string) []DiffWord {
	out := make([]DiffWord, 0, len(tokens))
	for _, token := range tokens {
		out = append(out, DiffWord{Text: token, Type: kind})
	}
	return out
}

func appendWord(words []DiffWord, text, kind string) []DiffWord {
	if len(words) > 0 && words[len(words)-1].Type == kind {
		words[len(words)-1].Text += " " + text
		return words
	}
	return append(words, DiffWord{Text: text, Type: kind})
}
