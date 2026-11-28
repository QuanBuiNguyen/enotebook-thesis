package handlers

import (
	"cohere-stt-backend/internal/services"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/gofiber/fiber/v2"
)

type StatsHandler struct {
	service       *services.StatsService
	sttServiceURL string
}

func NewStatsHandler(service *services.StatsService, sttServiceURL string) *StatsHandler {
	return &StatsHandler{service: service, sttServiceURL: sttServiceURL}
}

func (h *StatsHandler) GetDashboardStats(c *fiber.Ctx) error {
	// Assume user_id = 1 for now
	stats, err := h.service.GetDashboardStats(1)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	html := fmt.Sprintf(`
		<div class="stat-grid">
			<div class="stat-card">
				<div class="stat-header">
					<span class="stat-label">Tổng cuộc họp</span>
					<i aria-hidden='true' class="fas fa-calendar-check" style="color:var(--primary)"></i>
				</div>
				<span class="stat-value">%d</span>
				<span class="stat-desc">Lũy kế toàn bộ</span>
			</div>
			<div class="stat-card">
				<div class="stat-header">
					<span class="stat-label">Tổng thời lượng</span>
					<i aria-hidden='true' class="fas fa-clock" style="color:var(--accent)"></i>
				</div>
				<span class="stat-value">%.1f h</span>
				<span class="stat-desc">Tổng thời gian ghi âm</span>
			</div>
			<div class="stat-card">
				<div class="stat-header">
					<span class="stat-label">Dung lượng sử dụng</span>
					<i aria-hidden='true' class="fas fa-database" style="color:var(--accent)"></i>
				</div>
				<span class="stat-value">%.1f MB</span>
				<span class="stat-desc">Dữ liệu âm thanh</span>
			</div>
		</div>

		<div class="chart-grid">
			<div class="chart-container">
				<div class="flex-between mb-3">
					<h3 class="card-title"><i aria-hidden='true' class="fas fa-chart-line" style="color:var(--primary);margin-right:0.375rem"></i> Hoạt động (7 ngày)</h3>
					<span class="tag tag-success">+12%% so với tuần trước</span>
				</div>
				<canvas id="meetingChart" height="200"></canvas>
			</div>
			<div class="chart-container">
				<h3 class="card-title mb-3"><i aria-hidden='true' class="fas fa-users" style="color:var(--accent);margin-right:0.375rem"></i> Người nói</h3>
				<div class="flex-center chart-height-200">
					<canvas id="speakerPieChart"></canvas>
				</div>
			</div>
		</div>

		<script>
				(function initCharts() {
					if (typeof Chart === 'undefined') {
						return setTimeout(initCharts, 500);
					}
					try {
						// Destroy previous instances (stats-area re-renders on load/refresh)
						if (window._meetingChart) { window._meetingChart.destroy(); }
						if (window._speakerPieChart) { window._speakerPieChart.destroy(); }
						const ctx = document.getElementById('meetingChart').getContext('2d');
						window._meetingChart = new Chart(ctx, {
							type: 'line',
							data: {
								labels: ['T2', 'T3', 'T4', 'T5', 'T6', 'T7', 'CN'],
								datasets: [{
									label: 'Số cuộc họp',
									data: [12, 19, 15, 8, 22, 5, 3],
									borderColor: '#2563eb',
									backgroundColor: 'rgba(37, 99, 235, 0.1)',
									borderWidth: 3,
									tension: 0.4,
									fill: true
								}]
							},
							options: {
								responsive: true,
								plugins: { legend: { display: false } },
								scales: {
									y: { beginAtZero: true, grid: { display: false } },
									x: { grid: { display: false } }
								}
							}
						});

						const ctxPie = document.getElementById('speakerPieChart').getContext('2d');
						window._speakerPieChart = new Chart(ctxPie, {
							type: 'doughnut',
							data: {
								labels: ['Chủ trì', 'Thư ký', 'Thành viên'],
								datasets: [{
									data: [45, 25, 30],
									backgroundColor: ['#2563eb', '#4f46e5', '#9333ea'],
									borderWidth: 0
								}]
							},
							options: {
								responsive: true,
								cutout: '70%%',
								plugins: {
									legend: { position: 'bottom' }
								}
							}
						});
					} catch (e) { console.warn('Chart init:', e.message); }
				})();
		</script>
	`, stats.TotalMeetings, float64(stats.TotalDuration)/3600.0, float64(stats.StorageUsage)/1024.0/1024.0)

	return c.SendString(html)
}

func (h *StatsHandler) GetSTTHealth(c *fiber.Ctx) error {
	return h.proxySTTJSON(c, "/health")
}

func (h *StatsHandler) GetSTTMetrics(c *fiber.Ctx) error {
	return h.proxySTTJSON(c, "/metrics")
}

func (h *StatsHandler) proxySTTJSON(c *fiber.Ctx, path string) error {
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(h.sttServiceURL + path)
	if err != nil {
		return c.Status(fiber.StatusBadGateway).JSON(fiber.Map{
			"status": "unavailable",
			"error":  err.Error(),
		})
	}
	defer resp.Body.Close()

	var payload interface{}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return c.Status(fiber.StatusBadGateway).JSON(fiber.Map{
			"status": "invalid_response",
			"error":  err.Error(),
		})
	}

	return c.Status(resp.StatusCode).JSON(payload)
}
