package services

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"sync/atomic"
	"time"
)

// ─────────────────────────────────────────────────────────────────────────────
// W05 (phần còn lại) — HÀNG ĐỢI TÁC VỤ NỀN CÓ TRẦN (finding OPS-02/OPS-01)
//
// Vấn đề: các việc nền (xử lý âm thanh, tóm tắt/biên bản AI, dọn file) trước đây
// được gọi thẳng bằng `go func() {...}` nên KHÔNG có trần: một đợt tải lớn sinh ra
// số goroutine tỉ lệ với số yêu cầu. Hệ quả thật: bộ nhớ phình (mỗi việc giữ
// transcript/segments trong RAM), GPU/CPU bị dồn, tiến trình có thể bị OOM, và
// không có cách nào nhìn thấy đang có bao nhiêu việc.
//
// Hàng đợi này đặt HAI trần tách biệt:
//   - MaxConcurrency: số việc ĐANG CHẠY đồng thời (trần tài nguyên);
//   - MaxPending:     số việc được phép CHỜ (trần bộ nhớ).
//
// Tổng số việc nằm trong hệ thống luôn ≤ MaxConcurrency + MaxPending (hằng số do
// cấu hình), nên flood không thể làm phình bộ nhớ. Khi đầy, Submit TỪ CHỐI ngay
// bằng *QueueError có mã đọc được bằng máy (`queue_full`) kèm gợi ý thời điểm thử
// lại: KHÔNG chặn vô hạn, KHÔNG cấp thêm goroutine, KHÔNG xếp hàng trong DB.
//
// Hợp đồng ngữ cảnh (chỗ dễ hiểu sai nhất — ghi rõ để không dùng sai):
//   - ctx truyền vào Submit/SubmitWithWait chỉ áp dụng cho BƯỚC GỬI (chờ chỗ
//     trống). Nó KHÔNG điều khiển việc chạy: việc nền phải sống tiếp sau khi
//     request HTTP kết thúc. Nếu lấy ctx của request làm ctx của việc thì hàng đợi
//     sẽ tự huỷ đúng những việc vừa nhận (đã từng là lỗi phổ biến của mô hình
//     "goroutine nền dùng ctx của request").
//   - ctx của việc chạy là ctx truyền vào Start (vòng đời tiến trình) kết hợp
//     JobTimeout. Vì vậy: tắt máy chủ (huỷ ctx đó) hoặc Stop() sẽ huỷ việc đang
//     chạy và bỏ việc đang chờ — đúng thứ cần cho việc tắt máy gọn.
//
// Thử lại: một việc lỗi được chạy lại tối đa MaxAttempts lần với backoff tăng gấp
// đôi (chặn theo ctx, không "retry storm"); việc bị huỷ thì KHÔNG thử lại.
// Panic trong việc được chặn lại (recover) để một việc hỏng không giết worker.
// ─────────────────────────────────────────────────────────────────────────────

const (
	// Giá trị mặc định khi cấu hình để trống/không hợp lệ.
	queueDefaultConcurrency = 4
	queueDefaultPending     = 64
	queueDefaultAttempts    = 1
	queueDefaultRetryBase   = 500 * time.Millisecond
	queueMaxRetryShift      = 6           // backoff tối đa ~32 lần delay gốc
	queueMaxRetryDelay      = time.Minute // trần cứng cho một lần chờ thử lại
	queueMaxRetryHint       = time.Hour   // trần cho gợi ý Retry-After
	// queueWaitPollInterval — nhịp thử lại khi người gửi xin CHỜ chỗ trống.
	queueWaitPollInterval = 2 * time.Millisecond
	// queueNoSlotGrace — ân hạn cực ngắn cho cấu hình MaxPending = 0 (không cho
	// việc nào chờ): đủ để worker kịp vào vòng nhận, tránh từ chối oan.
	queueNoSlotGrace = 2 * time.Millisecond
)

// Mã lỗi đọc được bằng máy, đặt trong QueueError.Code. Tầng HTTP/log dùng mã này
// để đổi thành 429/503 mà không phải so khớp chuỗi tiếng Việt.
const (
	QueueCodeFull       = "queue_full"
	QueueCodeStopped    = "queue_stopped"
	QueueCodeNotStarted = "queue_not_started"
	QueueCodeCancelled  = "queue_cancelled"
)

var (
	// ErrQueueFull — hàng đợi đã đầy (hết chỗ chờ); gửi lại sau rồi thử lại.
	ErrQueueFull = errors.New("hàng đợi tác vụ nền đã đầy")
	// ErrQueueStopped — hàng đợi đã dừng, không nhận việc mới.
	ErrQueueStopped = errors.New("hàng đợi tác vụ nền đã dừng")
	// ErrQueueNotStarted — quên gọi Start trước khi gửi việc.
	ErrQueueNotStarted = errors.New("hàng đợi tác vụ nền chưa khởi động")
	// ErrQueueShutdownTimeout — worker chưa thoát trong thời hạn cho phép (có việc
	// không tôn trọng ctx). Trả lỗi thay vì treo vô hạn.
	ErrQueueShutdownTimeout = errors.New("hàng đợi tác vụ nền không tắt kịp trong thời hạn")

	// Lỗi nội bộ dùng khi đang giữ khoá, được đổi thành *QueueError trước khi trả ra.
	errQueueInternalNotStarted = errors.New("chưa khởi động")
	errQueueInternalStopped    = errors.New("đã dừng")
)

// QueueError — lỗi từ chối của hàng đợi, kèm ngữ cảnh tải hiện tại và gợi ý thời
// điểm thử lại. Không chứa nội dung người dùng (chỉ tên loại việc + số đếm).
type QueueError struct {
	Code       string // queue_full | queue_stopped | queue_not_started | queue_cancelled
	Queue      string // tên hàng đợi (nhãn ngắn, do cấu hình)
	Reason     string // giải thích tiếng Việt cho người vận hành
	Running    int    // số việc đang chạy lúc bị từ chối
	Pending    int    // số việc đang chờ lúc bị từ chối
	MaxRunning int
	MaxPending int

	retryAfter time.Duration
	cause      error
}

func (e *QueueError) Error() string {
	hint := ""
	if e.retryAfter > 0 {
		hint = fmt.Sprintf(" Nên thử lại sau khoảng %s.", e.retryAfter.Round(time.Millisecond))
	}
	return fmt.Sprintf("[%s] %s (hàng đợi %q: đang chạy %d/%d, đang chờ %d/%d).%s",
		e.Code, e.Reason, e.Queue, e.Running, e.MaxRunning, e.Pending, e.MaxPending, hint)
}

// RetryAfter — gợi ý thời gian nên chờ trước khi gửi lại (0 = chưa ước lượng được).
func (e *QueueError) RetryAfter() time.Duration { return e.retryAfter }

// Unwrap — để errors.Is(err, context.Canceled) hoạt động với ca bị huỷ.
func (e *QueueError) Unwrap() error { return e.cause }

// Is — cho phép errors.Is(err, ErrQueueFull) / ErrQueueStopped theo mã.
func (e *QueueError) Is(target error) bool {
	switch target {
	case ErrQueueFull:
		return e.Code == QueueCodeFull
	case ErrQueueStopped:
		return e.Code == QueueCodeStopped
	case ErrQueueNotStarted:
		return e.Code == QueueCodeNotStarted
	}
	return false
}

// QueueStats — số liệu hàng đợi để đưa vào /api/metrics hoặc log vận hành.
// Chỉ là số đếm theo tên loại việc; KHÔNG chứa transcript/tên người dùng.
type QueueStats struct {
	Name            string `json:"name"`
	MaxConcurrency  int    `json:"max_concurrency"`
	MaxPending      int    `json:"max_pending"`
	Running         int    `json:"running"`
	Pending         int    `json:"pending"`
	Accepting       bool   `json:"accepting"`
	Started         int64  `json:"started_total"`
	Completed       int64  `json:"completed_total"`
	Failed          int64  `json:"failed_total"`
	Retried         int64  `json:"retried_total"`
	Cancelled       int64  `json:"cancelled_total"`
	RejectedFull    int64  `json:"rejected_full_total"`
	RejectedStopped int64  `json:"rejected_stopped_total"`
	RejectedCancel  int64  `json:"rejected_cancelled_total"`
	Panics          int64  `json:"panics_total"`
	AvgDurationMS   int64  `json:"avg_job_duration_ms"`
}

// BoundedQueueConfig — cấu hình hàng đợi. Giá trị 0/âm được thay bằng mặc định
// (trừ MaxPending: 0 là hợp lệ và nghĩa là "không cho việc nào chờ").
type BoundedQueueConfig struct {
	Name           string
	MaxConcurrency int
	// MaxPending — số việc được phép CHỜ. 0 = không cho việc nào chờ: chỉ nhận khi
	// có worker rảnh ngay (bị từ chối khi mọi worker đang bận).
	MaxPending     int
	MaxAttempts    int
	RetryBaseDelay time.Duration
	// JobTimeout — trần thời gian cho MỘT lần thử (0 = không giới hạn).
	JobTimeout time.Duration
	// Logger — hàm ghi log tuỳ chọn; để trống thì dùng log chuẩn của tiến trình.
	Logger func(string)
}

// Job — một việc nền. Run BẮT BUỘC phải tôn trọng ctx: khi ctx bị huỷ (tắt máy
// chủ, Stop, hết JobTimeout) thì hàm cần trả về sớm, nếu không việc tắt máy sẽ
// phải chờ tới khi hàm tự kết thúc.
type Job struct {
	// Name — nhãn ngắn của LOẠI việc (ví dụ "tom-tat-cuoc-hop"). Không đặt nội
	// dung người dùng (tiêu đề cuộc họp, tên tệp, transcript) vào đây.
	Name string
	Run  func(ctx context.Context) error
	// MaxAttempts — ghi đè số lần thử của hàng đợi cho riêng việc này (0 = dùng
	// cấu hình hàng đợi).
	MaxAttempts int
}

// queueJob — việc đã nằm trong hàng đợi, đã gắn ctx vòng đời tiến trình.
type queueJob struct {
	name        string
	run         func(ctx context.Context) error
	maxAttempts int
	ctx         context.Context
	enqueuedAt  time.Time
}

// BoundedQueue — hàng đợi có trần. An toàn với nhiều goroutine.
type BoundedQueue struct {
	name           string
	maxConcurrency int
	maxPending     int
	maxAttempts    int
	retryBaseDelay time.Duration
	jobTimeout     time.Duration
	logger         func(string)

	// mu bảo vệ `accepting` + việc đóng `done`. Submit giữ RLock trong lúc thử gửi
	// nên Stop (cần Lock) không thể đóng hàng đợi xen giữa → không "send on closed
	// channel".
	mu         sync.RWMutex
	started    bool
	accepting  bool
	done       chan struct{}
	baseCtx    context.Context
	cancelBase context.CancelFunc

	pending chan *queueJob
	space   *spaceNotifier
	wg      sync.WaitGroup // worker
	schedWG sync.WaitGroup // vòng lặp gửi việc định kỳ

	running   atomic.Int64
	startedN  atomic.Int64
	completed atomic.Int64
	failed    atomic.Int64
	retried   atomic.Int64
	cancelled atomic.Int64
	rejectedF atomic.Int64
	rejectedS atomic.Int64
	rejectedC atomic.Int64
	panics    atomic.Int64
	avgDur    atomic.Int64 // EWMA thời lượng một việc (nanosecond), 0 = chưa biết
}

// spaceNotifier — kênh "broadcast" báo có chỗ trống. Dùng đóng kênh rồi thay kênh
// mới thay vì gửi vào kênh có đệm: một lần có chỗ đánh thức được MỌI người đang
// chờ (không mất tín hiệu khi nhiều việc xong cùng lúc).
type spaceNotifier struct {
	mu sync.Mutex
	ch chan struct{}
}

func newSpaceNotifier() *spaceNotifier { return &spaceNotifier{ch: make(chan struct{})} }

func (n *spaceNotifier) wait() <-chan struct{} {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.ch
}

func (n *spaceNotifier) broadcast() {
	n.mu.Lock()
	defer n.mu.Unlock()
	close(n.ch)
	n.ch = make(chan struct{})
}

// NewBoundedQueue — dựng hàng đợi (chưa chạy; phải gọi Start).
func NewBoundedQueue(cfg BoundedQueueConfig) *BoundedQueue {
	if cfg.MaxConcurrency <= 0 {
		cfg.MaxConcurrency = queueDefaultConcurrency
	}
	if cfg.MaxPending < 0 {
		cfg.MaxPending = 0
	}
	if cfg.MaxAttempts <= 0 {
		cfg.MaxAttempts = queueDefaultAttempts
	}
	if cfg.RetryBaseDelay <= 0 {
		cfg.RetryBaseDelay = queueDefaultRetryBase
	}
	name := cfg.Name
	if name == "" {
		name = "background"
	}
	return &BoundedQueue{
		name:           name,
		maxConcurrency: cfg.MaxConcurrency,
		maxPending:     cfg.MaxPending,
		maxAttempts:    cfg.MaxAttempts,
		retryBaseDelay: cfg.RetryBaseDelay,
		jobTimeout:     cfg.JobTimeout,
		logger:         cfg.Logger,
		accepting:      false,
		done:           make(chan struct{}),
		pending:        make(chan *queueJob, cfg.MaxPending),
		space:          newSpaceNotifier(),
	}
}

// Start — mở hàng đợi và chạy MaxConcurrency worker. ctx là vòng đời của hàng đợi:
// huỷ ctx (ví dụ khi tiến trình tắt) là worker dừng và mọi việc đang chạy nhận
// ctx huỷ. Gọi nhiều lần chỉ có tác dụng lần đầu.
func (q *BoundedQueue) Start(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}
	q.mu.Lock()
	if q.started {
		q.mu.Unlock()
		return
	}
	base, cancel := context.WithCancel(ctx)
	q.baseCtx = base
	q.cancelBase = cancel
	q.started = true
	q.accepting = true
	q.mu.Unlock()

	ready := make(chan struct{}, q.maxConcurrency)
	for i := 0; i < q.maxConcurrency; i++ {
		q.wg.Add(1)
		go q.worker(ready)
	}
	// Chờ mọi worker thực sự vào vòng lặp trước khi trả về. Nếu không, cấu hình
	// "không cho việc nào chờ" (MaxPending = 0) sẽ từ chối oan việc đầu tiên ngay
	// sau Start vì lúc đó chưa worker nào đang chờ nhận.
	for i := 0; i < q.maxConcurrency; i++ {
		<-ready
	}
	q.logf("khởi động: tối đa %d việc chạy song song, %d việc chờ, %d lần thử/việc",
		q.maxConcurrency, q.maxPending, q.maxAttempts)
}

// worker — lấy việc từ hàng chờ và chạy. Thoát khi hàng đợi dừng hoặc ctx vòng đời
// bị huỷ; việc còn trong hàng chờ khi đó KHÔNG chạy (được đếm là huỷ ở Stop).
func (q *BoundedQueue) worker(ready chan<- struct{}) {
	defer q.wg.Done()
	if ready != nil {
		ready <- struct{}{} // báo đã sẵn sàng (kênh có đệm đúng bằng số worker)
	}
	for {
		select {
		case <-q.done:
			return
		case <-q.baseCtx.Done():
			return
		case job := <-q.pending:
			q.execute(job)
		}
	}
}

// execute — chạy một việc, có thử lại và chặn panic.
func (q *BoundedQueue) execute(job *queueJob) {
	q.running.Add(1)
	q.startedN.Add(1)
	startedAt := time.Now()
	defer func() {
		q.running.Add(-1)
		q.noteDuration(time.Since(startedAt))
		q.space.broadcast() // có thể đã có chỗ trống cho người đang chờ
	}()

	attempts := job.maxAttempts
	if attempts <= 0 {
		attempts = q.maxAttempts
	}

	for attempt := 1; attempt <= attempts; attempt++ {
		if job.ctx.Err() != nil {
			q.cancelled.Add(1)
			return
		}
		runCtx := job.ctx
		cancel := func() {}
		if q.jobTimeout > 0 {
			runCtx, cancel = context.WithTimeout(job.ctx, q.jobTimeout)
		}
		err := q.runGuarded(runCtx, job)
		cancel()

		if err == nil {
			q.completed.Add(1)
			return
		}
		if job.ctx.Err() != nil {
			// Bị huỷ (tắt máy chủ hoặc Stop): thử lại chỉ làm chậm tắt máy.
			q.cancelled.Add(1)
			return
		}
		if attempt < attempts {
			q.retried.Add(1)
			if !q.sleepBackoff(job.ctx, attempt) {
				q.cancelled.Add(1)
				return
			}
			continue
		}
		q.failed.Add(1)
		q.logf("việc %q thất bại sau %d lần thử: %v", job.name, attempt, err)
	}
}

// runGuarded — gọi việc và biến panic thành lỗi để một việc hỏng không làm chết
// worker (và không làm sập tiến trình).
func (q *BoundedQueue) runGuarded(ctx context.Context, job *queueJob) (err error) {
	defer func() {
		if r := recover(); r != nil {
			q.panics.Add(1)
			q.logf("việc %q panic (đã chặn): %v", job.name, r)
			err = fmt.Errorf("việc %q panic: %v", job.name, r)
		}
	}()
	if job.run == nil {
		return errors.New("việc nền thiếu hàm xử lý")
	}
	return job.run(ctx)
}

// sleepBackoff — chờ trước khi thử lại. Trả false nếu ctx/hàng đợi bị huỷ trong
// lúc chờ (khi đó không thử lại nữa).
func (q *BoundedQueue) sleepBackoff(ctx context.Context, attempt int) bool {
	shift := attempt - 1
	if shift < 0 {
		shift = 0
	}
	if shift > queueMaxRetryShift {
		shift = queueMaxRetryShift
	}
	delay := q.retryBaseDelay << shift
	if delay > queueMaxRetryDelay {
		delay = queueMaxRetryDelay
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	case <-q.done:
		return false
	}
}

// Submit — gửi việc và trả về NGAY: còn chỗ thì nhận, hết chỗ thì *QueueError
// (queue_full). Muốn chờ một lúc mới từ chối thì dùng SubmitWithWait.
func (q *BoundedQueue) Submit(ctx context.Context, job Job) error {
	return q.submit(ctx, job, 0)
}

// SubmitWithWait — như Submit nhưng chờ tối đa maxWait cho có chỗ trống (đây là
// "chờ bao lâu" của W05: người gọi quyết định; không bao giờ chờ vô hạn). Hết thời
// hạn ⇒ queue_full; hàng đợi dừng ⇒ queue_stopped; ctx bị huỷ ⇒ queue_cancelled
// (kèm context.Canceled/DeadlineExceeded trong chuỗi lỗi).
func (q *BoundedQueue) SubmitWithWait(ctx context.Context, job Job, maxWait time.Duration) error {
	if maxWait <= 0 {
		return q.submit(ctx, job, 0)
	}
	return q.submit(ctx, job, maxWait)
}

func (q *BoundedQueue) submit(ctx context.Context, job Job, maxWait time.Duration) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if job.Run == nil {
		return &QueueError{Code: QueueCodeFull, Queue: q.name, Reason: "việc nền thiếu hàm xử lý"}
	}

	// KHÔNG chờ nếu người gọi không xin chờ: một lần thử duy nhất.
	if maxWait <= 0 {
		q.mu.RLock()
		_, err := q.tryEnqueueLocked(job)
		q.mu.RUnlock()
		if err == nil {
			return nil
		}
		return q.rejectionFor(err)
	}

	timer := time.NewTimer(maxWait)
	defer timer.Stop()
	// Nhịp thử lại khi đang chờ. Cần thiết vì tín hiệu "có chỗ" có thể xảy ra đúng
	// lúc worker vừa nhận một việc và chưa quay lại chờ nhận (thấy rõ nhất khi
	// MaxPending = 0): thử lại theo nhịp ngắn thì luôn hội tụ, không cần thêm
	// goroutine trung gian nào.
	poll := time.NewTicker(queueWaitPollInterval)
	defer poll.Stop()

	expired := false
	for {
		// Lấy kênh "có chỗ trống" TRƯỚC khi thử, để không bỏ lỡ tín hiệu xảy ra
		// giữa lúc thử và lúc bắt đầu chờ.
		spaceCh := q.space.wait()

		q.mu.RLock()
		_, err := q.tryEnqueueLocked(job)
		q.mu.RUnlock()
		if err == nil {
			return nil
		}
		if !errors.Is(err, ErrQueueFull) {
			return q.rejectionFor(err)
		}
		if expired {
			return q.reject(QueueCodeFull, "hàng đợi đầy và đã hết thời gian chờ chỗ trống")
		}

		select {
		case <-spaceCh:
		case <-poll.C:
		case <-timer.C:
			expired = true
		case <-ctx.Done():
			return q.rejectCancelled(ctx.Err())
		case <-q.done:
			return q.reject(QueueCodeStopped, "hàng đợi đã dừng, không nhận việc mới")
		}
	}
}

// tryEnqueueLocked — thử nhận việc khi ĐANG giữ RLock (Stop cần Lock nên không
// thể đóng hàng đợi xen giữa). Trả ErrQueueFull khi hết chỗ chờ.
func (q *BoundedQueue) tryEnqueueLocked(job Job) (*queueJob, error) {
	switch {
	case !q.started:
		return nil, errQueueInternalNotStarted
	case !q.accepting:
		return nil, errQueueInternalStopped
	case q.baseCtx != nil && q.baseCtx.Err() != nil:
		// Tiến trình đang tắt: không nhận thêm việc nữa.
		return nil, errQueueInternalStopped
	}
	work := &queueJob{
		name:        job.Name,
		run:         job.Run,
		maxAttempts: job.MaxAttempts,
		ctx:         q.baseCtx,
		enqueuedAt:  time.Now(),
	}
	if q.maxPending == 0 {
		return q.tryEnqueueNoSlotLocked(work)
	}
	select {
	case q.pending <- work:
		return work, nil
	default:
		return nil, ErrQueueFull
	}
}

// tryEnqueueNoSlotLocked — nhánh cấu hình "không cho việc nào chờ" (MaxPending = 0):
// chỉ nhận khi có worker rảnh NGAY. Vẫn cho một ân hạn cực ngắn để worker kịp vào
// vòng nhận; quá ân hạn thì từ chối. Đổi lại: mỗi lần từ chối tốn thêm đúng bằng
// ân hạn (hằng số, không bao giờ chờ vô hạn). Lưu ý hàm này chạy khi đang giữ RLock
// nên Stop (cần Lock) có thể bị giữ chậm nhiều nhất bằng ân hạn này.
func (q *BoundedQueue) tryEnqueueNoSlotLocked(work *queueJob) (*queueJob, error) {
	timer := time.NewTimer(queueNoSlotGrace)
	defer timer.Stop()
	select {
	case q.pending <- work:
		return work, nil
	case <-timer.C:
		return nil, ErrQueueFull
	case <-q.done:
		return nil, errQueueInternalStopped
	}
}

// Stop — tắt hàng đợi gọn gàng, theo 3 bước: (1) không nhận việc mới, (2) huỷ ctx
// của các việc đang chạy và bỏ các việc đang chờ, (3) chờ worker thoát trong thời
// hạn của ctx truyền vào. Hết thời hạn trước khi worker thoát (có việc không tôn
// trọng ctx) thì trả ErrQueueShutdownTimeout — KHÔNG treo vô hạn. Gọi lại nhiều
// lần không gây panic.
func (q *BoundedQueue) Stop(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	q.mu.Lock()
	if !q.started {
		q.mu.Unlock()
		return nil
	}
	alreadyStopped := !q.accepting
	q.accepting = false
	if !alreadyStopped {
		close(q.done)
	}
	cancel := q.cancelBase
	q.mu.Unlock()

	// Huỷ ctx vòng đời: việc đang chạy biết mà dừng, việc đang chờ không chạy nữa.
	if cancel != nil {
		cancel()
	}
	q.space.broadcast() // đánh thức người đang chờ chỗ

	finished := make(chan struct{})
	go func() {
		q.wg.Wait()
		q.schedWG.Wait()
		close(finished)
	}()

	var stopErr error
	select {
	case <-finished:
	case <-ctx.Done():
		stopErr = fmt.Errorf("%w: %v", ErrQueueShutdownTimeout, ctx.Err())
	}

	// Đếm số việc còn nằm trong hàng chờ là đã huỷ (không chạy nữa) để số liệu
	// khớp: Started = Completed + Failed + Cancelled.
	drained := 0
drainLoop:
	for {
		select {
		case <-q.pending:
			drained++
		default:
			break drainLoop
		}
	}
	q.cancelled.Add(int64(drained))

	if stopErr != nil {
		q.logf("tắt hàng đợi CHƯA gọn: %v (còn việc đang chạy không tôn trọng ctx)", stopErr)
		return stopErr
	}
	q.logf("đã tắt gọn (%d việc đang chờ được huỷ)", drained)
	return nil
}

// ScheduleEvery — gửi lại một việc theo chu kỳ QUA hàng đợi (không tự mở goroutine
// vô hạn cho mỗi chu kỳ). Nếu hàng đợi đầy thì lần gửi đó bị bỏ và ghi log, chu kỳ
// sau thử lại — việc định kỳ không thể tự làm ngập hệ thống. Vòng lặp sống theo ctx
// và theo vòng đời hàng đợi, nên Stop không để lại goroutine mồ côi.
func (q *BoundedQueue) ScheduleEvery(ctx context.Context, name string, interval time.Duration, run func(context.Context) error, runImmediately bool, wait time.Duration) {
	if ctx == nil {
		ctx = context.Background()
	}
	if interval <= 0 {
		interval = time.Hour
	}
	q.schedWG.Add(1)
	go func() {
		defer q.schedWG.Done()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		submit := func() {
			if err := q.SubmitWithWait(ctx, Job{Name: name, Run: run}, wait); err != nil {
				q.logf("không gửi được việc định kỳ %q: %v", name, err)
			}
		}
		if runImmediately {
			submit()
		}
		for {
			select {
			case <-ctx.Done():
				return
			case <-q.done:
				return
			case <-ticker.C:
				submit()
			}
		}
	}()
}

// Stats — ảnh chụp số liệu hiện tại (để đưa vào /api/metrics hoặc log).
func (q *BoundedQueue) Stats() QueueStats {
	q.mu.RLock()
	accepting := q.accepting
	q.mu.RUnlock()
	return QueueStats{
		Name:            q.name,
		MaxConcurrency:  q.maxConcurrency,
		MaxPending:      q.maxPending,
		Running:         int(q.running.Load()),
		Pending:         len(q.pending),
		Accepting:       accepting,
		Started:         q.startedN.Load(),
		Completed:       q.completed.Load(),
		Failed:          q.failed.Load(),
		Retried:         q.retried.Load(),
		Cancelled:       q.cancelled.Load(),
		RejectedFull:    q.rejectedF.Load(),
		RejectedStopped: q.rejectedS.Load(),
		RejectedCancel:  q.rejectedC.Load(),
		Panics:          q.panics.Load(),
		AvgDurationMS:   time.Duration(q.avgDur.Load()).Milliseconds(),
	}
}

// LogStats — một dòng số liệu cho vận hành (không có nội dung người dùng).
func (q *BoundedQueue) LogStats() {
	s := q.Stats()
	q.logf("chạy %d/%d, chờ %d/%d, xong %d, thất bại %d, thử lại %d, huỷ %d, từ chối %d (đầy %d / dừng %d / huỷ %d), panic %d, tb %dms",
		s.Running, s.MaxConcurrency, s.Pending, s.MaxPending,
		s.Completed, s.Failed, s.Retried, s.Cancelled,
		s.RejectedFull+s.RejectedStopped+s.RejectedCancel,
		s.RejectedFull, s.RejectedStopped, s.RejectedCancel, s.Panics, s.AvgDurationMS)
}

// rejectionFor — đổi lỗi nội bộ thành *QueueError có mã máy đọc được.
func (q *BoundedQueue) rejectionFor(err error) error {
	switch {
	case errors.Is(err, errQueueInternalNotStarted):
		return q.reject(QueueCodeNotStarted, "hàng đợi chưa được Start")
	case errors.Is(err, errQueueInternalStopped):
		return q.reject(QueueCodeStopped, "hàng đợi đã dừng hoặc tiến trình đang tắt")
	default:
		return q.reject(QueueCodeFull, "hàng đợi đầy: đã hết chỗ chờ")
	}
}

// reject — dựng lỗi từ chối kèm số liệu tải hiện tại, đồng thời đếm theo mã.
func (q *BoundedQueue) reject(code, reason string) error {
	err := &QueueError{
		Code:       code,
		Queue:      q.name,
		Reason:     reason,
		Running:    int(q.running.Load()),
		Pending:    len(q.pending),
		MaxRunning: q.maxConcurrency,
		MaxPending: q.maxPending,
		retryAfter: q.retryAfterHint(),
	}
	switch code {
	case QueueCodeFull:
		q.rejectedF.Add(1)
	case QueueCodeCancelled:
		q.rejectedC.Add(1)
	default:
		q.rejectedS.Add(1)
	}
	return err
}

// rejectCancelled — ca ctx bị huỷ; giữ nguyên context.Canceled trong chuỗi lỗi.
func (q *BoundedQueue) rejectCancelled(cause error) error {
	err := q.reject(QueueCodeCancelled, "người gửi đã huỷ trước khi có chỗ trống")
	err.(*QueueError).cause = cause
	return err
}

// retryAfterHint — ước lượng THÔ thời gian nên chờ trước khi gửi lại, tính từ thời
// lượng trung bình của một việc và số việc đang chờ/đang chạy. Chỉ là gợi ý cho
// Retry-After, không phải cam kết.
func (q *BoundedQueue) retryAfterHint() time.Duration {
	avg := time.Duration(q.avgDur.Load())
	if avg <= 0 {
		return 0
	}
	slots := q.running.Load()
	if slots <= 0 {
		slots = 1
	}
	batches := int64(len(q.pending))/slots + 1
	hint := avg * time.Duration(batches)
	if hint > queueMaxRetryHint {
		hint = queueMaxRetryHint
	}
	return hint
}

// noteDuration — cập nhật EWMA thời lượng một việc (dùng cho Retry-After).
func (q *BoundedQueue) noteDuration(d time.Duration) {
	if d <= 0 {
		return
	}
	prev := q.avgDur.Load()
	if prev <= 0 {
		q.avgDur.Store(int64(d))
		return
	}
	q.avgDur.Store((prev*3 + int64(d)) / 4)
}

func (q *BoundedQueue) logf(format string, args ...any) {
	line := fmt.Sprintf(format, args...)
	if q.logger != nil {
		q.logger(line)
		return
	}
	log.Printf("[queue:%s] %s", q.name, line)
}
