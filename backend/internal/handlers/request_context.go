package handlers

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"cohere-stt-backend/internal/services"

	"github.com/gofiber/fiber/v2"
)

// W05 (phần còn lại) — mã tương quan (correlation id), số liệu vận hành và giới hạn
// tần suất. Log giữ ĐÚNG một dòng cho mỗi request (như trước) nhưng có thêm mã tương
// quan và đã được che bí mật, nên không làm log ồn hơn.

const requestIDLocal = "request_id"

// RequestContext — gán mã tương quan, đếm số liệu, và ghi log một dòng đã che bí mật.
//
// Mã lấy từ `X-Request-ID` nếu client/proxy đã có (để nối được log giữa các tầng),
// nếu không thì sinh mới; luôn trả lại trong header để người dùng/nginx đối chiếu.
func RequestContext(logRequests bool) fiber.Handler {
	return func(c *fiber.Ctx) error {
		requestID := strings.TrimSpace(c.Get("X-Request-ID"))
		if requestID == "" || len(requestID) > 64 {
			requestID = newRequestID()
		}
		c.Locals(requestIDLocal, requestID)
		c.Set("X-Request-ID", requestID)

		start := time.Now()
		err := c.Next()
		status := c.Response().StatusCode()
		duration := time.Since(start)

		services.RecordRequest(c.Path(), status)
		if logRequests {
			// Che bí mật trước khi ghi: URL có thể mang `?token=...` (WebSocket).
			safeURL := services.RedactSecrets(c.OriginalURL())
			// Mức theo mã trạng thái để lọc được bằng máy: 5xx = error (có việc phải
			// xem), 4xx = warn (người dùng gọi sai/chưa đăng nhập), còn lại = info.
			level := slog.LevelInfo
			switch {
			case status >= 500:
				level = slog.LevelError
			case status >= 400:
				level = slog.LevelWarn
			}
			// Đây là dòng DUY NHẤT có mã tương quan cho mỗi request: log trong handler
			// vẫn không mang mã (chúng gọi `log.Printf` không có ctx) — xem
			// docs/structured-logging-2026-10-31.md mục "còn nợ".
			slog.Log(context.Background(), level, "request",
				"request_id", requestID,
				"method", c.Method(),
				"path", c.Path(),
				"url", safeURL,
				"status", status,
				"ms", float64(duration.Microseconds())/1000.0,
			)
		}
		return err
	}
}

// RequestIDFrom — mã tương quan của request hiện tại (rỗng nếu middleware chưa chạy).
func RequestIDFrom(c *fiber.Ctx) string {
	if value, ok := c.Locals(requestIDLocal).(string); ok {
		return value
	}
	return ""
}

func newRequestID() string {
	buf := make([]byte, 6)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return fmt.Sprintf("%d-%s", time.Now().Unix()%100000, hex.EncodeToString(buf))
}

// ── Giới hạn tần suất ─────────────────────────────────────────────────────────

// RateLimited — chặn theo khoá (IP hoặc người dùng). Vượt giới hạn trả 429 kèm
// `Retry-After`; với tác vụ AI còn ghi lại kết quả để đếm.
//
// isAIJob: sau khi chạy xong, ghi nhận kết quả ("ok"/"error"/"rejected") — không kèm
// nội dung, chỉ số đếm.
func RateLimited(limiter *services.RateLimiter, scope string, keyFn func(*fiber.Ctx) string, isAIJob bool) fiber.Handler {
	return func(c *fiber.Ctx) error {
		if limiter == nil || !limiter.Enabled() {
			return c.Next()
		}
		key := keyFn(c)
		allowed, retryAfter := limiter.Allow(key)
		if !allowed {
			services.RecordRateLimited(scope)
			seconds := int(retryAfter.Seconds()) + 1
			c.Set("Retry-After", strconv.Itoa(seconds))
			return c.Status(fiber.StatusTooManyRequests).JSON(fiber.Map{
				"error":       "quá nhiều yêu cầu, vui lòng thử lại sau",
				"scope":       scope,
				"retry_after": seconds,
			})
		}

		err := c.Next()
		if isAIJob {
			switch status := c.Response().StatusCode(); {
			case status >= 500:
				services.RecordAIJob("error")
			case status >= 400:
				services.RecordAIJob("rejected")
			default:
				services.RecordAIJob("ok")
			}
		}
		return err
	}
}

// LoginKey — khoá theo TÊN ĐĂNG NHẬP đang bị thử (lấy từ body), không kèm IP.
//
// Vì sao không dùng IP: sau nginx, `c.IP()` là IP của nginx (hoặc theo header do client
// khai — giả được). Tên đăng nhập nằm trong thân request nên KHÔNG giả được, và đây
// đúng là thứ cần bảo vệ (chống dò mật khẩu cho một tài khoản). Lớp theo IP thật ở
// tầng kết nối dùng `SocketIPKey`.
//
// Không bao giờ dùng mật khẩu làm khoá và không ghi lại nội dung body.
func LoginKey(c *fiber.Ctx) string {
	var probe struct {
		Username string `json:"username" form:"username"`
	}
	if err := json.Unmarshal(c.Body(), &probe); err == nil {
		if username := strings.ToLower(strings.TrimSpace(probe.Username)); username != "" {
			return "login:" + username
		}
	}
	return "login:-"
}

// SocketIPKey — IP của kết nối thật (không lấy từ header nên không giả được).
// Dùng làm lớp giới hạn thứ hai cho đăng nhập.
func SocketIPKey(c *fiber.Ctx) string {
	addr := c.Context().RemoteAddr()
	if addr == nil {
		return "ip:-"
	}
	host := addr.String()
	if idx := strings.LastIndex(host, ":"); idx > 0 {
		host = host[:idx]
	}
	host = strings.Trim(host, "[]")
	if host == "" {
		host = "-"
	}
	return "ip:" + host
}

// AuthenticatedKey — khoá theo người dùng đã đăng nhập; chưa đăng nhập thì theo IP.
func AuthenticatedKey(c *fiber.Ctx) string {
	if userID := currentUserID(c); userID > 0 {
		return fmt.Sprintf("u%d", userID)
	}
	return "ip:" + c.IP()
}

// OrgKey — khoá theo người dùng + tổ chức (yêu cầu "theo user/org").
func OrgKey(c *fiber.Ctx) string {
	return fmt.Sprintf("%s|o%d", AuthenticatedKey(c), currentOrgID(c))
}

// ResetLimitOnSuccess — đăng nhập THÀNH CÔNG thì xoá lịch sử đếm của khoá để người
// dùng thật không bị chặn vì vài lần gõ sai trước đó. Thất bại vẫn tính vào giới hạn
// (đây là điểm chống dò mật khẩu).
func ResetLimitOnSuccess(limiter *services.RateLimiter, keyFn func(*fiber.Ctx) string) fiber.Handler {
	return func(c *fiber.Ctx) error {
		err := c.Next()
		if limiter != nil && limiter.Enabled() && c.Response().StatusCode() < 300 {
			limiter.ResetKey(keyFn(c))
		}
		return err
	}
}
