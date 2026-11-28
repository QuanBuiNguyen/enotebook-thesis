package services

import (
	"regexp"
	"sort"
	"sync"
	"time"
)

// W05 (phần còn lại) — bộ đếm quan sát vận hành.
//
// Nguyên tắc: KHÔNG dùng nhãn chứa nội dung người dùng (không transcript, không
// username, không tiêu đề cuộc họp) — vì nhãn như vậy vừa rò dữ liệu vào nơi theo dõi,
// vừa làm số chuỗi nhãn nổ theo dữ liệu. Vì thế đường dẫn được GOM về dạng mẫu
// (`/api/meetings/213` → `/api/meetings/:id`) trước khi đếm.

var idLikeSegment = regexp.MustCompile(`^\d+$`)

// RouteTemplate — gom đoạn số (và GUID) trong đường dẫn thành ký hiệu, để số chuỗi
// đếm không tăng theo số bản ghi.
func RouteTemplate(path string) string {
	if path == "" {
		return "/"
	}
	segments := splitPath(path)
	for i, segment := range segments {
		if idLikeSegment.MatchString(segment) || looksLikeGUID(segment) {
			segments[i] = ":id"
		}
	}
	return "/" + joinPath(segments)
}

func splitPath(path string) []string {
	out := []string{}
	current := ""
	for _, r := range path {
		if r == '/' {
			if current != "" {
				out = append(out, current)
				current = ""
			}
			continue
		}
		current += string(r)
	}
	if current != "" {
		out = append(out, current)
	}
	return out
}

func joinPath(segments []string) string {
	out := ""
	for i, segment := range segments {
		if i > 0 {
			out += "/"
		}
		out += segment
	}
	return out
}

func looksLikeGUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, r := range s {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if r != '-' {
				return false
			}
			continue
		}
		isHex := (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')
		if !isHex {
			return false
		}
	}
	return true
}

// MetricsSnapshot — số liệu xuất ra API. Chỉ số đếm, không có nhãn nội dung.
type MetricsSnapshot struct {
	// Queue — số liệu hàng đợi tác vụ nền có trần (W05): đang chạy/đang chờ và số
	// việc đã bị từ chối. Nil khi chưa nối hàng đợi.
	Queue                  *QueueStats                 `json:"queue,omitempty"`
	UptimeSeconds          int64                       `json:"uptime_seconds"`
	RequestsTotal          int64                       `json:"requests_total"`
	RequestsByStatusClass  map[string]int64            `json:"requests_by_status_class"`
	RequestsByRouteClass   map[string]int64            `json:"requests_by_route_class"`
	RequestsByClassStatus  map[string]map[string]int64 `json:"requests_by_class_status"`
	RateLimitedTotal       int64                       `json:"rate_limited_total"`
	RateLimitedByScope     map[string]int64            `json:"rate_limited_by_scope"`
	AIJobsTotal            int64                       `json:"ai_jobs_total"`
	AIJobsByOutcome        map[string]int64            `json:"ai_jobs_by_outcome"`
	RecordingSessions      int64                       `json:"recording_sessions_total"`
	RecordingSessionsBad   int64                       `json:"recording_sessions_with_problems"`
	RateLimiterTrackedKeys map[string]int              `json:"rate_limiter_tracked_keys"`
	RateLimiterDroppedKeys map[string]int              `json:"rate_limiter_dropped_keys"`
}

var metricsState = struct {
	mu           sync.Mutex
	startedAt    time.Time
	byStatus     map[string]int64
	byRoute      map[string]int64
	byRouteState map[string]map[string]int64
	rateLimited  map[string]int64
	aiJobs       map[string]int64
	recSessions  int64
	recBad       int64
}{startedAt: time.Now()}

func initMetrics() {
	metricsState.mu.Lock()
	defer metricsState.mu.Unlock()
	if metricsState.byStatus == nil {
		metricsState.byStatus = map[string]int64{}
		metricsState.byRoute = map[string]int64{}
		metricsState.byRouteState = map[string]map[string]int64{}
		metricsState.rateLimited = map[string]int64{}
		metricsState.aiJobs = map[string]int64{}
	}
}

// StatusClass — nhóm mã trạng thái, tránh nổ nhãn theo từng mã.
func StatusClass(status int) string {
	switch {
	case status >= 500:
		return "5xx"
	case status >= 400:
		return "4xx"
	case status >= 300:
		return "3xx"
	case status >= 200:
		return "2xx"
	default:
		return "1xx"
	}
}

// RecordRequest — ghi nhận một request đã hoàn tất.
func RecordRequest(path string, status int) {
	initMetrics()
	route := RouteTemplate(path)
	class := StatusClass(status)

	metricsState.mu.Lock()
	defer metricsState.mu.Unlock()
	metricsState.byStatus[class]++
	metricsState.byRoute[route]++
	if metricsState.byRouteState[route] == nil {
		metricsState.byRouteState[route] = map[string]int64{}
	}
	metricsState.byRouteState[route][class]++
}

// RecordRateLimited — một lần bị chặn vì vượt giới hạn, theo phạm vi (login/upload/ai).
func RecordRateLimited(scope string) {
	initMetrics()
	metricsState.mu.Lock()
	defer metricsState.mu.Unlock()
	metricsState.rateLimited[scope]++
}

// RecordAIJob — kết quả một tác vụ AI ("ok", "error", "rate_limited", "refused").
// KHÔNG kèm nội dung prompt/transcript.
func RecordAIJob(outcome string) {
	initMetrics()
	metricsState.mu.Lock()
	defer metricsState.mu.Unlock()
	metricsState.aiJobs[outcome]++
}

// RecordRecordingSessionMetrics — phiên thu âm kết thúc (đã có/lỗi số liệu).
func RecordRecordingSessionMetrics(hadProblems bool) {
	initMetrics()
	metricsState.mu.Lock()
	defer metricsState.mu.Unlock()
	metricsState.recSessions++
	if hadProblems {
		metricsState.recBad++
	}
}

// MetricsSnapshotWithQueue — như MetricsSnapshotNow nhưng kèm số liệu hàng đợi nền.
// Tách thành hàm riêng để không phá chữ ký đang dùng (MetricsSnapshotNow giữ nguyên).
func MetricsSnapshotWithQueue(limiters map[string]*RateLimiter, queue *BoundedQueue) MetricsSnapshot {
	snapshot := MetricsSnapshotNow(limiters)
	if queue != nil {
		stats := queue.Stats()
		snapshot.Queue = &stats
	}
	return snapshot
}

// MetricsSnapshotNow — ảnh chụp số liệu hiện tại.
func MetricsSnapshotNow(limiters map[string]*RateLimiter) MetricsSnapshot {
	initMetrics()
	snapshot := MetricsSnapshot{
		RequestsByStatusClass:  map[string]int64{},
		RequestsByRouteClass:   map[string]int64{},
		RequestsByClassStatus:  map[string]map[string]int64{},
		RateLimitedByScope:     map[string]int64{},
		AIJobsByOutcome:        map[string]int64{},
		RateLimiterTrackedKeys: map[string]int{},
		RateLimiterDroppedKeys: map[string]int{},
	}

	metricsState.mu.Lock()
	snapshot.UptimeSeconds = int64(time.Since(metricsState.startedAt).Seconds())
	for class, count := range metricsState.byStatus {
		snapshot.RequestsByStatusClass[class] = count
		snapshot.RequestsTotal += count
	}
	for route, count := range metricsState.byRoute {
		snapshot.RequestsByRouteClass[route] = count
	}
	for route, classes := range metricsState.byRouteState {
		copied := map[string]int64{}
		for class, count := range classes {
			copied[class] = count
		}
		snapshot.RequestsByClassStatus[route] = copied
	}
	for scope, count := range metricsState.rateLimited {
		snapshot.RateLimitedByScope[scope] = count
		snapshot.RateLimitedTotal += count
	}
	for outcome, count := range metricsState.aiJobs {
		snapshot.AIJobsByOutcome[outcome] = count
		snapshot.AIJobsTotal += count
	}
	snapshot.RecordingSessions = metricsState.recSessions
	snapshot.RecordingSessionsBad = metricsState.recBad
	metricsState.mu.Unlock()

	for name, limiter := range limiters {
		snapshot.RateLimiterTrackedKeys[name] = limiter.TrackedKeys()
		snapshot.RateLimiterDroppedKeys[name] = limiter.DroppedKeys()
	}
	return snapshot
}

// TopRoutes — vài đường dẫn đông nhất (đã gom mẫu), để đọc nhanh khi vận hành.
func TopRoutes(limit int) []string {
	initMetrics()
	metricsState.mu.Lock()
	defer metricsState.mu.Unlock()
	keys := make([]string, 0, len(metricsState.byRoute))
	for route := range metricsState.byRoute {
		keys = append(keys, route)
	}
	sort.Slice(keys, func(i, j int) bool { return metricsState.byRoute[keys[i]] > metricsState.byRoute[keys[j]] })
	if limit > 0 && len(keys) > limit {
		keys = keys[:limit]
	}
	return keys
}

// ResetMetricsForTest — chỉ dùng trong test.
func ResetMetricsForTest() {
	metricsState.mu.Lock()
	defer metricsState.mu.Unlock()
	metricsState.startedAt = time.Now()
	metricsState.byStatus = map[string]int64{}
	metricsState.byRoute = map[string]int64{}
	metricsState.byRouteState = map[string]map[string]int64{}
	metricsState.rateLimited = map[string]int64{}
	metricsState.aiJobs = map[string]int64{}
	metricsState.recSessions = 0
	metricsState.recBad = 0
}
