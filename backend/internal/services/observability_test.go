package services

import (
	"strings"
	"testing"
	"time"
)

// W05 (phần còn lại) — số liệu vận hành: nhóm nhãn để không nổ chuỗi, và KHÔNG để lọt
// nội dung người dùng vào nhãn.

func TestRouteTemplate_CollapsesIDsToAvoidLabelExplosion(t *testing.T) {
	cases := map[string]string{
		"/api/meetings/213":                                  "/api/meetings/:id",
		"/api/meetings/213/summary":                          "/api/meetings/:id/summary",
		"/api/folders/7/shares/12":                           "/api/folders/:id/shares/:id",
		"/api/files/9999/stream":                             "/api/files/:id/stream",
		"/health":                                            "/health",
		"/api/meetings/bulk-delete":                          "/api/meetings/bulk-delete",
		"/api/meetings/550e8400-e29b-41d4-a716-446655440000": "/api/meetings/:id",
	}
	for input, want := range cases {
		if got := RouteTemplate(input); got != want {
			t.Fatalf("RouteTemplate(%q) = %q, mong đợi %q", input, got, want)
		}
	}
}

func TestStatusClass_GroupsCodes(t *testing.T) {
	for status, want := range map[int]string{200: "2xx", 204: "2xx", 302: "3xx", 404: "4xx", 429: "4xx", 500: "5xx", 503: "5xx"} {
		if got := StatusClass(status); got != want {
			t.Fatalf("StatusClass(%d) = %q, mong đợi %q", status, got, want)
		}
	}
}

func TestMetrics_CountersAndNoUserContentInLabels(t *testing.T) {
	ResetMetricsForTest()
	t.Cleanup(ResetMetricsForTest)

	RecordRequest("/api/meetings/213", 200)
	RecordRequest("/api/meetings/214", 200)
	RecordRequest("/api/meetings/213", 404)
	RecordRequest("/api/login", 429)
	RecordRateLimited("login")
	RecordAIJob("ok")
	RecordAIJob("error")
	RecordRecordingSessionMetrics(true)
	RecordRecordingSessionMetrics(false)

	countingLimiter := NewRateLimiter(5, time.Minute)
	countingLimiter.Allow("someone") // một khoá đang theo dõi, để kiểm số liệu limiter
	snapshot := MetricsSnapshotNow(map[string]*RateLimiter{"login": countingLimiter})
	if snapshot.RequestsTotal != 4 {
		t.Fatalf("tổng request sai: %+v", snapshot.RequestsTotal)
	}
	if snapshot.RequestsByStatusClass["2xx"] != 2 || snapshot.RequestsByStatusClass["4xx"] != 2 {
		t.Fatalf("nhóm trạng thái sai: %+v", snapshot.RequestsByStatusClass)
	}
	if snapshot.RateLimitedByScope["login"] != 1 || snapshot.RateLimitedTotal != 1 {
		t.Fatalf("đếm bị chặn sai: %+v", snapshot.RateLimitedByScope)
	}
	if snapshot.AIJobsByOutcome["ok"] != 1 || snapshot.AIJobsByOutcome["error"] != 1 {
		t.Fatalf("đếm tác vụ AI sai: %+v", snapshot.AIJobsByOutcome)
	}
	if snapshot.RecordingSessions != 2 || snapshot.RecordingSessionsBad != 1 {
		t.Fatalf("đếm phiên thu âm sai: %d/%d", snapshot.RecordingSessions, snapshot.RecordingSessionsBad)
	}
	if snapshot.RateLimiterTrackedKeys["login"] != 1 {
		t.Fatalf("số khoá của bộ giới hạn sai: %+v", snapshot.RateLimiterTrackedKeys)
	}

	// Nhãn KHÔNG được chứa số bản ghi (nếu không số chuỗi sẽ nở theo dữ liệu).
	for route := range snapshot.RequestsByRouteClass {
		if strings.HasSuffix(route, "/213") || strings.HasSuffix(route, "/214") {
			t.Fatalf("nhãn còn chứa ID cụ thể: %q", route)
		}
	}
	// Hai cuộc họp khác nhau phải gộp về cùng một nhãn.
	if _, exists := snapshot.RequestsByRouteClass["/api/meetings/:id"]; !exists {
		t.Fatalf("phải gộp về mẫu đường dẫn: %+v", snapshot.RequestsByRouteClass)
	}
	if snapshot.RequestsByRouteClass["/api/meetings/:id"] != 3 {
		t.Fatalf("nhãn gộp phải đếm đủ 3 lần, nhận %d", snapshot.RequestsByRouteClass["/api/meetings/:id"])
	}
	if top := TopRoutes(1); len(top) != 1 || top[0] != "/api/meetings/:id" {
		t.Fatalf("đường dẫn đông nhất sai: %+v", top)
	}
}
