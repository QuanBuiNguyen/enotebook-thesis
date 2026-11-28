package services

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

// W05 (phần còn lại) — giới hạn tần suất: chặn đúng lúc, mở lại đúng lúc, không phình
// bộ nhớ khi bị flood bằng khoá rác.

func TestRateLimiter_AllowsUpToMaxThenBlocksWithRetryAfter(t *testing.T) {
	limiter := NewRateLimiter(3, time.Minute)
	for i := 0; i < 3; i++ {
		if ok, _ := limiter.Allow("ip-1"); !ok {
			t.Fatalf("lần %d phải được phép", i+1)
		}
	}
	ok, retry := limiter.Allow("ip-1")
	if ok {
		t.Fatal("lần thứ 4 phải bị chặn")
	}
	if retry <= 0 || retry > time.Minute {
		t.Fatalf("Retry-After phải trong khoảng (0, 1 phút], nhận %v", retry)
	}
	// Người khác không bị ảnh hưởng.
	if ok, _ := limiter.Allow("ip-2"); !ok {
		t.Fatal("khoá khác phải được phép")
	}
	if limiter.TrackedKeys() != 2 {
		t.Fatalf("phải theo dõi 2 khoá, nhận %d", limiter.TrackedKeys())
	}
}

func TestRateLimiter_WindowSlidesAndResetUnblocks(t *testing.T) {
	limiter := NewRateLimiter(2, 80*time.Millisecond)
	limiter.Allow("u1")
	limiter.Allow("u1")
	if ok, _ := limiter.Allow("u1"); ok {
		t.Fatal("đã đủ 2 lần thì phải chặn")
	}
	time.Sleep(120 * time.Millisecond)
	if ok, _ := limiter.Allow("u1"); !ok {
		t.Fatal("hết cửa sổ thì phải cho qua lại")
	}

	// Đăng nhập thành công xoá lịch sử: người dùng thật không bị chặn vì gõ sai trước đó.
	limiter2 := NewRateLimiter(2, time.Minute)
	limiter2.Allow("u2")
	limiter2.Allow("u2")
	if ok, _ := limiter2.Allow("u2"); ok {
		t.Fatal("phải chặn trước khi reset")
	}
	limiter2.ResetKey("u2")
	if ok, _ := limiter2.Allow("u2"); !ok {
		t.Fatal("sau khi reset phải cho qua lại")
	}
}

func TestRateLimiter_DisabledNeverBlocks(t *testing.T) {
	limiter := NewRateLimiter(0, time.Minute)
	if limiter.Enabled() {
		t.Fatal("max=0 nghĩa là TẮT")
	}
	for i := 0; i < 100; i++ {
		if ok, _ := limiter.Allow("ip"); !ok {
			t.Fatal("đã tắt thì không bao giờ chặn")
		}
	}
	var nilLimiter *RateLimiter
	if nilLimiter.Enabled() {
		t.Fatal("limiter nil phải coi là tắt")
	}
	if ok, _ := nilLimiter.Allow("ip"); !ok {
		t.Fatal("limiter nil phải cho qua")
	}
}

func TestRateLimiter_BoundedMemoryUnderFloodOfKeys(t *testing.T) {
	limiter := NewRateLimiter(100, time.Minute)
	for i := 0; i < rateLimiterMaxKeys+500; i++ {
		limiter.Allow(fmt.Sprintf("ip-%d", i))
	}
	if limiter.TrackedKeys() > rateLimiterMaxKeys {
		t.Fatalf("số khoá phải bị chặn trần %d, nhận %d", rateLimiterMaxKeys, limiter.TrackedKeys())
	}
	if limiter.DroppedKeys() == 0 {
		t.Fatal("phải đếm được là đã bỏ khoá cũ vì chạm trần")
	}
}

func TestRateLimiter_ConcurrentCallsNeverExceedMax(t *testing.T) {
	limiter := NewRateLimiter(10, time.Minute)
	var mu sync.Mutex
	allowed := 0
	var wg sync.WaitGroup
	for worker := 0; worker < 20; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 5; i++ {
				if ok, _ := limiter.Allow("shared"); ok {
					mu.Lock()
					allowed++
					mu.Unlock()
				}
			}
		}()
	}
	wg.Wait()
	if allowed > 10 {
		t.Fatalf("song song cũng không được vượt %d, nhận %d", 10, allowed)
	}
	if allowed != 10 {
		t.Fatalf("phải dùng hết 10 lượt cho phép, nhận %d", allowed)
	}
}
