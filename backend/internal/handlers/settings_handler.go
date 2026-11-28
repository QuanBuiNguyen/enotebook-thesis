package handlers

import (
	"fmt"

	"github.com/gofiber/fiber/v2"
)

type SettingsHandler struct{}

func NewSettingsHandler() *SettingsHandler {
	return &SettingsHandler{}
}

func (h *SettingsHandler) GetSettingsPage(c *fiber.Ctx) error {
	username, _ := c.Locals("username").(string)
	role, _ := c.Locals("role").(string)

	// Thẻ "Giọng mẫu" chỉ hiện cho quản trị (hồ sơ giọng dùng chung cả đơn vị).
	voiceprintCard := ""
	if role == "admin" {
		voiceprintCard = `
			<div class="card mb-3">
				<div class="card-body">
					<div class="card-header px-0 pt-0">
						<span class="card-title"><i aria-hidden='true' class="fas fa-fingerprint text-primary mr-15"></i> Giọng mẫu (nhận diện người nói)</span>
					</div>
					<p class="font-sans text-sm text-dim mt-1 mb-3">Đăng ký trước giọng của người thường dự họp (3–20 giây tiếng nói rõ, một người) để hệ thống tự gán tên khi ghi âm trực tuyến hoặc tải tệp lên, thay vì chỉ hiện "Người nói 1, 2…".</p>
					<div class="grid-2 gap-0375 mb-3">
						<div>
							<p class="card-label mb-1">Tên người</p>
							<input id="voiceprint-name" class="input" type="text" maxlength="60" placeholder="VD: Nguyễn Văn A">
						</div>
						<div>
							<p class="card-label mb-1">Tệp ghi âm có sẵn (wav, mp3, m4a, ogg, webm — tối đa 25 MB)</p>
							<input id="voiceprint-file" class="input" type="file" accept="audio/*,.wav,.mp3,.m4a,.ogg,.flac,.webm">
						</div>
					</div>
					<div class="flex gap-2 mb-2">
						<button type="button" id="voiceprint-record" class="btn btn-secondary"><i aria-hidden='true' class="fas fa-microphone"></i> Ghi âm trực tiếp</button>
						<button type="button" id="voiceprint-save" class="btn btn-primary"><i aria-hidden='true' class="fas fa-floppy-disk"></i> Lưu giọng mẫu</button>
					</div>
					<p id="voiceprint-status" class="text-dim text-xs mb-2"></p>
					<div id="voiceprint-result" class="mb-2"></div>
					<div id="voiceprint-list" hx-get="/api/speakers" hx-trigger="load" hx-swap="innerHTML"><p class="text-dim text-sm">Đang tải danh sách hồ sơ…</p></div>
				</div>
			</div>`
	}

	html := fmt.Sprintf(`
		<div class="p-6 swap-mask">
			<div class="mb-4">
				<h2 class="label flex items-center gap-1">
					<i aria-hidden='true' class="fas fa-gear text-primary label-sm"></i> Cài đặt chung
				</h2>
				<p class="font-sans text-sm text-dim mt-1">Thông tin hệ thống và cấu hình chung</p>
			</div>

			<div class="card mb-3">
				<div class="card-body">
					<div class="card-header px-0 pt-0">
						<span class="card-title"><i aria-hidden='true' class="fas fa-circle-user text-primary mr-15"></i> Hồ sơ người dùng</span>
					</div>
					<div class="grid-2 mb-4">
						<div>
							<p class="card-label mb-1">Tên đăng nhập</p>
							<p class="fw-700 font-mono text-base">%s</p>
						</div>
						<div>
							<p class="card-label mb-1">Vai trò</p>
							<p class="fw-700 font-mono text-base">%s</p>
						</div>
					</div>
					<div class="border-t pt-3">
						<p class="card-label mb-2">Đổi mật khẩu</p>
						<form hx-put="/api/me/password" hx-target="#password-change-result" class="flex flex-col gap-2 max-w-22rem">
							<input type="password" name="old_password" aria-label="Mật khẩu cũ" autocomplete="current-password" placeholder="Mật khẩu cũ" required class="input">
							<input type="password" name="new_password" aria-label="Mật khẩu mới" autocomplete="new-password" placeholder="Mật khẩu mới (tối thiểu 6 ký tự)" minlength="6" required class="input">
							<button type="submit" class="btn btn-primary align-self-start">
								<i aria-hidden='true' class="fas fa-key mr-1"></i> Cập nhật mật khẩu
							</button>
						</form>
						<div id="password-change-result" class="mt-2"></div>
					</div>
				</div>
			</div>

			<div class="card mb-3">
				<div class="card-body">
					<div class="card-header px-0 pt-0">
						<span class="card-title"><i aria-hidden='true' class="fas fa-bolt text-primary mr-15"></i> Cấu hình nhanh</span>
					</div>
					<div class="grid-2 gap-2">
						<a href="#" hx-get="/api/asr-configs/page" hx-target="#main-area" class="quick-card">
							<div class="quick-card-icon"><i aria-hidden='true' class="fas fa-microchip text-primary text-sm"></i></div>
							<div><p class="quick-card-title">Cấu hình ASR</p><p class="quick-card-desc">Nhận dạng giọng nói, VAD, diarization</p></div>
						</a>
						<a href="#" hx-get="/api/ai-providers/page" hx-target="#main-area" class="quick-card">
							<div class="quick-card-icon"><i aria-hidden='true' class="fas fa-brain text-primary text-sm"></i></div>
							<div><p class="quick-card-title">Kết nối AI</p><p class="quick-card-desc">Cấu hình LLM, model, API key</p></div>
						</a>
					</div>
				</div>
			</div>

			<div class="card mb-3">
				<div class="card-body">
					<div class="card-header px-0 pt-0">
						<span class="card-title"><i aria-hidden='true' class="fas fa-lightbulb text-warning mr-15"></i> Tính năng nổi bật</span>
					</div>
					<div class="grid-2 gap-0375">
						<div class="feature-item">
							<i aria-hidden='true' class="fas fa-microphone feature-icon clr-green"></i>
							<div><p class="feature-title">Ghi âm trực tuyến</p><p class="feature-desc">Nhận dạng giọng nói realtime</p></div>
						</div>
						<div class="feature-item">
							<i aria-hidden='true' class="fas fa-file-audio feature-icon clr-blue"></i>
							<div><p class="feature-title">Xử lý file ASR</p><p class="feature-desc">Upload và nhận dạng tự động</p></div>
						</div>
						<div class="feature-item">
							<i aria-hidden='true' class="fas fa-robot feature-icon clr-purple"></i>
							<div><p class="feature-title">Tóm tắt AI</p><p class="feature-desc">Overview, key points, action items</p></div>
						</div>
						<div class="feature-item">
							<i aria-hidden='true' class="fas fa-people-arrows feature-icon clr-teal"></i>
							<div><p class="feature-title">Nhận diện người nói</p><p class="feature-desc">Phân biệt và gán nhãn tự động</p></div>
						</div>
						<div class="feature-item">
							<i aria-hidden='true' class="fas fa-file-word feature-icon text-primary"></i>
							<div><p class="feature-title">Xuất biên bản</p><p class="feature-desc">File Word, tổng hợp nội dung</p></div>
						</div>
					</div>
				</div>
			</div>
			%s
		</div>
	`, username, role, voiceprintCard)

	return c.SendString(html)
}
