package services

import (
	"sync"
	"time"
)

// W05 (phần còn lại) — giới hạn theo cửa sổ trượt, khoá theo IP / người dùng / tổ
// chức (OPS-01). Tự viết thay vì dùng limiter mặc định vì cần:
//   - khoá theo NGƯỜI DÙNG cho upload và tác vụ AI (không chỉ theo IP, vì nhiều
//     người cùng một văn phòng dùng chung IP);
//   - biết còn bao lâu mới được thử lại (Retry-After);
//   - số khoá có trần, để flood bằng khoá rác không làm phình bộ nhớ (không OOM).

const (
	// rateLimiterMaxKeys — trần số khoá đang theo dõi cho mỗi bộ giới hạn.
	rateLimiterMaxKeys = 20000
)

type RateLimiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	hits   map[string][]time.Time
	// droppedKeys đếm số lần phải bỏ khoá cũ vì chạm trần (để nhìn thấy được).
	droppedKeys int
}

// NewRateLimiter — max = số lần cho phép trong `window`. max <= 0 nghĩa là KHÔNG giới hạn.
func NewRateLimiter(max int, window time.Duration) *RateLimiter {
	if window <= 0 {
		window = time.Minute
	}
	return &RateLimiter{max: max, window: window, hits: map[string][]time.Time{}}
}

// Enabled — bộ giới hạn có thực sự chặn hay không (max <= 0 = tắt, dùng khi rollback).
func (l *RateLimiter) Enabled() bool {
	return l != nil && l.max > 0
}

func (l *RateLimiter) Limit() int { return l.max }

func (l *RateLimiter) Window() time.Duration { return l.window }

// Allow — true nếu lần gọi này được phép. Nếu bị chặn, trả về thời gian cần chờ.
func (l *RateLimiter) Allow(key string) (bool, time.Duration) {
	if !l.Enabled() {
		return true, 0
	}
	if key == "" {
		key = "unknown"
	}

	now := time.Now()
	cutoff := now.Add(-l.window)

	l.mu.Lock()
	defer l.mu.Unlock()

	kept := l.hits[key][:0]
	for _, at := range l.hits[key] {
		if at.After(cutoff) {
			kept = append(kept, at)
		}
	}
	if len(kept) == 0 {
		delete(l.hits, key)
	} else {
		l.hits[key] = kept
	}

	if len(kept) >= l.max {
		retry := kept[0].Add(l.window).Sub(now)
		if retry < 0 {
			retry = 0
		}
		return false, retry
	}

	if _, exists := l.hits[key]; !exists && len(l.hits) >= rateLimiterMaxKeys {
		l.evictOneLocked(cutoff)
	}
	l.hits[key] = append(l.hits[key], now)
	return true, 0
}

// evictOneLocked — bỏ một khoá cũ nhất khi chạm trần (không để bộ nhớ phình theo flood).
func (l *RateLimiter) evictOneLocked(cutoff time.Time) {
	var oldestKey string
	var oldest time.Time
	for key, stamps := range l.hits {
		if len(stamps) == 0 {
			delete(l.hits, key)
			continue
		}
		if oldestKey == "" || stamps[0].Before(oldest) {
			oldestKey, oldest = key, stamps[0]
		}
	}
	if oldestKey != "" {
		delete(l.hits, oldestKey)
		l.droppedKeys++
	}
	_ = cutoff
}

// ResetKey — xoá lịch sử của một khoá (dùng khi đăng nhập thành công).
func (l *RateLimiter) ResetKey(key string) {
	if l == nil {
		return
	}
	l.mu.Lock()
	delete(l.hits, key)
	l.mu.Unlock()
}

// TrackedKeys — số khoá đang theo dõi (để đưa vào metrics, không lộ nội dung khoá).
func (l *RateLimiter) TrackedKeys() int {
	if l == nil {
		return 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.hits)
}

// DroppedKeys — số khoá bị bỏ vì chạm trần.
func (l *RateLimiter) DroppedKeys() int {
	if l == nil {
		return 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.droppedKeys
}
