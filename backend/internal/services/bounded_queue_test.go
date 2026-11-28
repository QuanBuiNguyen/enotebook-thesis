package services

// W05 (phần còn lại) — test cho hàng đợi tác vụ nền có trần.
//
// Các ca bắt buộc theo W05/OPS-02: trần đồng thời, trần chờ, từ chối khi đầy
// (lỗi rõ ràng, không chặn vô hạn), chờ/huỷ/thử lại hợp lý, huỷ theo
// context.Context để tắt máy gọn, không rò goroutine, và chạy song song không
// vượt trần.

import (
	"context"
	"encoding/json"
	"errors"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// ── tiện ích test ────────────────────────────────────────────────────────────

// startTestQueue — dựng hàng đợi đã Start; tự tắt và huỷ ctx khi test kết thúc.
func startTestQueue(t *testing.T, cfg BoundedQueueConfig) *BoundedQueue {
	t.Helper()
	q, _ := startTestQueueWithCancel(t, cfg)
	return q
}

// startTestQueueWithCancel — như startTestQueue nhưng trả thêm hàm huỷ ctx vòng đời
// (cho các ca cần tự huỷ như tắt máy chủ).
func startTestQueueWithCancel(t *testing.T, cfg BoundedQueueConfig) (*BoundedQueue, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	q := NewBoundedQueue(cfg)
	q.Start(ctx)
	t.Cleanup(func() {
		stopTestQueue(t, q)
		cancel()
	})
	return q, cancel
}

// stopTestQueue — Stop với thời hạn, coi như lỗi nếu không tắt được.
func stopTestQueue(t *testing.T, q *BoundedQueue) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := q.Stop(ctx); err != nil {
		t.Fatalf("Stop hàng đợi lỗi: %v", err)
	}
}

// waitFor — chờ tới khi điều kiện đúng (thay cho sleep cứng).
func waitFor(t *testing.T, timeout time.Duration, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("hết thời gian chờ: %s", msg)
}

// gate — cổng giữ việc nền đang chạy cho tới khi test mở.
type gate struct {
	ch   chan struct{}
	once sync.Once
}

func newGate() *gate { return &gate{ch: make(chan struct{})} }

func (g *gate) release() { g.once.Do(func() { close(g.ch) }) }

// job — việc giữ chỗ: chạy tới khi cổng mở hoặc ctx bị huỷ (tôn trọng ctx).
func (g *gate) job(started chan<- struct{}) func(context.Context) error {
	return func(ctx context.Context) error {
		if started != nil {
			select {
			case started <- struct{}{}:
			default:
			}
		}
		select {
		case <-g.ch:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// concurrentCounter — đo số việc chạy đồng thời và mức cao nhất thực tế.
type concurrentCounter struct {
	mu      sync.Mutex
	current int
	max     int
}

func (c *concurrentCounter) enter() {
	c.mu.Lock()
	c.current++
	if c.current > c.max {
		c.max = c.current
	}
	c.mu.Unlock()
}

func (c *concurrentCounter) leave() {
	c.mu.Lock()
	c.current--
	c.mu.Unlock()
}

func (c *concurrentCounter) maxSeen() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.max
}

func (c *concurrentCounter) currentNow() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.current
}

// holdJob — việc giữ chỗ có đo số chạy đồng thời: chờ cổng hoặc ctx huỷ.
func (c *concurrentCounter) holdJob(g *gate) func(context.Context) error {
	return func(ctx context.Context) error {
		c.enter()
		defer c.leave()
		select {
		case <-g.ch:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// sleepJob — việc ngắn có đo số chạy đồng thời (đo cả trần lẫn thông lượng).
func (c *concurrentCounter) sleepJob(d time.Duration) func(context.Context) error {
	return func(ctx context.Context) error {
		c.enter()
		defer c.leave()
		timer := time.NewTimer(d)
		defer timer.Stop()
		select {
		case <-timer.C:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// ── trần chờ + từ chối khi đầy ───────────────────────────────────────────────

func TestQueueRejectsWhenFull(t *testing.T) {
	g := newGate()
	defer g.release()
	first := make(chan struct{})
	q := startTestQueue(t, BoundedQueueConfig{
		Name: "tran-cho", MaxConcurrency: 1, MaxPending: 2, MaxAttempts: 1,
	})

	// Việc đầu chiếm worker duy nhất.
	if err := q.Submit(context.Background(), Job{Name: "chiem-worker", Run: g.job(first)}); err != nil {
		t.Fatalf("việc đầu phải được nhận: %v", err)
	}
	<-first

	// Hai việc lấp đầy hai chỗ chờ.
	for i := 0; i < 2; i++ {
		if err := q.Submit(context.Background(), Job{Name: "cho", Run: g.job(nil)}); err != nil {
			t.Fatalf("việc chờ thứ %d phải được nhận: %v", i+1, err)
		}
	}

	// Việc thứ tư: hàng đợi đầy ⇒ TỪ CHỐI ngay, không chặn.
	start := time.Now()
	err := q.Submit(context.Background(), Job{Name: "thua", Run: func(context.Context) error { return nil }})
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("hàng đợi đầy mà vẫn nhận việc")
	}
	if !errors.Is(err, ErrQueueFull) {
		t.Fatalf("lỗi phải khớp ErrQueueFull, nhận: %v", err)
	}
	if elapsed > time.Second {
		t.Fatalf("Submit khi đầy phải trả về ngay, đã chờ %s", elapsed)
	}
	var qe *QueueError
	if !errors.As(err, &qe) {
		t.Fatalf("lỗi phải là *QueueError, nhận %T", err)
	}
	if qe.Code != QueueCodeFull {
		t.Fatalf("mã lỗi phải là %q, nhận %q", QueueCodeFull, qe.Code)
	}
	if qe.Pending != 2 || qe.MaxPending != 2 || qe.MaxRunning != 1 {
		t.Fatalf("lỗi phải kèm số liệu tải hiện tại, nhận: %+v", qe)
	}
	if !strings.Contains(err.Error(), QueueCodeFull) {
		t.Fatalf("thông báo lỗi phải chứa mã máy đọc được: %q", err.Error())
	}
	if qe.RetryAfter() < 0 {
		t.Fatalf("RetryAfter không được âm: %v", qe.RetryAfter())
	}

	stats := q.Stats()
	if stats.RejectedFull != 1 {
		t.Fatalf("phải đếm 1 lần từ chối vì đầy, nhận %d", stats.RejectedFull)
	}
	if stats.Pending != 2 || stats.Running != 1 {
		t.Fatalf("tải hiện tại sai: %+v", stats)
	}

	// Mở cổng: cả 3 việc đã nhận phải hoàn thành, hàng chờ rỗng.
	g.release()
	waitFor(t, 3*time.Second, func() bool { return q.Stats().Completed == 3 }, "cả 3 việc đã nhận phải hoàn thành")
	stats = q.Stats()
	if stats.Pending != 0 || stats.Running != 0 {
		t.Fatalf("hàng đợi phải rỗng sau khi xong: %+v", stats)
	}
}

func TestQueueRejectsImmediatelyWhenNoWaitingSlot(t *testing.T) {
	g := newGate()
	defer g.release()
	q := startTestQueue(t, BoundedQueueConfig{
		Name: "khong-cho-doi", MaxConcurrency: 1, MaxPending: 0, MaxAttempts: 1,
	})

	if err := q.Submit(context.Background(), Job{Name: "chiem", Run: g.job(nil)}); err != nil {
		t.Fatalf("việc đầu phải được nhận: %v", err)
	}
	waitFor(t, time.Second, func() bool { return q.Stats().Running == 1 }, "worker phải đang bận")

	// MaxPending = 0: không có chỗ chờ nào ⇒ từ chối ngay (không xếp hàng trong RAM).
	err := q.Submit(context.Background(), Job{Name: "thua", Run: func(context.Context) error { return nil }})
	if !errors.Is(err, ErrQueueFull) {
		t.Fatalf("MaxPending=0 thì phải từ chối khi worker bận, nhận: %v", err)
	}
	var qe *QueueError
	if !errors.As(err, &qe) || qe.MaxPending != 0 || qe.Pending != 0 {
		t.Fatalf("số liệu lỗi sai: %+v", qe)
	}
}

// ── trần đồng thời ───────────────────────────────────────────────────────────

func TestQueueRunsAtMostMaxConcurrent(t *testing.T) {
	const concurrency = 3
	g := newGate()
	defer g.release()
	counter := &concurrentCounter{}
	q := startTestQueue(t, BoundedQueueConfig{
		Name: "tran-dong-thoi", MaxConcurrency: concurrency, MaxPending: 20, MaxAttempts: 1,
	})

	for i := 0; i < 10; i++ {
		if err := q.Submit(context.Background(), Job{Name: "giu-cho", Run: counter.holdJob(g)}); err != nil {
			t.Fatalf("việc %d phải được nhận: %v", i+1, err)
		}
	}

	waitFor(t, 2*time.Second, func() bool { return counter.currentNow() == concurrency }, "đủ 3 việc chạy song song")
	time.Sleep(60 * time.Millisecond) // cho cơ hội "vượt trần" nếu có lỗi
	if got := counter.maxSeen(); got != concurrency {
		t.Fatalf("số việc chạy đồng thời tối đa phải đúng bằng %d, nhận %d", concurrency, got)
	}
	stats := q.Stats()
	if stats.Running != concurrency {
		t.Fatalf("số đang chạy phải là %d, nhận %d", concurrency, stats.Running)
	}
	if stats.Pending != 7 {
		t.Fatalf("số đang chờ phải là 7, nhận %d", stats.Pending)
	}
	if stats.RejectedFull != 0 {
		t.Fatalf("chưa vượt trần chờ mà đã từ chối: %+v", stats)
	}

	g.release()
	waitFor(t, 3*time.Second, func() bool { return q.Stats().Completed == 10 }, "cả 10 việc phải hoàn thành")
	if got := counter.maxSeen(); got > concurrency {
		t.Fatalf("đã vượt trần đồng thời: %d > %d", got, concurrency)
	}
	stats = q.Stats()
	if stats.Started != stats.Completed+stats.Failed+stats.Cancelled {
		t.Fatalf("bất biến số liệu sai: %+v", stats)
	}
}

func TestQueueConcurrentSubmittersDoNotExceedLimit(t *testing.T) {
	const (
		submitters   = 20
		perSubmitter = 10
		concurrency  = 4
	)
	counter := &concurrentCounter{}
	q := startTestQueue(t, BoundedQueueConfig{
		Name: "nhieu-nguoi-gui", MaxConcurrency: concurrency, MaxPending: 8, MaxAttempts: 1,
	})

	var accepted, rejected atomic.Int64
	var wg sync.WaitGroup
	for s := 0; s < submitters; s++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < perSubmitter; i++ {
				err := q.Submit(context.Background(), Job{Name: "ngan", Run: counter.sleepJob(2 * time.Millisecond)})
				if err == nil {
					accepted.Add(1)
					continue
				}
				if !errors.Is(err, ErrQueueFull) {
					t.Errorf("lỗi ngoài dự kiến: %v", err)
				}
				rejected.Add(1)
			}
		}()
	}
	wg.Wait()

	if got := accepted.Load() + rejected.Load(); got != submitters*perSubmitter {
		t.Fatalf("phải phân loại đủ %d lần gửi, nhận %d", submitters*perSubmitter, got)
	}
	waitFor(t, 10*time.Second, func() bool {
		s := q.Stats()
		return s.Running == 0 && s.Pending == 0 && s.Started == accepted.Load()
	}, "mọi việc đã nhận phải chạy xong")

	stats := q.Stats()
	if max := counter.maxSeen(); max > concurrency {
		t.Fatalf("đã vượt trần đồng thời khi gửi song song: %d > %d", max, concurrency)
	}
	if stats.Completed != accepted.Load() {
		t.Fatalf("số hoàn thành phải bằng số đã nhận: %d != %d", stats.Completed, accepted.Load())
	}
	if stats.RejectedFull != rejected.Load() {
		t.Fatalf("số bị từ chối sai: %d != %d", stats.RejectedFull, rejected.Load())
	}
	if stats.Failed != 0 || stats.Panics != 0 {
		t.Fatalf("không được có việc lỗi: %+v", stats)
	}
	if stats.Started != stats.Completed+stats.Failed+stats.Cancelled {
		t.Fatalf("bất biến số liệu sai: %+v", stats)
	}
}

// TestQueueParallelWorkloadStaysWithinLimit — 200 việc đẩy vào hàng đợi có trần từ
// 40 goroutine: chỗ chờ đủ rộng nên KHÔNG việc nào bị từ chối; khẳng định số việc
// chạy đồng thời đo được không bao giờ vượt trần, và mọi việc đều hoàn thành.
// (Máy này không có cgo nên không chạy được -race; tranh chấp dữ liệu được kiểm
// tra bằng nhiều goroutine + khẳng định số đếm, chạy lặp nhiều lần.)
func TestQueueParallelWorkloadStaysWithinLimit(t *testing.T) {
	const (
		totalJobs    = 200
		submitters   = 40
		concurrency  = 4
		pendingSlots = 256
	)
	counter := &concurrentCounter{}
	q := startTestQueue(t, BoundedQueueConfig{
		Name: "tai-song-song", MaxConcurrency: concurrency, MaxPending: pendingSlots, MaxAttempts: 1,
	})

	var accepted, rejected atomic.Int64
	var wg sync.WaitGroup
	for s := 0; s < submitters; s++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < totalJobs/submitters; i++ {
				err := q.Submit(context.Background(), Job{Name: "xu-ly-am-thanh", Run: counter.sleepJob(time.Millisecond)})
				if err == nil {
					accepted.Add(1)
					continue
				}
				rejected.Add(1)
				t.Errorf("chỗ chờ còn rộng mà vẫn bị từ chối (goroutine %d): %v", id, err)
			}
		}(s)
	}
	wg.Wait() // mọi goroutine gửi đã xong

	waitFor(t, 20*time.Second, func() bool {
		s := q.Stats()
		return s.Running == 0 && s.Pending == 0 && s.Completed == totalJobs
	}, "cả 200 việc phải chạy xong")

	stats := q.Stats()
	if accepted.Load() != totalJobs || rejected.Load() != 0 {
		t.Fatalf("phải nhận đủ %d việc và không từ chối lần nào: nhận %d, từ chối %d", totalJobs, accepted.Load(), rejected.Load())
	}
	if stats.Completed != totalJobs || stats.Failed != 0 || stats.Cancelled != 0 || stats.Panics != 0 {
		t.Fatalf("số liệu chạy song song sai: %+v", stats)
	}
	if max := counter.maxSeen(); max > concurrency {
		t.Fatalf("đã vượt trần đồng thời dưới tải song song: %d > %d", max, concurrency)
	}
	if counter.currentNow() != 0 {
		t.Fatalf("phải không còn việc nào đang chạy, nhận %d", counter.currentNow())
	}
}

// ── chờ có thời hạn ──────────────────────────────────────────────────────────

func TestQueueSubmitWithWaitGetsSlot(t *testing.T) {
	g := newGate()
	defer g.release()
	q := startTestQueue(t, BoundedQueueConfig{
		Name: "cho-co-thoi-han", MaxConcurrency: 1, MaxPending: 0, MaxAttempts: 1,
	})

	if err := q.Submit(context.Background(), Job{Name: "chiem", Run: g.job(nil)}); err != nil {
		t.Fatalf("việc đầu phải được nhận: %v", err)
	}
	waitFor(t, time.Second, func() bool { return q.Stats().Running == 1 }, "worker phải đang bận")

	// Không chờ ⇒ từ chối ngay.
	if err := q.Submit(context.Background(), Job{Name: "ngan", Run: func(context.Context) error { return nil }}); !errors.Is(err, ErrQueueFull) {
		t.Fatalf("gửi không chờ khi bận phải bị từ chối, nhận: %v", err)
	}

	// Có chờ ⇒ vào được ngay khi worker rảnh.
	done := make(chan error, 1)
	go func() {
		done <- q.SubmitWithWait(context.Background(), Job{Name: "cho", Run: func(context.Context) error { return nil }}, 2*time.Second)
	}()
	time.Sleep(120 * time.Millisecond)
	select {
	case err := <-done:
		t.Fatalf("việc có chờ bị trả về quá sớm khi worker còn bận: %v", err)
	default:
	}

	g.release()
	if err := <-done; err != nil {
		t.Fatalf("việc có chờ phải vào được hàng đợi: %v", err)
	}
	waitFor(t, 2*time.Second, func() bool { return q.Stats().Completed == 2 }, "cả hai việc phải chạy xong")
}

func TestQueueSubmitWithWaitTimesOut(t *testing.T) {
	g := newGate()
	defer g.release()
	q := startTestQueue(t, BoundedQueueConfig{
		Name: "het-han-cho", MaxConcurrency: 1, MaxPending: 0, MaxAttempts: 1,
	})

	if err := q.Submit(context.Background(), Job{Name: "chiem", Run: g.job(nil)}); err != nil {
		t.Fatalf("việc đầu phải được nhận: %v", err)
	}
	waitFor(t, time.Second, func() bool { return q.Stats().Running == 1 }, "worker phải đang bận")

	start := time.Now()
	err := q.SubmitWithWait(context.Background(), Job{Name: "cho-mai", Run: func(context.Context) error { return nil }}, 120*time.Millisecond)
	elapsed := time.Since(start)

	if !errors.Is(err, ErrQueueFull) {
		t.Fatalf("chờ hết thời hạn phải từ chối bằng ErrQueueFull, nhận: %v", err)
	}
	if elapsed < 100*time.Millisecond {
		t.Fatalf("phải chờ gần đủ thời hạn mới từ chối, đã trả về sau %s", elapsed)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("không được chờ quá lâu: %s", elapsed)
	}
	if got := q.Stats().RejectedFull; got != 1 {
		t.Fatalf("phải đếm 1 lần từ chối vì đầy, nhận %d", got)
	}
}

func TestQueueSubmitWithWaitRespectsContextCancel(t *testing.T) {
	g := newGate()
	defer g.release()
	q := startTestQueue(t, BoundedQueueConfig{
		Name: "huy-khi-cho", MaxConcurrency: 1, MaxPending: 0, MaxAttempts: 1,
	})

	if err := q.Submit(context.Background(), Job{Name: "chiem", Run: g.job(nil)}); err != nil {
		t.Fatalf("việc đầu phải được nhận: %v", err)
	}
	waitFor(t, time.Second, func() bool { return q.Stats().Running == 1 }, "worker phải đang bận")

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(60 * time.Millisecond)
		cancel()
	}()

	start := time.Now()
	err := q.SubmitWithWait(ctx, Job{Name: "cho-roi-huy", Run: func(context.Context) error { return nil }}, 5*time.Second)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("lỗi phải bọc context.Canceled, nhận: %v", err)
	}
	var qe *QueueError
	if !errors.As(err, &qe) || qe.Code != QueueCodeCancelled {
		t.Fatalf("mã lỗi phải là %q, nhận: %+v", QueueCodeCancelled, qe)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("huỷ ctx phải đưa người gửi ra ngay, đã chờ %s", elapsed)
	}
	if got := q.Stats().RejectedCancel; got != 1 {
		t.Fatalf("phải đếm 1 lần bị huỷ khi chờ, nhận %d", got)
	}
}

func TestQueueRejectionCarriesRetryHint(t *testing.T) {
	g := newGate()
	defer g.release()
	q := startTestQueue(t, BoundedQueueConfig{
		Name: "goi-y-cho", MaxConcurrency: 1, MaxPending: 0, MaxAttempts: 1,
	})

	// Một việc ngắn để hàng đợi biết thời lượng trung bình của một việc.
	if err := q.Submit(context.Background(), Job{Name: "ngan", Run: func(context.Context) error {
		time.Sleep(20 * time.Millisecond)
		return nil
	}}); err != nil {
		t.Fatalf("việc ngắn phải được nhận: %v", err)
	}
	waitFor(t, time.Second, func() bool { return q.Stats().Completed == 1 }, "việc ngắn phải xong")

	if err := q.Submit(context.Background(), Job{Name: "giu", Run: g.job(nil)}); err != nil {
		t.Fatalf("việc giữ chỗ phải được nhận: %v", err)
	}
	waitFor(t, time.Second, func() bool { return q.Stats().Running == 1 }, "worker phải đang bận")

	err := q.Submit(context.Background(), Job{Name: "thua", Run: func(context.Context) error { return nil }})
	var qe *QueueError
	if !errors.As(err, &qe) {
		t.Fatalf("lỗi phải là *QueueError, nhận: %T (%v)", err, err)
	}
	if qe.RetryAfter() <= 0 {
		t.Fatalf("đã biết thời lượng việc thì RetryAfter phải > 0, nhận %v", qe.RetryAfter())
	}
	if q.Stats().AvgDurationMS <= 0 {
		t.Fatalf("phải ghi nhận thời lượng trung bình: %+v", q.Stats())
	}
}

// ── huỷ / tắt gọn ────────────────────────────────────────────────────────────

func TestQueueStopCancelsPendingAndRunning(t *testing.T) {
	g := newGate()
	defer g.release()
	var ranPending atomic.Int64
	q := startTestQueue(t, BoundedQueueConfig{
		Name: "tat-gon", MaxConcurrency: 1, MaxPending: 4, MaxAttempts: 1,
	})

	if err := q.Submit(context.Background(), Job{Name: "dang-chay", Run: g.job(nil)}); err != nil {
		t.Fatalf("việc đầu phải được nhận: %v", err)
	}
	waitFor(t, time.Second, func() bool { return q.Stats().Running == 1 }, "việc đầu phải đang chạy")
	for i := 0; i < 3; i++ {
		if err := q.Submit(context.Background(), Job{Name: "dang-cho", Run: func(context.Context) error {
			ranPending.Add(1)
			return nil
		}}); err != nil {
			t.Fatalf("việc chờ thứ %d phải được nhận: %v", i+1, err)
		}
	}
	if got := q.Stats().Pending; got != 3 {
		t.Fatalf("phải có 3 việc đang chờ, nhận %d", got)
	}

	stopCtx, stopCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer stopCancel()
	if err := q.Stop(stopCtx); err != nil {
		t.Fatalf("Stop phải tắt gọn, nhận: %v", err)
	}

	stats := q.Stats()
	if stats.Accepting {
		t.Fatal("sau Stop hàng đợi không được nhận việc")
	}
	if stats.Pending != 0 || stats.Running != 0 {
		t.Fatalf("sau Stop không được còn việc: %+v", stats)
	}
	if stats.Cancelled != 4 {
		t.Fatalf("cả 4 việc phải được tính là huỷ, nhận %d", stats.Cancelled)
	}
	if ranPending.Load() != 0 {
		t.Fatalf("việc đang chờ KHÔNG được chạy sau Stop, nhận %d", ranPending.Load())
	}

	// Gửi sau khi dừng ⇒ từ chối rõ ràng, không panic, không chặn.
	err := q.Submit(context.Background(), Job{Name: "sau-khi-dung", Run: func(context.Context) error { return nil }})
	if !errors.Is(err, ErrQueueStopped) {
		t.Fatalf("gửi sau Stop phải bị từ chối bằng ErrQueueStopped, nhận: %v", err)
	}
	// Stop lần hai không được panic.
	stopTestQueue(t, q)
}

func TestQueueStopTimesOutWhenJobIgnoresContext(t *testing.T) {
	unblock := make(chan struct{})
	entered := make(chan struct{})
	q := startTestQueue(t, BoundedQueueConfig{
		Name: "cung-nhac", MaxConcurrency: 1, MaxPending: 1, MaxAttempts: 1,
	})

	if err := q.Submit(context.Background(), Job{Name: "khong-nghe-ctx", Run: func(context.Context) error {
		close(entered)
		<-unblock // cố tình KHÔNG tôn trọng ctx
		return nil
	}}); err != nil {
		t.Fatalf("việc phải được nhận: %v", err)
	}
	<-entered

	stopCtx, stopCancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer stopCancel()
	err := q.Stop(stopCtx)
	if !errors.Is(err, ErrQueueShutdownTimeout) {
		t.Fatalf("phải báo hết thời hạn thay vì treo vô hạn, nhận: %v", err)
	}

	close(unblock) // giải phóng việc cứng đầu
	waitFor(t, 2*time.Second, func() bool { return q.Stats().Running == 0 }, "việc cứng đầu phải kết thúc sau khi được giải phóng")
	stopTestQueue(t, q)
}

func TestQueueBaseContextCancelStopsWorkers(t *testing.T) {
	g := newGate()
	defer g.release()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	q := NewBoundedQueue(BoundedQueueConfig{
		Name: "tat-tien-trinh", MaxConcurrency: 2, MaxPending: 4, MaxAttempts: 1,
	})
	q.Start(ctx)

	if err := q.Submit(context.Background(), Job{Name: "dang-chay", Run: g.job(nil)}); err != nil {
		t.Fatalf("việc phải được nhận: %v", err)
	}
	waitFor(t, time.Second, func() bool { return q.Stats().Running == 1 }, "việc phải đang chạy")

	cancel() // tiến trình tắt: ctx vòng đời bị huỷ
	waitFor(t, 2*time.Second, func() bool { return q.Stats().Running == 0 }, "việc đang chạy phải dừng theo ctx vòng đời")

	if err := q.Submit(context.Background(), Job{Name: "sau-khi-tat", Run: func(context.Context) error { return nil }}); !errors.Is(err, ErrQueueStopped) {
		t.Fatalf("sau khi tắt tiến trình phải từ chối bằng ErrQueueStopped, nhận: %v", err)
	}
	stopTestQueue(t, q) // vẫn phải tắt êm, không treo
}

func TestQueueRejectsBeforeStartAndAfterStop(t *testing.T) {
	q := NewBoundedQueue(BoundedQueueConfig{Name: "vong-doi", MaxConcurrency: 2, MaxPending: 2, MaxAttempts: 1})

	err := q.Submit(context.Background(), Job{Name: "som", Run: func(context.Context) error { return nil }})
	var qe *QueueError
	if !errors.As(err, &qe) || qe.Code != QueueCodeNotStarted {
		t.Fatalf("gửi trước Start phải là %q, nhận: %v", QueueCodeNotStarted, err)
	}
	if !errors.Is(err, ErrQueueNotStarted) {
		t.Fatalf("errors.Is(err, ErrQueueNotStarted) phải đúng: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	q.Start(ctx)
	if err := q.Submit(context.Background(), Job{Name: "sau-start", Run: func(context.Context) error { return nil }}); err != nil {
		t.Fatalf("sau Start phải nhận được việc: %v", err)
	}
	waitFor(t, 2*time.Second, func() bool { return q.Stats().Completed == 1 }, "việc phải chạy xong trước khi Stop")
	stopTestQueue(t, q)

	if err := q.Submit(context.Background(), Job{Name: "sau-stop", Run: func(context.Context) error { return nil }}); !errors.Is(err, ErrQueueStopped) {
		t.Fatalf("sau Stop phải từ chối bằng ErrQueueStopped, nhận: %v", err)
	}
	stats := q.Stats()
	if stats.RejectedStopped != 2 {
		t.Fatalf("phải đếm 2 lần từ chối vì dừng/chưa chạy, nhận %d", stats.RejectedStopped)
	}
	if stats.RejectedFull != 0 {
		t.Fatalf("không được đếm từ chối vì đầy: %+v", stats)
	}
	if stats.Started != 1 || stats.Completed != 1 || stats.Failed != 0 {
		t.Fatalf("số liệu sai: %+v", stats)
	}
}

// ── thử lại ──────────────────────────────────────────────────────────────────

func TestQueueRetriesUntilSuccess(t *testing.T) {
	var attempts atomic.Int64
	q := startTestQueue(t, BoundedQueueConfig{
		Name: "thu-lai-thanh-cong", MaxConcurrency: 1, MaxPending: 1, MaxAttempts: 3,
		RetryBaseDelay: time.Millisecond,
	})

	if err := q.Submit(context.Background(), Job{Name: "hay-loi", Run: func(context.Context) error {
		if attempts.Add(1) < 3 {
			return errors.New("lỗi tạm thời")
		}
		return nil
	}}); err != nil {
		t.Fatalf("việc phải được nhận: %v", err)
	}

	waitFor(t, 3*time.Second, func() bool { return q.Stats().Completed == 1 }, "việc phải thành công sau khi thử lại")
	stats := q.Stats()
	if stats.Retried != 2 {
		t.Fatalf("phải thử lại 2 lần, nhận %d", stats.Retried)
	}
	if stats.Failed != 0 {
		t.Fatalf("không được tính thất bại: %+v", stats)
	}
	if got := attempts.Load(); got != 3 {
		t.Fatalf("phải gọi hàm 3 lần, nhận %d", got)
	}
}

func TestQueueRetryExhaustedCountsFailure(t *testing.T) {
	var attempts atomic.Int64
	q := startTestQueue(t, BoundedQueueConfig{
		Name: "thu-lai-het-luot", MaxConcurrency: 1, MaxPending: 1, MaxAttempts: 2,
		RetryBaseDelay: time.Millisecond,
	})

	if err := q.Submit(context.Background(), Job{Name: "luon-loi", Run: func(context.Context) error {
		attempts.Add(1)
		return errors.New("hỏng")
	}}); err != nil {
		t.Fatalf("việc phải được nhận: %v", err)
	}

	waitFor(t, 3*time.Second, func() bool { return q.Stats().Failed == 1 }, "việc phải thất bại sau khi hết lượt thử")
	stats := q.Stats()
	if stats.Retried != 1 {
		t.Fatalf("phải thử lại đúng 1 lần, nhận %d", stats.Retried)
	}
	if got := attempts.Load(); got != 2 {
		t.Fatalf("phải gọi hàm đúng 2 lần, nhận %d", got)
	}
	if stats.Started != stats.Completed+stats.Failed+stats.Cancelled {
		t.Fatalf("bất biến số liệu sai: %+v", stats)
	}
}

func TestQueueDoesNotRetryAfterCancel(t *testing.T) {
	var attempts atomic.Int64
	q, cancel := startTestQueueWithCancel(t, BoundedQueueConfig{
		Name: "huy-giua-thu-lai", MaxConcurrency: 1, MaxPending: 1, MaxAttempts: 5,
		RetryBaseDelay: 200 * time.Millisecond,
	})

	if err := q.Submit(context.Background(), Job{Name: "loi-roi-huy", Run: func(context.Context) error {
		attempts.Add(1)
		return errors.New("hỏng")
	}}); err != nil {
		t.Fatalf("việc phải được nhận: %v", err)
	}
	waitFor(t, 2*time.Second, func() bool { return attempts.Load() >= 1 }, "việc phải chạy lần đầu")

	cancel() // huỷ vòng đời trong lúc đang chờ thử lại
	stopCtx, stopCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer stopCancel()
	start := time.Now()
	if err := q.Stop(stopCtx); err != nil {
		t.Fatalf("Stop phải xong nhanh vì lần thử lại bị huỷ: %v", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("Stop phải không chờ hết backoff: %s", elapsed)
	}

	stats := q.Stats()
	if stats.Cancelled != 1 {
		t.Fatalf("việc phải được tính là huỷ, nhận: %+v", stats)
	}
	if stats.Failed != 0 {
		t.Fatalf("không được tính thất bại khi bị huỷ: %+v", stats)
	}
	if stats.Retried > 1 {
		t.Fatalf("bị huỷ thì không được thử lại nhiều lần: %+v", stats)
	}
	if attempts.Load() > 2 {
		t.Fatalf("không được gọi hàm thêm nhiều lần sau khi huỷ: %d", attempts.Load())
	}
}

// ── chặn panic + giới hạn thời gian một việc ─────────────────────────────────

func TestQueuePanicIsContained(t *testing.T) {
	q := startTestQueue(t, BoundedQueueConfig{
		Name: "chan-panic", MaxConcurrency: 1, MaxPending: 2, MaxAttempts: 1,
	})

	if err := q.Submit(context.Background(), Job{Name: "no", Run: func(context.Context) error {
		panic("bùm")
	}}); err != nil {
		t.Fatalf("việc phải được nhận: %v", err)
	}
	if err := q.Submit(context.Background(), Job{Name: "sau-panic", Run: func(context.Context) error { return nil }}); err != nil {
		t.Fatalf("việc sau panic phải được nhận: %v", err)
	}

	waitFor(t, 3*time.Second, func() bool { return q.Stats().Completed == 1 }, "worker phải sống sót sau panic và chạy việc kế tiếp")
	stats := q.Stats()
	if stats.Panics != 1 {
		t.Fatalf("phải đếm 1 panic, nhận %d", stats.Panics)
	}
	if stats.Failed != 1 {
		t.Fatalf("việc panic phải tính là thất bại, nhận %d", stats.Failed)
	}
}

func TestQueueJobTimeoutStopsLongJob(t *testing.T) {
	sawDeadline := make(chan error, 1)
	q := startTestQueue(t, BoundedQueueConfig{
		Name: "tran-thoi-gian-viec", MaxConcurrency: 1, MaxPending: 1, MaxAttempts: 1,
		JobTimeout: 60 * time.Millisecond,
	})

	if err := q.Submit(context.Background(), Job{Name: "chay-mai", Run: func(ctx context.Context) error {
		<-ctx.Done()
		sawDeadline <- ctx.Err()
		return ctx.Err()
	}}); err != nil {
		t.Fatalf("việc phải được nhận: %v", err)
	}

	select {
	case err := <-sawDeadline:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("việc phải thấy hết hạn theo JobTimeout, nhận: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("JobTimeout không cắt được việc chạy quá lâu")
	}

	waitFor(t, 2*time.Second, func() bool { return q.Stats().Failed == 1 }, "việc quá hạn phải tính là thất bại")
	if got := q.Stats().Cancelled; got != 0 {
		t.Fatalf("ctx hàng đợi chưa huỷ nên không tính là huỷ, nhận %d", got)
	}
}

// ── số liệu ──────────────────────────────────────────────────────────────────

func TestQueueStatsFieldsAndInvariant(t *testing.T) {
	q := startTestQueue(t, BoundedQueueConfig{
		Name: "so-lieu", MaxConcurrency: 2, MaxPending: 3, MaxAttempts: 2,
		RetryBaseDelay: time.Millisecond,
	})

	for i := 0; i < 4; i++ {
		// Dùng bản CÓ CHỜ: cấu hình nhỏ (2 chạy + 3 chờ) nên gửi không chờ có thể
		// bị từ chối ngay khi cả 2 worker còn chưa kịp lấy việc đầu.
		if err := q.SubmitWithWait(context.Background(), Job{Name: "ok", Run: func(context.Context) error { return nil }}, 3*time.Second); err != nil {
			t.Fatalf("việc %d phải được nhận: %v", i+1, err)
		}
	}
	if err := q.SubmitWithWait(context.Background(), Job{Name: "loi", Run: func(context.Context) error {
		return errors.New("hỏng")
	}}, 3*time.Second); err != nil {
		t.Fatalf("việc lỗi phải được nhận: %v", err)
	}

	waitFor(t, 5*time.Second, func() bool {
		s := q.Stats()
		return s.Completed == 4 && s.Failed == 1
	}, "phải chạy xong cả 5 việc")

	stats := q.Stats()
	if stats.Name != "so-lieu" || stats.MaxConcurrency != 2 || stats.MaxPending != 3 {
		t.Fatalf("cấu hình trong số liệu sai: %+v", stats)
	}
	if stats.Started != stats.Completed+stats.Failed+stats.Cancelled {
		t.Fatalf("bất biến Started = Completed + Failed + Cancelled sai: %+v", stats)
	}
	if stats.Retried != 1 {
		t.Fatalf("việc lỗi phải thử lại 1 lần, nhận %d", stats.Retried)
	}

	raw, err := json.Marshal(stats)
	if err != nil {
		t.Fatalf("không marshal được số liệu: %v", err)
	}
	for _, field := range []string{`"running"`, `"pending"`, `"rejected_full_total"`, `"completed_total"`, `"max_concurrency"`, `"max_pending"`} {
		if !strings.Contains(string(raw), field) {
			t.Fatalf("số liệu thiếu trường %s: %s", field, raw)
		}
	}
}

// ── việc định kỳ gửi qua hàng đợi ────────────────────────────────────────────

func TestQueueScheduleEverySubmitsThroughQueue(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	q := NewBoundedQueue(BoundedQueueConfig{Name: "dinh-ky", MaxConcurrency: 1, MaxPending: 2, MaxAttempts: 1})
	q.Start(ctx)

	var runs atomic.Int64
	q.ScheduleEvery(ctx, "don-dinh-ky", 15*time.Millisecond, func(context.Context) error {
		runs.Add(1)
		return nil
	}, true, 0)

	waitFor(t, 3*time.Second, func() bool { return runs.Load() >= 3 }, "việc định kỳ phải được gửi lặp lại")
	cancel()
	after := runs.Load()
	time.Sleep(60 * time.Millisecond)
	if got := runs.Load(); got != after {
		t.Fatalf("huỷ ctx rồi mà việc định kỳ vẫn chạy: %d → %d", after, got)
	}
	stopTestQueue(t, q)
}

func TestQueueScheduleEverySkipsWhenFull(t *testing.T) {
	g := newGate()
	defer g.release()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	q := NewBoundedQueue(BoundedQueueConfig{Name: "dinh-ky-day", MaxConcurrency: 1, MaxPending: 0, MaxAttempts: 1})
	q.Start(ctx)

	if err := q.Submit(context.Background(), Job{Name: "giu-cho", Run: g.job(nil)}); err != nil {
		t.Fatalf("việc giữ chỗ phải được nhận: %v", err)
	}
	waitFor(t, time.Second, func() bool { return q.Stats().Running == 1 }, "worker phải đang bận")

	var runs atomic.Int64
	q.ScheduleEvery(ctx, "khong-chen-duoc", 5*time.Millisecond, func(context.Context) error {
		runs.Add(1)
		return nil
	}, true, 0)
	time.Sleep(100 * time.Millisecond)

	if got := runs.Load(); got != 0 {
		t.Fatalf("hàng đợi đầy thì việc định kỳ phải bị BỎ (không chạy), nhận %d", got)
	}
	if got := q.Stats().RejectedFull; got == 0 {
		t.Fatal("các lần bỏ việc định kỳ phải được đếm là từ chối vì đầy")
	}
	stopTestQueue(t, q) // Stop phải chờ cả vòng lặp định kỳ (không rò goroutine)
}

// ── không rò goroutine ───────────────────────────────────────────────────────

func TestQueueNoGoroutineLeak(t *testing.T) {
	before := runtime.NumGoroutine()

	for i := 0; i < 5; i++ {
		ctx, cancel := context.WithCancel(context.Background())
		q := NewBoundedQueue(BoundedQueueConfig{
			Name: "ro-ri", MaxConcurrency: 3, MaxPending: 4, MaxAttempts: 1,
		})
		q.Start(ctx)
		q.ScheduleEvery(ctx, "dinh-ky", 5*time.Millisecond, func(context.Context) error { return nil }, true, 0)
		for j := 0; j < 12; j++ {
			_ = q.Submit(context.Background(), Job{Name: "ngan", Run: func(context.Context) error { return nil }})
		}
		stopTestQueue(t, q)
		cancel()
	}

	waitFor(t, 3*time.Second, func() bool { return runtime.NumGoroutine() <= before+2 },
		"worker của hàng đợi phải thoát hết sau Stop")
	if after := runtime.NumGoroutine(); after > before+2 {
		t.Fatalf("rò goroutine: trước %d, sau %d", before, after)
	}
}
