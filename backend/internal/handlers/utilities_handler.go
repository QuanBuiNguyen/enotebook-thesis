package handlers

import (
	"cohere-stt-backend/internal/models"
	"cohere-stt-backend/internal/services"
	"context"
	"encoding/base64"
	"fmt"
	"html"
	"io"
	"mime/multipart"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

type UtilitiesHandler struct {
	db                *gorm.DB
	aiService         *services.AIService
	translationClient *services.TranslationClient
}

func NewUtilitiesHandler(db *gorm.DB, aiService *services.AIService, translationClient *services.TranslationClient) *UtilitiesHandler {
	return &UtilitiesHandler{
		db:                db,
		aiService:         aiService,
		translationClient: translationClient,
	}
}

func (h *UtilitiesHandler) GetTranslatePage(c *fiber.Ctx) error {
	userID := currentUserID(c)
	mode := c.Query("mode", "offline")
	inputType := c.Query("type", "text")

	aiConfigured := h.aiService != nil && h.aiService.IsConfigured(userID)
	offlineConfigured := h.translationClient != nil && h.translationClient.IsConfigured()

	modeInfo := map[string]string{
		"online":  "Dùng AI trực tuyến. Yêu cầu internet, hỗ trợ dịch ảnh.",
		"offline": "Dịch nhanh, chạy local, không cần internet.",
	}

	textVisible := "block"
	imageVisible := "none"
	if inputType == "image" {
		textVisible = "none"
		imageVisible = "block"
	}

	modeWarning := ""
	if mode == "offline" && !offlineConfigured {
		modeWarning = `<span class="text-xs" style="color:var(--warning)">Chưa cấu hình — cần khởi động dịch vụ dịch offline</span>`
	}
	if mode == "online" && !aiConfigured {
		modeWarning = `<span class="text-xs" style="color:var(--warning)">Chưa cấu hình AI provider</span>`
	}

	selectedOffline := ""
	if mode == "offline" {
		selectedOffline = "selected"
	}
	selectedOnline := ""
	if mode == "online" {
		selectedOnline = "selected"
	}

	// segClass — trạng thái đang chọn của tab chế độ, dùng LỚP (trước đây nhét thẳng
	// background/color vào thuộc tính style nên mỗi lần đổi chế độ là một chuỗi style mới).
	segClass := func(active bool) string {
		if active {
			return "is-active"
		}
		return ""
	}

	html := fmt.Sprintf(`
		<style>
			.translate-page { max-width: 80rem; margin: 0 auto; padding: 1.5rem; gap: 1.5rem; }
			.translate-lang-bar { flex-wrap: wrap; }
			.translate-lang-select { min-width: 10rem; width: auto; max-width: 100%%; }
			.translate-textarea { min-height: 12rem; }
			.translate-history-row { flex-wrap: wrap; }
			/* Gọn style nội tuyến (05/10/2026): các khai báo dưới đây trước nằm thẳng trong thẻ.
			   Giá trị giữ NGUYÊN, chỉ đổi chỗ khai báo. */
			.translate-title { font-size: 1rem; color: var(--text); }
			.translate-subtitle { font-size: 0.8125rem; margin-top: 0.25rem; }
			.field-label { display: block; margin-bottom: 0.5rem; }
			.field-block { margin-bottom: 1rem; }
			.translate-mode-select { width: auto; min-width: 11rem; }
			.translate-textarea { width: 100%%; resize: vertical; font-size: 0.8125rem; }
			.translate-counter { font-size: 0.75rem; margin-top: 0.25rem; text-align: right; }
			.translate-length-warn { display: none; font-size: 0.75rem; margin-top: 0.25rem; color: var(--warning); }
			.card-pad-lg { padding: 1.5rem; }
			.translate-lang-bar { padding: 0.75rem 1rem; background: var(--surface-alt); border-radius: var(--radius); display: flex; align-items: center; gap: 0.75rem; }
			.translate-mode-tabs { padding: 0.25rem; background: var(--surface-alt); border-radius: var(--radius); display: flex; gap: 0.25rem; }
			.translate-mode-tab { padding: 0.5rem 1rem; font-size: 0.75rem; font-weight: 600; border: none; border-radius: var(--radius-sm); cursor: pointer; background: transparent; color: var(--text-dim); }
			.translate-mode-tab.is-active { background: var(--primary); color: #fff; }
			.ocr-dropzone { border: 2px dashed var(--border-light); border-radius: var(--radius-lg); padding: 2rem 1rem; background: var(--surface-alt); transition: border-color 150ms ease; }
			.ocr-dropzone:hover { border-color: var(--primary); }
			.ocr-dropzone-icon { font-size: 2rem; margin-bottom: 0.75rem; }
			.ocr-dropzone-title { font-size: 0.8125rem; font-weight: 600; }
			.ocr-dropzone-hint { font-size: 0.75rem; margin-top: 0.25rem; }
			.ocr-preview { display: none; margin-top: 0.75rem; }
			.ocr-preview-list { gap: 0.5rem; }
			.ocr-preview-actions { margin-top: 0.5rem; }
			.ocr-file-name { font-size: 0.6875rem; }
			.ocr-clear-btn { padding: 0.25rem 0.5rem; margin-left: auto; }
			.translate-warn-card { padding: 0.75rem 1rem; background: var(--warning-subtle); border: 1px solid var(--warning-border); border-radius: var(--radius-sm); }
			.translate-warn-line { font-size: 0.75rem; color: var(--warning); }
			.translate-result-note { font-size: 0.8125rem; }
			.result-grid { display:grid; grid-template-columns:1fr 1fr; gap:1rem; }
			.result-panel { border:1px solid var(--border); border-radius:var(--radius-sm); padding:0.75rem 1rem; background:var(--surface-alt); min-width:0; }
			.result-panel-title { font-size:0.6875rem; font-weight:600; color:var(--text-dim); margin-bottom:0.375rem; }
			.translate-toolbar { display:flex; align-items:center; justify-content:space-between; gap:1rem; flex-wrap:wrap; }
			.translate-toolbar .translate-lang-bar { flex:1 1 22rem; }
			.translate-page.is-single .translate-split { grid-template-columns:minmax(0,1fr); }
			.translate-page.is-single .translate-right { position:static; }
			.translate-split { display:grid; grid-template-columns:minmax(0,1fr) minmax(0,1fr); gap:1.5rem; align-items:stretch; }
			.translate-left, .translate-right { display:flex; flex-direction:column; gap:1.5rem; min-width:0; }
			/* Cột phải giãn bằng cột trái: trước đây là position:sticky nên cột phải đứng yên
			   ở 474 px trong khi cột trái cao 857 px, hụt 383 px ở góc dưới bên phải. */
			.translate-right { position:static; }
			#translate-result { flex:0 0 auto; display:flex; flex-direction:column; gap:1rem; }
			.translate-right > .card:last-child { flex:1 1 auto; }
			.skeleton-line { height:0.875rem; border-radius:var(--radius-sm); background:linear-gradient(90deg,var(--border) 25%%,var(--border-light) 50%%,var(--border) 75%%); background-size:200%% 100%%; animation:skeleton-shimmer 1.4s ease-in-out infinite; }
			@keyframes skeleton-shimmer { 0%% {background-position:200%% 0;} 100%% {background-position:-200%% 0;} }
			@media (prefers-reduced-motion: reduce) {
				.skeleton-line { animation:none; }
			}
			#translate-result.htmx-request .translate-result-empty { display:none; }
			@media (max-width: 1024px) {
				.translate-page { padding: 0.75rem; }
				.translate-lang-bar { flex-direction: column; align-items: stretch !important; }
				.translate-lang-select { width: 100%%; max-width: 100%%; }
				.translate-history-row { flex-direction: column; align-items: flex-start !important; gap: 0.5rem !important; }
				.result-grid { grid-template-columns: 1fr; }
				.translate-split { grid-template-columns: 1fr; }
				.translate-right { position: static; }
				.translate-toolbar { flex-direction: column; align-items: stretch; }
			}
		</style>
		<div id="translate-page-root" class="translate-page">
			<div>
				<h2 class="font-sans fw-700 translate-title"><i aria-hidden='true' class="fas fa-language text-primary mr-2"></i>Dịch thuật</h2>
				<p class="text-dim translate-subtitle">Dịch văn bản hoặc ảnh (OCR) từ Lào, Campuchia, Trung Quốc sang tiếng Việt</p>
			</div>

			<div class="translate-toolbar">
			<div class="card translate-lang-bar">
				<select name="source_lang" class="input translate-lang-select" aria-label="Ngôn ngữ nguồn">
					<option value="lo">Lào</option>
					<option value="km">Campuchia (Khmer)</option>
					<option value="zh">Trung Quốc</option>
					<option value="en">Tiếng Anh</option>
					<option value="auto" selected>Tự động phát hiện</option>
				</select>
				<i aria-hidden='true' class="fas fa-arrow-right text-dim"></i>
				<select name="target_lang" class="input translate-lang-select" aria-label="Ngôn ngữ đích">
					<option value="vi" selected>Tiếng Việt</option>
					<option value="en">Tiếng Anh</option>
				</select>
			</div>

			<div class="flex items-center gap-2">
			<div class="card translate-mode-tabs">
				<button hx-get="/api/utilities/translate?mode=%s&type=text" hx-target="#translate-page-root" hx-swap="outerHTML" class="translate-mode-tab %s" data-mode-toggle><i aria-hidden='true' class="fas fa-keyboard"></i> Văn bản</button>
				<button hx-get="/api/utilities/translate?mode=%s&type=image" hx-target="#translate-page-root" hx-swap="outerHTML" class="translate-mode-tab %s" data-mode-toggle><i aria-hidden='true' class="fas fa-image"></i> Ảnh (OCR)</button>
			</div>
			<!-- Bố cục do NGƯỜI DÙNG chọn, không tự chuyển: mặc định hai cột, ai dịch văn bản dài
			     thì bấm sang một cột (rộng 1.074 px) để đỡ cuộn. -->
			<button type="button" id="translate-layout-toggle" class="btn btn-ghost btn-sm" aria-pressed="false"
				title="Đổi bố cục một cột / hai cột" onclick="toggleTranslateLayout()">
				<i aria-hidden='true' class="fas fa-table-columns"></i> <span class="tl-label">Một cột</span>
			</button>
			</div>
			</div>

			<div class="translate-split">
			<div class="translate-left">

			<div class="card card-pad-lg">
				<form id="translate-form" hx-post="/api/utilities/translate?mode=%s" hx-target="#translate-result" hx-indicator="#translate-spinner" hx-encoding="multipart/form-data" hx-sync="this:replace">
					<div class="field-block">
						<label class="font-sans text-xs fw-600 text-dim field-label">Phương thức dịch</label>
						<div class="flex items-center gap-3 field-row">
							<select aria-label="Chế độ dịch" name="mode" class="input translate-mode-select" onchange="syncTranslateMode(this)">
								<option value="offline" %s>💻 Dịch offline</option>
								<option value="online" %s>🌐 AI trực tuyến</option>
							</select>
							%s
						</div>
					</div>

					<div id="translate-text-input" class="field-block" style="display:%s">
						<label for="translate-text" class="font-sans text-xs fw-600 text-dim field-label">Văn bản cần dịch</label>
						<textarea id="translate-text" aria-label="Văn bản cần dịch" name="text" rows="12" class="input font-mono translate-textarea" placeholder="Nhập hoặc paste văn bản cần dịch..." oninput="updateCharCount(this);scheduleAutoTranslate(this)" onkeydown="translateKeydown(event, this)"></textarea>
						<div class="text-dim translate-counter"><span class="char-count">0</span> / 10.000 ký tự (tối đa)</div>
						<div id="translate-length-warn" class="translate-length-warn"><i aria-hidden='true' class="fas fa-triangle-exclamation mr-1"></i>Văn bản dài hơn 10.000 ký tự sẽ bị từ chối. Hãy chia nhỏ.</div>
					</div>

					<div id="translate-image-input" class="field-block" style="display:%s">
						<label for="ocr-file" class="font-sans text-xs fw-600 text-dim field-label">Ảnh cần dịch (OCR)</label>
						<label id="ocr-dropzone" for="ocr-file" class="flex-center flex-col cursor-pointer ocr-dropzone">
							<i aria-hidden='true' class="fas fa-cloud-upload-alt text-dim ocr-dropzone-icon"></i>
							<p class="text-muted ocr-dropzone-title">Kéo thả, nhấn để chọn, hoặc Ctrl+V dán ảnh</p>
							<p class="text-dim ocr-dropzone-hint">PNG, JPG, WebP — chọn được nhiều ảnh cùng lúc, mỗi ảnh tối đa 10MB</p>
							<input type="file" id="ocr-file" name="image" accept="image/png,image/jpeg,image/webp" multiple style="display:none" onchange="previewOcrFile(this)" aria-label="Chọn ảnh để dịch OCR">
						</label>
						<div id="ocr-preview" class="ocr-preview">
							<div id="ocr-preview-list" class="flex flex-col ocr-preview-list"></div>
							<div class="flex items-center gap-3 ocr-preview-actions">
								<span class="text-dim font-mono ocr-file-name" id="ocr-file-name"></span>
								<button type="button" class="btn btn-ghost text-xs ocr-clear-btn" onclick="clearOcrFile()"><i aria-hidden='true' class="fas fa-trash-can"></i> Xoá ảnh</button>
							</div>
						</div>
					</div>

					<div class="flex items-center gap-3">
						<button type="submit" class="btn btn-primary">
							<i aria-hidden='true' class="fas fa-language"></i> <span id="translate-spinner" class="htmx-indicator"><i aria-hidden='true' class="fas fa-spinner fa-spin"></i> </span>Dịch ngay
						</button>
						<button type="reset" class="btn btn-ghost text-xs" onclick="clearOcrFile();resetCharCount()">Xoá</button>
					</div>
				</form>
			</div>

			<div class="card translate-warn-card">
				<div class="flex items-center gap-2 translate-warn-line">
					<i aria-hidden='true' class="fas fa-info-circle"></i>
					<span>%s</span>
				</div>
			</div>

			</div>

			<div class="translate-right">

			<div id="translate-result">
				<div class="card translate-result-empty card-pad-lg">
					<div class="flex items-center gap-2 text-dim translate-result-note">
						<i aria-hidden='true' class="fas fa-arrow-right"></i>
						<span>Kết quả dịch sẽ hiển thị ở đây...</span>
					</div>
				</div>
				<div class="card" style="padding:1.5rem;display:none" data-skeleton-card>
					<div class="flex items-center gap-2 text-dim" style="font-size:0.8125rem;margin-bottom:0.875rem">
						<i aria-hidden='true' class="fas fa-spinner fa-spin"></i>
						<span>Đang dịch...</span>
					</div>
					<div style="display:flex;flex-direction:column;gap:0.5rem">
						<div class="skeleton-line" style="width:92%%"></div>
						<div class="skeleton-line" style="width:78%%"></div>
						<div class="skeleton-line" style="width:85%%"></div>
						<div class="skeleton-line" style="width:60%%"></div>
					</div>
					<div class="result-grid" style="margin-top:1rem">
						<div class="result-panel"><div class="skeleton-line" style="width:70%%"></div><div style="height:0.5rem"></div><div class="skeleton-line" style="width:88%%"></div></div>
						<div class="result-panel"><div class="skeleton-line" style="width:70%%"></div><div style="height:0.5rem"></div><div class="skeleton-line" style="width:82%%"></div></div>
					</div>
				</div>
			</div>

			<div class="card" style="padding:1.25rem">
				<div class="flex justify-between items-center" style="margin-bottom:0.5rem">
					<h4 class="font-sans text-xs fw-600 text-dim"><i aria-hidden='true' class="fas fa-clock-rotate-left mr-1"></i>Lịch sử dịch gần đây</h4>
					<button type="button" class="btn btn-ghost text-xs" style="padding:0.25rem 0.5rem" hx-delete="/api/utilities/translate/history" hx-target="#translate-history-list" hx-swap="innerHTML" hx-confirm="Xóa toàn bộ lịch sử dịch?" aria-label="Xóa toàn bộ lịch sử dịch">
						<i aria-hidden='true' class="fas fa-trash-can"></i> Xóa tất cả
					</button>
				</div>
				<input type="search" id="translate-history-filter" class="input" style="width:100%%;margin-bottom:0.5rem;font-size:0.75rem" placeholder="Tìm trong lịch sử hiển thị..." oninput="filterTranslateHistory(this.value)" aria-label="Lọc lịch sử dịch">
				<div id="translate-history-list" hx-get="/api/utilities/translate/history" hx-trigger="load" hx-swap="innerHTML">
					<p class="text-dim" style="font-size:0.75rem;padding:0.5rem 0">Đang tải lịch sử...</p>
				</div>
			</div>

			</div>
			</div>

			<script>
				function updateCharCount(ta) {
					var el = ta.closest('div').querySelector('.char-count');
					if (el) el.textContent = ta.value.length;
					var warn = document.getElementById('translate-length-warn');
					if (warn) warn.style.display = ta.value.length > 9500 ? 'block' : 'none';
				}
				function resetCharCount() {
					document.querySelectorAll('.char-count').forEach(function(el){ el.textContent = '0'; });
					var warn = document.getElementById('translate-length-warn');
					if (warn) warn.style.display = 'none';
				}
				var translateAutoTimer = null;
				function scheduleAutoTranslate(ta) {
					if (translateAutoTimer) clearTimeout(translateAutoTimer);
					if (!ta || !ta.value.trim()) return;
					// 1.5s: NLLB CPU mất vài giây/request — debounce dài tránh spam chồng request.
					translateAutoTimer = setTimeout(function() {
						var input = document.getElementById('translate-text-input');
						if (!input || input.style.display === 'none') return;
						var form = document.getElementById('translate-form');
						if (form && !form.querySelector('[name="text"]').disabled) htmx.trigger(form, 'submit');
					}, 1500);
				}
				function translateKeydown(e, ta) {
					if ((e.ctrlKey || e.metaKey) && e.key === 'Enter') {
						e.preventDefault();
						var form = document.getElementById('translate-form');
						if (form) htmx.trigger(form, 'submit');
					}
				}
				function filterTranslateHistory(q) {
					q = (q || '').toLowerCase();
					document.querySelectorAll('#translate-history-list .translate-history-row').forEach(function(row) {
						row.style.display = (!q || row.textContent.toLowerCase().indexOf(q) !== -1) ? '' : 'none';
					});
				}
				function previewOcrFile(input) {
					var zone = document.getElementById('ocr-dropzone');
					var preview = document.getElementById('ocr-preview');
					var list = document.getElementById('ocr-preview-list');
					var nameEl = document.getElementById('ocr-file-name');
					var files = input.files || [];
					if (!files.length) { preview.style.display = 'none'; if (zone) zone.style.display = ''; return; }
					list.innerHTML = '';
					for (var i = 0; i < files.length; i++) {
						(function(file) {
							var reader = new FileReader();
							reader.onload = function(e) {
								var img = document.createElement('img');
								img.src = e.target.result;
								img.alt = 'Xem trước: ' + file.name;
								img.style.cssText = 'max-width:100%%;max-height:16rem;border-radius:var(--radius-sm);border:1px solid var(--border);object-fit:contain;display:block';
								list.appendChild(img);
							};
							reader.readAsDataURL(file);
						})(files[i]);
					}
					nameEl.textContent = files.length + ' ảnh đã chọn';
					if (zone) zone.style.display = 'none';
					preview.style.display = 'block';
				}
				function clearOcrFile() {
					var input = document.getElementById('ocr-file');
					if (input) input.value = '';
					var preview = document.getElementById('ocr-preview');
					if (preview) preview.style.display = 'none';
					var zone = document.getElementById('ocr-dropzone');
					if (zone) zone.style.display = '';
				}
				// Drag & drop ảnh vào dropzone (hứa trong placeholder, giờ có thật).
				(function() {
					var bound = window.__translateDropBound;
					if (bound) return;
					window.__translateDropBound = true;
					document.addEventListener('dragover', function(e) {
						var zone = document.getElementById('ocr-dropzone');
						if (!zone || zone.style.display === 'none') return;
						e.preventDefault();
						zone.style.borderColor = 'var(--primary)';
					});
					document.addEventListener('dragleave', function(e) {
						var zone = document.getElementById('ocr-dropzone');
						if (zone && e.target === zone) zone.style.borderColor = 'var(--border-light)';
					});
					document.addEventListener('drop', function(e) {
						var zone = document.getElementById('ocr-dropzone');
						if (!zone || zone.style.display === 'none') return;
						e.preventDefault();
						zone.style.borderColor = 'var(--border-light)';
						var input = document.getElementById('ocr-file');
						if (!input || !e.dataTransfer || !e.dataTransfer.files) return;
						var imgs = [];
						for (var i = 0; i < e.dataTransfer.files.length; i++) {
							var f = e.dataTransfer.files[i];
							if (f.type && f.type.indexOf('image/') === 0) imgs.push(f);
						}
						if (!imgs.length) return;
						var dt = new DataTransfer();
						imgs.forEach(function(f){ dt.items.add(f); });
						input.files = dt.files;
						previewOcrFile(input);
					});
				})();
				// Keep mode (engine) selection in sync when switching text/image tabs or changing the select.
				function syncTranslateMode(sel) {
					var m = sel.value;
					var form = document.getElementById('translate-form');
					if (form) form.setAttribute('hx-post', '/api/utilities/translate?mode=' + encodeURIComponent(m));
					document.querySelectorAll('[data-mode-toggle]').forEach(function(btn) {
						var url = btn.getAttribute('hx-get') || '';
						btn.setAttribute('hx-get', url.replace(/([?&])mode=[^&]*/, '$1mode=' + m));
					});
				}
				(function() {
					var form = document.getElementById('translate-form');
					if (!form) return;
					var sel = form.querySelector('select[name="mode"]');
					if (sel) syncTranslateMode(sel);
				})();
				// Paste image directly from clipboard (only while image tab is visible).
				(function() {
					var bound = window.__translatePasteBound;
					if (bound) return;
					window.__translatePasteBound = true;
					document.addEventListener('paste', function(e) {
						var imageInput = document.getElementById('translate-image-input');
						if (!imageInput || imageInput.style.display === 'none') return;
						var items = (e.clipboardData || window.clipboardData || {}).items;
						if (!items) return;
						for (var i = 0; i < items.length; i++) {
							if (items[i].type && items[i].type.indexOf('image/') === 0) {
								var file = items[i].getAsFile();
								if (!file) continue;
								var input = document.getElementById('ocr-file');
								if (!input) return;
								var dt = new DataTransfer();
								dt.items.add(file);
								input.files = dt.files;
								previewOcrFile(input);
								e.preventDefault();
								return;
							}
						}
					});
				})();
				// Refresh history list after a successful translate request.
				(function() {
					var bound = window.__translateAfterBound;
					if (bound) return;
					window.__translateAfterBound = true;
					document.body.addEventListener('htmx:afterRequest', function(e) {
						var detail = e.detail || {};
						if (!detail.successful) return;
						var path = (detail.pathInfo && detail.pathInfo.requestPath) || '';
						if (path.indexOf('/api/utilities/translate') === 0 && detail.requestConfig && String(detail.requestConfig.verb).toUpperCase() === 'POST') {
							var list = document.getElementById('translate-history-list');
							if (list) htmx.ajax('GET', '/api/utilities/translate/history', { target: '#translate-history-list', swap: 'innerHTML' });
						}
					});
					// Skeleton loader: hiện khi POST dịch đang chạy, ẩn khi xong.
					document.body.addEventListener('htmx:beforeRequest', function(e) {
						var detail = e.detail || {};
						var path = (detail.pathInfo && detail.pathInfo.requestPath) || '';
						if (path.indexOf('/api/utilities/translate') === 0 && detail.requestConfig && String(detail.requestConfig.verb).toUpperCase() === 'POST') {
							var sk = document.querySelector('[data-skeleton-card]');
							if (sk) sk.style.display = 'block';
						}
					});
					document.body.addEventListener('htmx:afterRequest', function(e) {
						var detail = e.detail || {};
						var path = (detail.pathInfo && detail.pathInfo.requestPath) || '';
						if (path.indexOf('/api/utilities/translate') === 0 && detail.requestConfig && String(detail.requestConfig.verb).toUpperCase() === 'POST') {
							var sk = document.querySelector('[data-skeleton-card]');
							if (sk) sk.style.display = 'none';
						}
					});
					// Hiện error card cho response lỗi thay vì để HTMX nuốt im (mặc định 4xx/5xx không swap).
					document.body.addEventListener('htmx:beforeSwap', function(e) {
						if (e.detail.isError && e.detail.xhr && e.detail.xhr.responseText) {
							e.detail.shouldSwap = true;
							e.detail.isError = false;
						}
					});
				})();
			</script>
		</div>
		`, mode, segClass(inputType == "text"),
		mode, segClass(inputType == "image"),
		mode,
		selectedOffline, selectedOnline, modeWarning,
		textVisible,
		imageVisible,
		modeInfo[mode],
	)

	c.Set("Content-Type", "text/html; charset=utf-8")
	return c.SendString(html)
}

// supportedTargetLangs: ngôn ngữ đích cho phép (mã Babelon của NLLB).
var supportedTargetLangs = map[string]string{
	"vi": "vie_Latn",
	"en": "eng_Latn",
	"lo": "lao_Latn",
	"km": "khmr_Khmr",
	"zh": "zho_Hans",
}

func supportedTargetLangList() []string {
	keys := make([]string, 0, len(supportedTargetLangs))
	for k := range supportedTargetLangs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func (h *UtilitiesHandler) Translate(c *fiber.Ctx) error {
	userID := currentUserID(c)
	mode := c.FormValue("mode")
	if mode == "" {
		mode = c.Query("mode", "offline")
	}
	sourceLang := c.FormValue("source_lang")
	if sourceLang == "" {
		sourceLang = "auto"
	}
	targetLang := strings.TrimSpace(c.FormValue("target_lang"))
	if targetLang == "" {
		targetLang = "vi"
	}
	if _, ok := supportedTargetLangs[targetLang]; !ok {
		return c.Status(fiber.StatusBadRequest).SendString(errorCard(fmt.Sprintf(
			"Ngôn ngữ đích không hỗ trợ: %s. Các ngôn ngữ hỗ trợ: %s",
			html.EscapeString(targetLang),
			strings.Join(supportedTargetLangList(), ", "))))
	}

	if form, err := c.MultipartForm(); err == nil {
		if files := form.File["image"]; len(files) > 0 {
			return h.ocrTranslate(c, userID, mode, sourceLang, targetLang, files)
		}
	}

	text := strings.TrimSpace(c.FormValue("text"))
	if text == "" {
		return c.Status(fiber.StatusBadRequest).SendString(errorCard("Vui lòng nhập văn bản hoặc chọn ảnh cần dịch"))
	}

	var translated string
	var err2 error

	switch mode {
	case "offline":
		if h.translationClient == nil || !h.translationClient.IsConfigured() {
			return c.Status(fiber.StatusBadGateway).SendString(errorCard("Dịch vụ offline chưa được cấu hình"))
		}
		translated, err2 = h.translationClient.Translate(text, sourceLang, targetLang)
	default:
		if h.aiService == nil || !h.aiService.IsConfigured(userID) {
			return c.Status(fiber.StatusBadGateway).SendString(errorCard(`Chưa cấu hình AI provider. <a href="#" hx-get="/api/ai-providers/page" hx-target="#main-area" style="text-decoration:underline">Cấu hình ngay</a>`))
		}
		ctx, cancel := context.WithTimeout(c.Context(), 60*time.Second)
		defer cancel()
		translated, err2 = h.aiService.TranslateText(ctx, userID, text, sourceLang)
	}

	if err2 != nil {
		// Escape: error strings embed upstream response bodies (untrusted).
		return c.Status(fiber.StatusInternalServerError).SendString(errorCard(fmt.Sprintf("Lỗi: %s", html.EscapeString(err2.Error()))))
	}

	h.saveTranslation(userID, sourceLang, mode, "text", text, translated)
	return c.SendString(resultCard(mode, "single", "Văn bản gốc", text, translated))
}

func (h *UtilitiesHandler) ocrTranslate(c *fiber.Ctx, userID uint, mode, sourceLang, targetLang string, files []*multipart.FileHeader) error {
	var cards []string
	var failures []string
	for _, file := range files {
		if file == nil || file.Size <= 0 {
			continue
		}
		card, ferr := h.ocrTranslateOne(c, userID, mode, sourceLang, targetLang, file)
		if ferr != nil {
			name := html.EscapeString(file.Filename)
			failures = append(failures, fmt.Sprintf("%s: %s", name, html.EscapeString(ferr.Message)))
			continue
		}
		cards = append(cards, card)
	}
	if len(cards) == 0 {
		if len(failures) > 0 {
			return c.Status(fiber.StatusMultiStatus).SendString(errorCard("Không xử lý được ảnh nào.<br>" + strings.Join(failures, "<br>")))
		}
		return c.Status(fiber.StatusBadRequest).SendString(errorCard("Vui lòng chọn ảnh cần dịch"))
	}
	if len(failures) > 0 {
		cards = append(cards, fmt.Sprintf(`<div class="card" style="padding:0.75rem 1rem;border:1px solid var(--warning-border);background:var(--warning-subtle)"><p class="text-xs" style="color:var(--warning)"><i aria-hidden='true' class="fas fa-triangle-exclamation mr-1"></i>Một số ảnh bị lỗi:<br>%s</p></div>`, strings.Join(failures, "<br>")))
	}
	return c.SendString(strings.Join(cards, "\n"))
}

func (h *UtilitiesHandler) ocrTranslateOne(c *fiber.Ctx, userID uint, mode, sourceLang, targetLang string, file *multipart.FileHeader) (string, *fiber.Error) {
	src, err := file.Open()
	if err != nil {
		return "", fiber.NewError(fiber.StatusBadRequest, "Không đọc được ảnh")
	}
	defer src.Close()

	imageBytes, err := io.ReadAll(io.LimitReader(src, 10*1024*1024))
	if err != nil {
		return "", fiber.NewError(fiber.StatusBadRequest, "Lỗi đọc ảnh")
	}

	mimeType := file.Header.Get("Content-Type")
	if mimeType == "" {
		switch strings.ToLower(filepath.Ext(file.Filename)) {
		case ".jpg", ".jpeg":
			mimeType = "image/jpeg"
		case ".webp":
			mimeType = "image/webp"
		default:
			mimeType = "image/png"
		}
	}

	var translated string
	var err2 error
	historySource := file.Filename
	sourceLabel := "Ảnh nguồn"

	switch mode {
	case "offline":
		if h.translationClient == nil || !h.translationClient.IsConfigured() {
			return "", fiber.NewError(fiber.StatusBadGateway, "Dịch vụ offline chưa được cấu hình")
		}
		ocrText, ocrErr := h.translationClient.Ocr(imageBytes, sourceLang)
		if ocrErr != nil {
			return "", fiber.NewError(fiber.StatusBadGateway, fmt.Sprintf("Lỗi OCR: %s", html.EscapeString(ocrErr.Error())))
		}
		if strings.TrimSpace(ocrText) == "" {
			return "", fiber.NewError(fiber.StatusUnprocessableEntity, "OCR không nhận diện được chữ trong ảnh. Hãy thử ảnh rõ nét hơn.")
		}
		historySource = ocrText
		sourceLabel = "Văn bản nhận diện (OCR)"
		translated, err2 = h.translationClient.Translate(ocrText, sourceLang, targetLang)
	default:
		if h.aiService == nil || !h.aiService.IsConfigured(userID) {
			return "", fiber.NewError(fiber.StatusBadGateway, `Chưa cấu hình AI provider. <a href="#" hx-get="/api/ai-providers/page" hx-target="#main-area" style="text-decoration:underline">Cấu hình ngay</a>`)
		}
		ctx, cancel := context.WithTimeout(c.Context(), 120*time.Second)
		defer cancel()
		var src string
		src, translated, err2 = h.aiService.OcrTranslate(ctx, userID, base64.StdEncoding.EncodeToString(imageBytes), mimeType, sourceLang)
		if strings.TrimSpace(src) != "" {
			historySource = src
			sourceLabel = "Văn bản nhận diện (OCR)"
		}
	}

	if err2 != nil {
		return "", fiber.NewError(fiber.StatusInternalServerError, fmt.Sprintf("Lỗi: %s", html.EscapeString(err2.Error())))
	}

	if strings.TrimSpace(translated) == "" {
		return "", fiber.NewError(fiber.StatusUnprocessableEntity, "Không trích xuất được nội dung từ ảnh")
	}

	h.saveTranslation(userID, sourceLang, mode, "image", historySource, translated)
	return resultCard(mode, "dual", sourceLabel, historySource, translated), nil
}

func resultCard(mode, layout, sourceLabel, source, translated string) string {
	var panels string
	if layout == "single" {
		panels = `
			<div class="result-panel">
				<div class="result-panel-title">Bản dịch (tiếng Việt)</div>
				<div class="result-text result-translated font-mono" style="font-size:1rem;line-height:1.7;white-space:pre-wrap;word-break:break-word;color:var(--text)">` + html.EscapeString(translated) + `</div>
			</div>`
	} else {
		panels = `
			<div class="result-grid">
				<div class="result-panel">
					<div class="result-panel-title">` + html.EscapeString(sourceLabel) + `</div>
					<div class="result-text result-source font-mono" style="font-size:1rem;line-height:1.7;white-space:pre-wrap;word-break:break-word;color:var(--text-dim)">` + html.EscapeString(source) + `</div>
				</div>
				<div class="result-panel">
					<div class="result-panel-title">Bản dịch (tiếng Việt)</div>
					<div class="result-text result-translated font-mono" style="font-size:1rem;line-height:1.7;white-space:pre-wrap;word-break:break-word;color:var(--text)">` + html.EscapeString(translated) + `</div>
				</div>
			</div>`
	}
	return fmt.Sprintf(`
		<div class="card" style="padding:1.5rem;border:1px solid var(--primary-border)">
			<div class="flex justify-between items-start mb-3">
				<div>
					<h4 class="font-sans text-xs fw-600 text-dim"><i aria-hidden='true' class="fas fa-arrow-right text-primary mr-1"></i>Kết quả dịch</h4>
					<p class="text-dim" style="font-size:0.6875rem;margin-top:0.125rem">Chế độ: <strong>%s</strong></p>
				</div>
				<div class="flex gap-2">
					<button onclick="copyResult(this)" class="btn btn-ghost text-xs" style="padding:0.25rem 0.5rem">
						<i aria-hidden='true' class="fas fa-copy"></i> Sao chép
					</button>
					<button onclick="downloadResult(this)" class="btn btn-ghost text-xs" style="padding:0.25rem 0.5rem">
						<i aria-hidden='true' class="fas fa-download"></i> Tải .txt
					</button>
				</div>
			</div>
			%s
			<script>
				function copyResult(btn) {
					var t = btn.closest('.card').querySelector('.result-translated').textContent;
					navigator.clipboard.writeText(t).then(function(){ showToast('Đã sao chép','success'); });
				}
				function downloadResult(btn) {
					var card = btn.closest('.card');
					var translated = card.querySelector('.result-translated').textContent;
					var srcEl = card.querySelector('.result-source');
					var content = translated;
					if (srcEl && srcEl.textContent.trim()) {
						content = '=== BẢN GỐC ===\n' + srcEl.textContent.trim() + '\n\n=== BẢN DỊCH ===\n' + translated;
					}
					var blob = new Blob([content], {type:'text/plain;charset=utf-8'});
					var a = document.createElement('a');
					a.href = URL.createObjectURL(blob);
					a.download = 'translated.txt';
					a.click();
					URL.revokeObjectURL(a.href);
				}
			</script>
		</div>
	`, mode, panels)
}

func errorCard(msg string) string {
	return fmt.Sprintf(`
		<div class="card" style="padding:1.5rem;border:1px solid var(--error-border)">
			<p class="font-sans text-xs fw-600" style="color:var(--error)"><i aria-hidden='true' class="fas fa-triangle-exclamation mr-1"></i>%s</p>
		</div>
	`, msg)
}

const maxHistoryPerUser = 50

func (h *UtilitiesHandler) saveTranslation(userID uint, sourceLang, mode, inputType, sourceText, resultText string) *models.Translation {
	if strings.TrimSpace(sourceText) == "" || strings.TrimSpace(resultText) == "" {
		return nil
	}
	db := h.db
	if db == nil {
		return nil
	}
	now := time.Now()
	var existing models.Translation
	err := db.Where("user_id = ? AND source_text = ? AND mode = ? AND input_type = ? AND created_at > ?",
		userID, sourceText, mode, inputType, now.Add(-10*time.Minute)).
		Order("created_at DESC").First(&existing).Error
	if err == nil {
		existing.ResultText = resultText
		existing.CreatedAt = now
		if err := db.Save(&existing).Error; err != nil {
			return &existing
		}
		return &existing
	}

	rec := &models.Translation{
		UserID:     userID,
		SourceLang: sourceLang,
		Mode:       mode,
		InputType:  inputType,
		SourceText: sourceText,
		ResultText: resultText,
	}
	if err := db.Create(rec).Error; err != nil {
		return nil
	}
	var oldestToKeep []uint
	db.Model(&models.Translation{}).
		Where("user_id = ?", userID).
		Order("created_at DESC").
		Offset(maxHistoryPerUser).
		Limit(100).
		Pluck("id", &oldestToKeep)
	if len(oldestToKeep) > 0 {
		db.Where("user_id = ? AND id IN ?", userID, oldestToKeep).Delete(&models.Translation{})
	}
	return rec
}

func (h *UtilitiesHandler) GetTranslateHistory(c *fiber.Ctx) error {
	userID := currentUserID(c)
	if h.db == nil {
		return c.SendString(renderHistoryList(nil))
	}
	var items []models.Translation
	if err := h.db.Where("user_id = ?", userID).
		Order("created_at DESC").
		Limit(10).
		Find(&items).Error; err != nil {
		return c.SendString(renderHistoryList(nil))
	}
	return c.SendString(renderHistoryList(items))
}

func (h *UtilitiesHandler) GetTranslateHistoryItem(c *fiber.Ctx) error {
	userID := currentUserID(c)
	id, err := c.ParamsInt("id")
	if err != nil {
		return c.Status(fiber.StatusBadRequest).SendString(errorCard("Không tìm thấy lượt dịch"))
	}
	if h.db == nil {
		return c.SendString(errorCard("Không tìm thấy lượt dịch"))
	}
	var it models.Translation
	if err := h.db.Where("id = ? AND user_id = ?", id, userID).First(&it).Error; err != nil {
		return c.SendString(errorCard("Không tìm thấy lượt dịch"))
	}
	sourceLabel := "Văn bản gốc"
	if it.InputType == "image" {
		sourceLabel = "Văn bản nhận diện (OCR)"
	}
	return c.SendString(resultCard(it.Mode, "dual", sourceLabel, it.SourceText, it.ResultText))
}

func (h *UtilitiesHandler) DeleteTranslateHistoryItem(c *fiber.Ctx) error {
	userID := currentUserID(c)
	id, err := c.ParamsInt("id")
	if err != nil {
		return c.Status(fiber.StatusBadRequest).SendString(renderHistoryList(nil))
	}
	if h.db != nil {
		h.db.Where("id = ? AND user_id = ?", id, userID).Delete(&models.Translation{})
	}
	return h.GetTranslateHistory(c)
}

func (h *UtilitiesHandler) ClearTranslateHistory(c *fiber.Ctx) error {
	userID := currentUserID(c)
	if h.db != nil {
		h.db.Where("user_id = ?", userID).Delete(&models.Translation{})
	}
	return h.GetTranslateHistory(c)
}

func renderHistoryList(items []models.Translation) string {
	if len(items) == 0 {
		return `<p class="text-dim" style="font-size:0.75rem;padding:0.5rem 0">Chưa có lượt dịch nào.</p>`
	}
	var b strings.Builder
	b.WriteString(`<div class="flex-col" style="display:flex;gap:0.25rem">`)
	for _, it := range items {
		modeIcon := "🌐"
		if it.Mode == "offline" {
			modeIcon = "💻"
		}
		typeLabel := "Văn bản"
		if it.InputType == "image" {
			typeLabel = "Ảnh"
		}
		source := truncateForHistory(it.SourceText, 80)
		result := truncateForHistory(it.ResultText, 120)
		when := vnTime(it.CreatedAt).Format("02/01 15:04")
		fmt.Fprintf(&b, `
			<div class="history-item translate-history-row" hx-get="/api/utilities/translate/history/%d" hx-target="#translate-result" hx-swap="innerHTML" style="display:flex;align-items:flex-start;gap:0.75rem;padding:0.75rem 0;border-bottom:1px solid var(--border);cursor:pointer;flex-wrap:wrap">
				<span class="text-dim font-mono" style="font-size:0.6875rem;min-width:4.5rem;flex-shrink:0;padding-top:0.125rem">%s</span>
				<span class="text-dim" style="font-size:0.75rem;flex-shrink:0;padding-top:0.125rem">%s %s</span>
				<div style="flex:1;min-width:0">
					<p class="text-dim" style="font-size:0.75rem;white-space:nowrap;overflow:hidden;text-overflow:ellipsis" title="%s">%s</p>
					<p class="text" style="font-size:0.8125rem;color:var(--text);white-space:nowrap;overflow:hidden;text-overflow:ellipsis" title="%s">%s</p>
				</div>
				<button type="button" class="btn btn-ghost text-xs" style="padding:0.25rem 0.5rem;flex-shrink:0" hx-delete="/api/utilities/translate/history/%d" hx-target="#translate-history-list" hx-swap="innerHTML" hx-confirm="Xóa lượt dịch này?" onclick="event.stopPropagation()" aria-label="Xóa lượt dịch này"><i aria-hidden='true' class="fas fa-trash-can"></i></button>
			</div>`,
			it.ID,
			when,
			modeIcon, typeLabel,
			html.EscapeString(source), html.EscapeString(source),
			html.EscapeString(result), html.EscapeString(result),
			it.ID,
		)
	}
	b.WriteString(`</div>`)
	return b.String()
}

func truncateForHistory(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max]) + "…"
}
