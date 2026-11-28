package handlers

import (
	"cohere-stt-backend/internal/services"

	"github.com/gofiber/fiber/v2"
)

// W05 (phần còn lại) — endpoint số liệu vận hành.
//
// Chỉ số đếm, KHÔNG có nội dung người dùng (không transcript, không tên, không tiêu
// đề). Đường dẫn đã được gom về dạng mẫu nên số chuỗi không nở theo dữ liệu.
type ObservabilityHandler struct {
	// jobQueue — hàng đợi tác vụ nền có trần (W05); nil thì số liệu không có phần hàng đợi.
	jobQueue *services.BoundedQueue
	limiters map[string]*services.RateLimiter
	topLimit int
}

// SetJobQueue — nối hàng đợi nền để /api/metrics phản ánh tải thật.
func (h *ObservabilityHandler) SetJobQueue(queue *services.BoundedQueue) { h.jobQueue = queue }

func NewObservabilityHandler(limiters map[string]*services.RateLimiter) *ObservabilityHandler {
	return &ObservabilityHandler{limiters: limiters, topLimit: 10}
}

// GetMetrics — GET /api/metrics (chỉ admin).
func (h *ObservabilityHandler) GetMetrics(c *fiber.Ctx) error {
	snapshot := services.MetricsSnapshotWithQueue(h.limiters, h.jobQueue)
	return c.JSON(fiber.Map{
		"status":     "ok",
		"metrics":    snapshot,
		"top_routes": services.TopRoutes(h.topLimit),
		"limits":     h.limitersInfo(),
	})
}

func (h *ObservabilityHandler) limitersInfo() map[string]fiber.Map {
	out := map[string]fiber.Map{}
	for name, limiter := range h.limiters {
		if limiter == nil {
			continue
		}
		out[name] = fiber.Map{
			"enabled":      limiter.Enabled(),
			"max":          limiter.Limit(),
			"window":       limiter.Window().String(),
			"tracked_keys": limiter.TrackedKeys(),
		}
	}
	return out
}
