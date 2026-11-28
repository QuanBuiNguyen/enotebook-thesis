package handlers

import (
	"log"
	"context"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"cohere-stt-backend/internal/models"
)

// ─────────────────────────────────────────────────────────────────────────────
// Tự sinh tóm tắt sau khi lưu cuộc họp.
//
// Vì sao: mô hình "bấm tab mới sinh" đã được đo là thất bại — trong DB chỉ 13/38
// cuộc họp đã hoàn thành có tóm tắt (34%), việc cần làm 8/38 (21%). Người dùng
// không bấm. Nay bản ghi xong là một việc nền tự chạy, không chặn ai.
//
// Ngưỡng 2.000 ký tự: dưới ngưỡng này gọi AI là đốt quota cho một đoạn quá ngắn
// để tóm tắt có nghĩa. Đếm theo rune, không theo byte (tiếng Việt là 2–3 byte/ký tự).
// ─────────────────────────────────────────────────────────────────────────────

const autoSummaryMinChars = 2000

// pending — để màn chi tiết biết "đang chạy" mà hiện khung chờ và tự hỏi lại,
// thay vì gọi AI lần nữa hoặc hiện "chưa có tóm tắt" trong khi việc đang chạy.
var autoSummaryPending = struct {
	sync.Mutex
	ids      map[uint]bool
	started  map[uint]time.Time
	attempts map[uint]int
}{ids: map[uint]bool{}, started: map[uint]time.Time{}, attempts: map[uint]int{}}

// autoSummaryStaleAfter — ngưỡng coi một job "đang chạy" là đã chết.
//
// Vì sao cần: job chạy trong `context.WithTimeout(ctx, 240*time.Second)` (xem
// autoSummarizeMeeting), nhưng nếu goroutine chết vì panic thì cờ pending không ai
// hạ. Khi đó nhãn "Đang tóm tắt…" sống vĩnh viễn, và nhánh thử lại không bao giờ nổ
// vì nó chỉ enqueue khi KHÔNG pending. 6 phút = 240 s (trần job) × 1,5 — dài hơn mọi
// job hợp lệ, ngắn hơn một buổi làm việc của người chờ.
const autoSummaryStaleAfter = 6 * time.Minute

// autoSummaryMaxAutoTries — trần số lần tự chạy cho một cuộc họp.
//
// Provider chết vĩnh viễn (sai host, hết quota) thì mỗi lần mở trang lại đẻ thêm một
// job chết vào log và ăn CPU trong im lặng. Hai lần tự động là đủ để vượt lỗi thoáng
// qua; sau đó chỉ còn đường người dùng bấm tay, và mỗi lần bấm là một quyết định có ý thức.
const autoSummaryMaxAutoTries = 2

// autoSummaryFailed — job lỗi thì nhãn "Đang tóm tắt…" phải nhường chỗ cho một câu
// trạng thái tĩnh ("chưa chạy được — bấm để tạo thủ công"), không im lặng biến mất
// (nói dối bằng im lặng) và cũng không treo nhãn chờ mãi (hứa hỏng).
// Lần mở kế tiếp sẽ thử lại một lần, im lặng, nếu đã quá autoSummaryRetryAfter.
//
// 5 phút, không phải 90 giây: đo trên cuộc họp 1079 (bản ghi dài nhất, chia 18 phần)
// một lần tóm tắt đầy đủ tốn 136,5 giây. Ngưỡng 90 s khiến mỗi lần mở lại trang sau
// một job hỏng đều kích hoạt thêm một lần chạy tốn hơn 2 phút GPU — lỗi một lần
// biến thành lỗi lặp trên mọi lần mở.
const autoSummaryRetryAfter = 5 * time.Minute

var autoSummaryFailed = struct {
	sync.Mutex
	at map[uint]time.Time
}{at: map[uint]time.Time{}}

func markAutoSummaryFailed(id uint) {
	autoSummaryFailed.Lock()
	defer autoSummaryFailed.Unlock()
	autoSummaryFailed.at[id] = time.Now()
}

func clearAutoSummaryFailed(id uint) {
	autoSummaryFailed.Lock()
	defer autoSummaryFailed.Unlock()
	delete(autoSummaryFailed.at, id)
}

// autoSummaryFailure — trả về thời điểm lỗi và việc có nên thử lại ngay bây giờ không.
func autoSummaryFailure(id uint) (failedAt time.Time, retry bool) {
	autoSummaryFailed.Lock()
	at, ok := autoSummaryFailed.at[id]
	autoSummaryFailed.Unlock()
	if !ok {
		return time.Time{}, false
	}
	return at, time.Since(at) > autoSummaryRetryAfter && !autoSummaryAutoExhausted(id)
}

// autoSummaryAutoExhausted — đã dùng hết số lần tự chạy cho phép.
func autoSummaryAutoExhausted(id uint) bool {
	autoSummaryPending.Lock()
	defer autoSummaryPending.Unlock()
	return autoSummaryPending.attempts[id] >= autoSummaryMaxAutoTries
}

func markAutoSummary(id uint, running bool) {
	autoSummaryPending.Lock()
	defer autoSummaryPending.Unlock()
	if running {
		autoSummaryPending.ids[id] = true
		autoSummaryPending.started[id] = time.Now()
		autoSummaryPending.attempts[id]++
		return
	}
	delete(autoSummaryPending.ids, id)
	delete(autoSummaryPending.started, id)
}

// shouldAutoSummarize — ngưỡng đếm theo rune: dưới 2.000 ký tự thì bản ghi quá
// ngắn để tóm tắt có nghĩa, gọi AI chỉ tốn quota và thời gian.
func shouldAutoSummarize(text string) bool {
	return utf8.RuneCountInString(strings.TrimSpace(text)) >= autoSummaryMinChars
}

// isAutoSummaryPending — cờ "đang chạy" có hạn dùng.
//
// Job chết vì panic để lại cờ pending mà không ai hạ; nếu tin cờ ấy vô điều kiện thì
// nhãn "Đang tóm tắt…" treo vĩnh viễn và nhánh thử lại không bao giờ chạy. Quá
// autoSummaryStaleAfter thì hạ cờ và chuyển sang trạng thái lỗi — nói thật là nó hỏng,
// thay vì tiếp tục diễn kịch "đang chạy".
func isAutoSummaryPending(id uint) bool {
	autoSummaryPending.Lock()
	pending, ok := autoSummaryPending.ids[id]
	started := autoSummaryPending.started[id]
	if ok && !started.IsZero() && time.Since(started) > autoSummaryStaleAfter {
		delete(autoSummaryPending.ids, id)
		delete(autoSummaryPending.started, id)
		autoSummaryPending.Unlock()
		markAutoSummaryFailed(id)
		return false
	}
	autoSummaryPending.Unlock()
	return pending && ok
}

// enqueueAutoSummary — đưa việc tóm tắt vào hàng đợi có trần. Bỏ qua nếu đã có
// tóm tắt hoặc đang chạy, để không gọi AI trùng cho cùng một cuộc họp.
func (h *MeetingHandler) enqueueAutoSummary(meetingID, userID uint) {
	if h.aiService == nil || meetingID == 0 {
		return
	}
	if _, _, err := h.service.GetSavedAISummary(meetingID); err == nil {
		log.Printf("auto-summary %d: BỎ QUA — đã có tóm tắt", meetingID)
		return
	}
	// Công tắc của cuộc họp: người dùng đã tắt đường TỰ ĐỘNG cho chính cuộc họp này.
	// Chỉ chặn ở đây — nút tóm tắt thủ công không đi qua hàm này nên vẫn dùng được.
	if h.db != nil {
		var m models.Meeting
		if err := h.db.Select("id", "ai_auto_off").First(&m, meetingID).Error; err == nil && m.AIAutoOff {
			log.Printf("auto-summary %d: BỎ QUA — công tắc của cuộc họp đang TẮT", meetingID)
			return
		}
	}
	if isAutoSummaryPending(meetingID) {
		log.Printf("auto-summary %d: BỎ QUA — job đang chạy", meetingID)
		return
	}
	// Trần tự chạy: provider chết vĩnh viễn thì đừng đẻ thêm job chết mỗi lần mở trang.
	// Sau hai lần, chỉ còn đường người dùng bấm tay.
	if autoSummaryAutoExhausted(meetingID) {
		log.Printf("auto-summary %d: BỎ QUA — đã hết lượt tự chạy", meetingID)
		return
	}
	clearAutoSummaryFailed(meetingID)
	markAutoSummary(meetingID, true)
	log.Printf("auto-summary %d: ĐÃ ĐƯA VÀO HÀNG ĐỢI (user %d)", meetingID, userID)
	h.enqueueBackground("tu-dong-tom-tat", func(ctx context.Context) error {
		defer markAutoSummary(meetingID, false)
		if err := h.autoSummarizeMeeting(ctx, meetingID, userID); err != nil {
			markAutoSummaryFailed(meetingID)
			return err
		}
		clearAutoSummaryFailed(meetingID)
		return nil
	})
}

// autoSummarizeMeeting — sinh + lưu tóm tắt cho một cuộc họp. Không trả lỗi ra
// người dùng: đây là việc nền, lỗi chỉ ghi log để không chặn luồng lưu.
func (h *MeetingHandler) autoSummarizeMeeting(ctx context.Context, meetingID, userID uint) error {
	var tr models.Transcript
	if err := h.service.GetDB().Where("meeting_id = ?", meetingID).First(&tr).Error; err != nil {
		return nil
	}
	_ = h.service.EnsureReadableTranscriptText(&tr)
	if !shouldAutoSummarize(tr.Text) {
		// Nói RÕ vì sao bỏ qua, kèm con số: dưới ngưỡng 2.000 rune là bỏ qua theo thiết kế,
		// nhưng nếu số rune = 0 thì đó là lỗi dữ liệu (bản ghi không dựng được văn bản đọc),
		// không phải "cuộc họp ngắn". Không có dòng này thì hai nguyên nhân trông giống nhau.
		log.Printf("auto-summary %d: BỎ QUA — bản ghi %d rune, ngưỡng %d",
			meetingID, len([]rune(strings.TrimSpace(tr.Text))), autoSummaryMinChars)
		return nil
	}

	var m models.Meeting
	if err := h.service.GetDB().First(&m, meetingID).Error; err != nil {
		return nil
	}
	if userID == 0 {
		userID = m.UserID
	}

	jobCtx, cancel := context.WithTimeout(ctx, 240*time.Second)
	defer cancel()

	summary, err := h.aiService.SummarizeMeeting(jobCtx, userID, m.Title, h.aiTranscript(&m, tr))
	if err != nil {
		return err
	}
	_, err = h.service.SaveAISummary(meetingID, userID, h.aiService.ModelName(userID), tr.Text, summary)
	return err
}

// autoSummaryFailedFlag — cuộc họp này từng tự chạy và lỗi (nhãn "Đang tóm tắt…" đã
// nhường chỗ cho câu báo lỗi). Chỉ để GHI vào vết kiểm, không dùng để quyết định gì.
func autoSummaryFailedFlag(id uint) bool {
	autoSummaryFailed.Lock()
	defer autoSummaryFailed.Unlock()
	_, bad := autoSummaryFailed.at[id]
	return bad
}
