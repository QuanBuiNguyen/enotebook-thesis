package handlers

import (
	"strings"
	"testing"
	"time"
)

// Ngưỡng 2.000 ký tự, ĐẾM THEO RUNE: tiếng Việt 2–3 byte/ký tự nên đếm theo byte
// sẽ tự động bỏ qua những cuộc họp thật sự đủ dài.
func TestShouldAutoSummarize(t *testing.T) {
	cases := []struct {
		name string
		text string
		want bool
	}{
		{"rỗng", "", false},
		{"dưới ngưỡng", strings.Repeat("a", 1999), false},
		{"đúng ngưỡng", strings.Repeat("a", 2000), true},
		{"tiếng Việt 1.000 ký tự (2.000+ byte)", strings.Repeat("ệ", 1000), false},
		{"tiếng Việt 2.000 ký tự", strings.Repeat("ệ", 2000), true},
		{"khoảng trắng thừa", "  " + strings.Repeat("a", 2000) + "  ", true},
	}
	for _, c := range cases {
		if got := shouldAutoSummarize(c.text); got != c.want {
			t.Fatalf("%s: được %v, muốn %v (rune=%d)", c.name, got, c.want, len([]rune(c.text)))
		}
	}
}

// Cờ pending phải có hạn dùng: goroutine chết vì panic không ai hạ cờ, và nếu tin cờ
// vô điều kiện thì nhãn "Đang tóm tắt…" treo vĩnh viễn còn nhánh thử lại thì không
// bao giờ chạy (nó chỉ enqueue khi KHÔNG pending).
func TestAutoSummaryPendingStaleBecomesFailure(t *testing.T) {
	const id uint = 9001
	markAutoSummary(id, true)
	if !isAutoSummaryPending(id) {
		t.Fatal("vừa đánh dấu đang chạy mà đã hết pending")
	}
	autoSummaryPending.Lock()
	autoSummaryPending.started[id] = time.Now().Add(-(autoSummaryStaleAfter + time.Minute))
	autoSummaryPending.Unlock()

	if isAutoSummaryPending(id) {
		t.Fatal("quá ngưỡng stale mà vẫn báo đang chạy — nhãn sẽ treo vĩnh viễn")
	}
	if failedAt, _ := autoSummaryFailure(id); failedAt.IsZero() {
		t.Fatal("hạ cờ stale phải chuyển sang trạng thái lỗi, không im lặng")
	}
	autoSummaryPending.Lock()
	delete(autoSummaryPending.attempts, id)
	autoSummaryPending.Unlock()
	clearAutoSummaryFailed(id)
}

// Trần hai lần tự chạy: sau đó chỉ người dùng bấm tay. Không có trần thì provider
// chết vĩnh viễn biến mỗi lần mở trang thành một job chết nữa trong log.
func TestAutoSummaryRetryCappedAfterTwoAttempts(t *testing.T) {
	const id uint = 9002
	for i := 0; i < autoSummaryMaxAutoTries; i++ {
		markAutoSummary(id, true)
		markAutoSummary(id, false)
	}
	if !autoSummaryAutoExhausted(id) {
		t.Fatalf("sau %d lần vẫn chưa coi là hết lượt", autoSummaryMaxAutoTries)
	}
	autoSummaryFailed.Lock()
	autoSummaryFailed.at[id] = time.Now().Add(-(autoSummaryRetryAfter + time.Minute))
	autoSummaryFailed.Unlock()
	if failedAt, retry := autoSummaryFailure(id); failedAt.IsZero() || retry {
		t.Fatalf("hết lượt tự chạy mà vẫn hẹn thử lại (failedAt=%v, retry=%v)", failedAt, retry)
	}
	autoSummaryPending.Lock()
	delete(autoSummaryPending.attempts, id)
	autoSummaryPending.Unlock()
	autoSummaryFailed.Lock()
	delete(autoSummaryFailed.at, id)
	autoSummaryFailed.Unlock()
}
