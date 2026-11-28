package services

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// W11 (phần máy chủ) — theo dõi phiên thu âm trực tiếp để ĐO được mất/trùng gói và
// lệch thời gian, thay vì chỉ tin rằng "chắc là ổn".
//
// Vì sao cần: khi mạng giật, trình duyệt tự kết nối lại. Nếu không có số thứ tự
// (seq) thì máy chủ không biết gói nào bị gửi lại, gói nào mất, và audio có còn khớp
// với mốc thời gian hay không. Ở đây:
//   - gói trùng (seq đã nhận) bị BỎ, không đẩy sang ASR (đẩy lại sẽ nhân đôi chữ);
//   - gói đến lệch thứ tự cũng bị BỎ và đếm riêng (audio không tuần tự làm hỏng mốc
//     thời gian của ASR; bản ghi đầy đủ vẫn được tải lên ở cuối phiên nên không mất);
//   - lỗ hổng (seq nhảy) được đếm kèm số gói thiếu;
//   - lệch thời gian = `start_ms` do trình duyệt khai so với tổng audio máy chủ đã
//     nhận — chính là phần audio không tới được máy chủ.
//
// Tương thích ngược: gói KHÔNG có seq được coi là chế độ cũ, không bao giờ bị bỏ.

// RecordingSessionStats — số liệu một phiên, dùng cho log và cho API.
type RecordingSessionStats struct {
	ID        string    `json:"id"`
	RecordID  string    `json:"record_id,omitempty"`
	MeetingID uint      `json:"meeting_id"`
	UserID    uint      `json:"user_id"`
	StartedAt time.Time `json:"started_at"`

	ChunksReceived    int `json:"chunks_received"`
	ChunksForwarded   int `json:"chunks_forwarded"`
	DuplicatesDropped int `json:"duplicates_dropped"`
	OutOfOrderDropped int `json:"out_of_order_dropped"`
	LegacyChunks      int `json:"legacy_chunks"`
	Gaps              int `json:"gaps"`
	MissingChunks     int `json:"missing_chunks"`

	AudioMillis       float64 `json:"audio_ms"`
	DriftLastMillis   float64 `json:"drift_last_ms"`
	DriftMaxMillis    float64 `json:"drift_max_ms"`
	ExpectedNextSeq   int     `json:"expected_next_seq"`
	LastSeq           int     `json:"last_seq"`
	HadSequenceNumber bool    `json:"had_sequence_number"`
}

type RecordingSession struct {
	mu     sync.Mutex
	stats  RecordingSessionStats
	seen   map[int]bool
	nextSe int
	lastMs float64
}

// NewRecordingSession — bắt đầu theo dõi một kết nối thu âm.
func NewRecordingSession(id string, meetingID, userID uint) *RecordingSession {
	if id == "" {
		id = fmt.Sprintf("rec-m%d-u%d-%d", meetingID, userID, time.Now().Unix())
	}
	return &RecordingSession{
		stats: RecordingSessionStats{ID: id, MeetingID: meetingID, UserID: userID, StartedAt: time.Now()},
		seen:  map[int]bool{},
	}
}

// SetRecordID — gắn mã bản ghi do trình duyệt khai (để đối chiếu với bản ghi local).
func (s *RecordingSession) SetRecordID(recordID string) {
	if recordID == "" {
		return
	}
	s.mu.Lock()
	if s.stats.RecordID == "" {
		s.stats.RecordID = recordID
	}
	s.mu.Unlock()
}

// Observe — ghi nhận một gói audio. Trả về (có chuyển tiếp sang ASR hay không, lý do).
//
// hasSeq=false là chế độ cũ: luôn chuyển tiếp, chỉ đếm.
func (s *RecordingSession) Observe(seq int, hasSeq bool, startMs float64, samples, sampleRate int) (bool, string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.stats.ChunksReceived++
	if sampleRate <= 0 {
		sampleRate = 16000
	}
	if samples > 0 {
		s.stats.AudioMillis += float64(samples) * 1000 / float64(sampleRate)
	}

	if !hasSeq {
		s.stats.LegacyChunks++
		s.stats.ChunksForwarded++
		return true, "legacy"
	}
	s.stats.HadSequenceNumber = true
	if seq < 0 {
		seq = 0
	}

	switch {
	case s.seen[seq]:
		s.stats.DuplicatesDropped++
		return false, "duplicate"
	case seq < s.nextSe:
		// Chưa từng nhận nhưng đã đi qua mốc này: đến muộn/lệch thứ tự.
		s.stats.OutOfOrderDropped++
		return false, "out_of_order"
	case seq > s.nextSe:
		s.stats.Gaps++
		s.stats.MissingChunks += seq - s.nextSe
	}

	s.seen[seq] = true
	s.nextSe = seq + 1
	s.stats.LastSeq = seq
	s.stats.ExpectedNextSeq = s.nextSe
	s.stats.ChunksForwarded++

	if startMs > 0 {
		// Lệch = mốc trình duyệt khai - audio máy chủ đã nhận TRƯỚC gói này.
		drift := startMs - s.lastMs
		s.stats.DriftLastMillis = drift
		if abs := driftFloat(drift); abs > s.stats.DriftMaxMillis {
			s.stats.DriftMaxMillis = abs
		}
	}
	s.lastMs = s.stats.AudioMillis
	return true, ""
}

func driftFloat(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

// Snapshot — bản sao số liệu hiện tại (an toàn để ghi log/JSON).
func (s *RecordingSession) Snapshot() RecordingSessionStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stats
}

// HasProblems — có dấu hiệu mất/trùng/lệch đáng phải xem hay không.
func (s *RecordingSession) HasProblems() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stats.DuplicatesDropped > 0 || s.stats.OutOfOrderDropped > 0 ||
		s.stats.Gaps > 0 || s.stats.DriftMaxMillis >= 1000
}

// LogLine — một dòng tiếng Việt để đọc trong log máy chủ.
func (s *RecordingSession) LogLine() string {
	stats := s.Snapshot()
	seconds := stats.AudioMillis / 1000
	var b strings.Builder
	fmt.Fprintf(&b, "phiên %s (cuộc họp %d): nhận %d gói / %.1fs audio, chuyển tiếp %d",
		stats.ID, stats.MeetingID, stats.ChunksReceived, seconds, stats.ChunksForwarded)
	if stats.DuplicatesDropped > 0 {
		fmt.Fprintf(&b, ", bỏ %d gói trùng", stats.DuplicatesDropped)
	}
	if stats.OutOfOrderDropped > 0 {
		fmt.Fprintf(&b, ", bỏ %d gói lệch thứ tự", stats.OutOfOrderDropped)
	}
	if stats.Gaps > 0 {
		fmt.Fprintf(&b, ", %d lỗ hổng (%d gói thiếu)", stats.Gaps, stats.MissingChunks)
	}
	if stats.DriftMaxMillis > 0 {
		fmt.Fprintf(&b, ", lệch thời gian lớn nhất %.0fms", stats.DriftMaxMillis)
	}
	if stats.LegacyChunks > 0 {
		fmt.Fprintf(&b, ", %d gói không có số thứ tự (chế độ cũ)", stats.LegacyChunks)
	} else if stats.HadSequenceNumber {
		fmt.Fprintf(&b, ", số thứ tự cuối %d", stats.LastSeq)
	}
	return b.String()
}

// ── Sổ phiên gần đây (trong bộ nhớ, giới hạn) để tra cứu qua API ────────────────

const recentSessionsLimit = 50

var (
	recentSessionsMu sync.Mutex
	recentSessions   []RecordingSessionStats
)

// RecordRecordingSession — lưu số liệu phiên vừa kết thúc (bỏ phiên không có gói).
func RecordRecordingSession(stats RecordingSessionStats) {
	if stats.ChunksReceived == 0 {
		return
	}
	recentSessionsMu.Lock()
	defer recentSessionsMu.Unlock()
	recentSessions = append(recentSessions, stats)
	if len(recentSessions) > recentSessionsLimit {
		recentSessions = recentSessions[len(recentSessions)-recentSessionsLimit:]
	}
}

// RecentRecordingSessions — các phiên gần đây của MỘT người dùng (mới nhất trước).
// Chỉ trả phiên của chính người gọi: số liệu này thuộc về người thu âm.
func RecentRecordingSessions(userID uint) []RecordingSessionStats {
	recentSessionsMu.Lock()
	defer recentSessionsMu.Unlock()
	out := make([]RecordingSessionStats, 0, len(recentSessions))
	for _, stats := range recentSessions {
		if stats.UserID == userID {
			out = append(out, stats)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartedAt.After(out[j].StartedAt) })
	return out
}

// ResetRecordingSessionsForTest — chỉ dùng trong test.
func ResetRecordingSessionsForTest() {
	recentSessionsMu.Lock()
	defer recentSessionsMu.Unlock()
	recentSessions = nil
}
