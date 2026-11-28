package handlers

import (
	"cohere-stt-backend/internal/models"
	"cohere-stt-backend/internal/services"
	"fmt"
	"html"
	"strconv"

	"github.com/gofiber/fiber/v2"
)

type AsrConfigHandler struct {
	service *services.AsrConfigService
}

func NewAsrConfigHandler(service *services.AsrConfigService) *AsrConfigHandler {
	return &AsrConfigHandler{service: service}
}

func getUserIDFromLocals(c *fiber.Ctx) uint {
	val := c.Locals("user_id")
	switch v := val.(type) {
	case uint:
		return v
	case float64:
		return uint(v)
	case int:
		return uint(v)
	default:
		return 1
	}
}

func parseIDParam(c *fiber.Ctx) (uint, error) {
	id, err := strconv.Atoi(c.Params("id"))
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("invalid id: %s", c.Params("id"))
	}
	return uint(id), nil
}

func (h *AsrConfigHandler) GetConfigs(c *fiber.Ctx) error {
	userID := getUserIDFromLocals(c)
	configs, err := h.service.GetConfigs(userID)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(configs)
}

func (h *AsrConfigHandler) CreateConfig(c *fiber.Ctx) error {
	userID := getUserIDFromLocals(c)

	config := &services.AsrConfigInput{}
	if err := c.BodyParser(config); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}

	created, err := h.service.CreateConfigFromInput(userID, config)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	if c.Get("HX-Request") != "" {
		return h.GetSettingsPage(c)
	}
	return c.Status(fiber.StatusCreated).JSON(created)
}

func (h *AsrConfigHandler) GetConfig(c *fiber.Ctx) error {
	id, err := parseIDParam(c)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	config, err := h.service.GetConfig(id)
	if err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Config not found"})
	}
	return c.JSON(config)
}

func (h *AsrConfigHandler) UpdateConfig(c *fiber.Ctx) error {
	id, err := parseIDParam(c)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}

	config := &services.AsrConfigInput{}
	if err := c.BodyParser(config); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}

	updated, err := h.service.UpdateConfigFromInput(id, config)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	if c.Get("HX-Request") != "" {
		return h.GetSettingsPage(c)
	}
	return c.JSON(updated)
}

func (h *AsrConfigHandler) DeleteConfig(c *fiber.Ctx) error {
	id, err := parseIDParam(c)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	if err := h.service.DeleteConfig(id); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	if c.Get("HX-Request") != "" {
		return h.GetSettingsPage(c)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *AsrConfigHandler) GetDefaultConfig(c *fiber.Ctx) error {
	userID := getUserIDFromLocals(c)
	config, err := h.service.GetDefaultConfig(userID)
	if err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "No config found"})
	}
	return c.JSON(config)
}

func (h *AsrConfigHandler) SetDefaultConfig(c *fiber.Ctx) error {
	id, err := parseIDParam(c)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	if err := h.service.SetDefault(id); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	if c.Get("HX-Request") != "" {
		return h.GetSettingsPage(c)
	}
	return c.JSON(fiber.Map{"status": "ok"})
}

func (h *AsrConfigHandler) SetDefaultFileConfig(c *fiber.Ctx) error {
	id, err := parseIDParam(c)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	if err := h.service.SetDefaultFile(id); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	if c.Get("HX-Request") != "" {
		return h.GetSettingsPage(c)
	}
	return c.JSON(fiber.Map{"status": "ok"})
}

func (h *AsrConfigHandler) SetDefaultRealtimeConfig(c *fiber.Ctx) error {
	id, err := parseIDParam(c)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	if err := h.service.SetDefaultRealtime(id); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	if c.Get("HX-Request") != "" {
		return h.GetSettingsPage(c)
	}
	return c.JSON(fiber.Map{"status": "ok"})
}

func (h *AsrConfigHandler) ApplyMeetingRoomPreset(c *fiber.Ctx) error {
	userID := getUserIDFromLocals(c)
	cfg, err := h.service.ApplyMeetingRoomPreset(userID)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	if c.Get("HX-Request") != "" {
		return h.GetSettingsPage(c)
	}
	return c.JSON(cfg)
}

func (h *AsrConfigHandler) GetSettingsPage(c *fiber.Ctx) error {
	userID := uint(1)
	if val := c.Locals("user_id"); val != nil {
		userID = uint(val.(float64))
	}

	configs, _ := h.service.GetConfigs(userID)
	defaultConfig, _ := h.service.GetDefaultConfig(userID)
	defaultFileConfig, _ := h.service.GetDefaultFileConfig(userID)
	defaultRealtimeConfig, _ := h.service.GetDefaultRealtimeConfig(userID)

	configRows := ""
	for _, cfg := range configs {
		star := "☆"
		badge := ""
		if defaultConfig != nil && cfg.ID == defaultConfig.ID {
			star = "★"
		}
		if defaultFileConfig != nil && cfg.ID == defaultFileConfig.ID {
			badge += ` <span class="tag tag-sm tag-file">Tệp</span>`
		}
		if defaultRealtimeConfig != nil && cfg.ID == defaultRealtimeConfig.ID {
			badge += ` <span class="tag tag-sm tag-realtime">Realtime</span>`
		}
		configRows += h.renderConfigRow(cfg, star+badge)
	}

	if configRows == "" {
		configRows = `<tr><td colspan="10" class="p-6 text-center font-sans text-base text-dim">Chưa có cấu hình nào. Tạo mới để bắt đầu.</td></tr>`
	}

	html := `
		<div class="p-6 swap-mask">
			<script>
				function applyAsrRecommended(form, speaker) {
					if (!form) return;
					const values = {
						language: 'vi',
						vad_threshold: speaker ? '0.45' : '0.5',
						chunk_size: speaker ? '8.0' : '5.0',
						chunk_overlap: speaker ? '2.0' : '0.4',
						buffer_max_duration: speaker ? '12.0' : '6.0',
						silence_threshold: speaker ? '1.0' : '0.6',
						force_commit_timeout: speaker ? '6.0' : '2.5',
						diarization_interval: speaker ? '15.0' : '8.0',
						diarization_min_audio: speaker ? '10.0' : '5.0',
						diarization_overlap: '6.0',
						dedup_min_ngram: speaker ? '3' : '2',
						dedup_max_ngram: '15'
					};
					Object.entries(values).forEach(([name, value]) => {
						const field = form.querySelector('[name="' + name + '"]');
						if (field) field.value = value;
					});
				const useVad = form.querySelector('[name="use_vad"]');
				const useDedup = form.querySelector('[name="use_dedup"]');
				const useWebRTCNS = form.querySelector('[name="use_webrtc_ns"]');
				const useSpectralGating = form.querySelector('[name="use_spectral_gating"]');
					const useDiarization = form.querySelector('[name="use_diarization"]');
					const usePostProcess = form.querySelector('[name="use_postprocess"]');
					const useDualModel = form.querySelector('[name="use_dual_model"]');
					const dualModelStrategy = form.querySelector('[name="dual_model_strategy"]');
					const postprocessModel = form.querySelector('[name="postprocess_model"]');
				if (useVad) useVad.checked = true;
				if (useDedup) useDedup.checked = true;
				if (useWebRTCNS) useWebRTCNS.checked = false;
				if (useSpectralGating) useSpectralGating.checked = false;
					if (useDiarization) useDiarization.value = speaker ? 'true' : 'false';
					if (usePostProcess) usePostProcess.checked = !!speaker;
					if (useDualModel) useDualModel.checked = false;
  if (dualModelStrategy) dualModelStrategy.value = 'cohere';
					if (postprocessModel) postprocessModel.value = 'tourmii';
				}

				// W10: chọn theo MỤC ĐÍCH. Mỗi preset nói rõ nó vừa đổi những gì, để người dùng học được
				// quan hệ giữa mục đích và các công tắc kỹ thuật mà không phải đọc tài liệu.
				const ASR_PRESETS = {
					'hop-truc-tiep': {
						label: 'Ghi trực tiếp trong cuộc họp',
						note: 'Đã đặt cho ghi trực tiếp: bật VAD và DEDUP, khử ồn cho luồng trực tiếp, ' +
							'tắt nhận ai đang nói (một mic phòng họp), tắt mô hình kép để chạy kịp thời gian thực.',
						values: { language: 'vi', vad_threshold: '0.5', chunk_size: '5.0', chunk_overlap: '0.4',
							buffer_max_duration: '6.0', silence_threshold: '0.6', dedup_min_ngram: '2' },
						toggles: { use_vad: true, use_dedup: true, use_webrtc_ns: true, use_spectral_gating: false,
							use_postprocess: false, use_dual_model: false },
						speaker: 'false'
					},
					'tep-nhieu-nguoi': {
						label: 'Tệp ghi âm — nhiều người nói',
						note: 'Đã đặt cho tệp nhiều người nói: bật nhận ai đang nói, khử ồn cho tệp, ' +
							'chạy thêm một lượt sửa lỗi và nới độ dài đoạn để câu không bị cắt vụn.',
						values: { language: 'vi', vad_threshold: '0.45', chunk_size: '8.0', chunk_overlap: '2.0',
							buffer_max_duration: '12.0', silence_threshold: '1.0', dedup_min_ngram: '3' },
						toggles: { use_vad: true, use_dedup: true, use_webrtc_ns: false, use_spectral_gating: true,
							use_postprocess: true, use_dual_model: false },
						speaker: 'true'
					},
					'tep-mot-nguoi': {
						label: 'Tệp ghi âm — một người nói',
						note: 'Đã đặt cho tệp một người nói: khử ồn cho tệp, tắt nhận ai đang nói, ' +
							'giữ đoạn ngắn để kết quả nhanh.',
						values: { language: 'vi', vad_threshold: '0.5', chunk_size: '5.0', chunk_overlap: '0.4',
							buffer_max_duration: '6.0', silence_threshold: '0.6', dedup_min_ngram: '2' },
						toggles: { use_vad: true, use_dedup: true, use_webrtc_ns: false, use_spectral_gating: true,
							use_postprocess: false, use_dual_model: false },
						speaker: 'false'
					}
				};
				function applyAsrPreset(form, preset) {
					if (!form || !ASR_PRESETS[preset]) return;
					const spec = ASR_PRESETS[preset];
					Object.entries(spec.values).forEach(function (pair) {
						const field = form.querySelector('[name="' + pair[0] + '"]');
						if (field) field.value = pair[1];
					});
					Object.entries(spec.toggles).forEach(function (pair) {
						const field = form.querySelector('[name="' + pair[0] + '"]');
						if (field) field.checked = pair[1];
					});
					const speaker = form.querySelector('[name="use_diarization"]');
					if (speaker) speaker.value = spec.speaker;
					const note = form.querySelector('.asr-preset-note');
					if (note) note.textContent = spec.note;
					// Đánh dấu mục đích đang áp: người dùng thấy mình vừa chọn gì, trình đọc màn hình
					// nghe được trạng thái (aria-pressed) chứ không chỉ thấy đổi màu.
					Array.prototype.forEach.call(form.querySelectorAll('[data-asr-preset]'), function (button) {
						button.setAttribute('aria-pressed', String(button.getAttribute('data-asr-preset') === preset));
					});
				}
			</script>
			<div class="flex-between mb-4">
				<div>
					<h2 class="label flex items-center gap-1">
						<i aria-hidden='true' class="fas fa-microchip text-primary label-sm"></i> Thiết lập ASR
					</h2>
					<p class="font-sans text-sm text-dim mt-1">Cấu hình tham số nhận diện giọng nói</p>
				</div>
				<button hx-get="/api/asr-configs/new" hx-target="#config-form-area" class="btn btn-primary">
					<i aria-hidden='true' class="fas fa-plus"></i> Tạo mới
				</button>
			</div>

			<div id="config-form-area" class="mb-3"></div>

			<div class="card">
				<div class="table-scroll" role="region" aria-label="Cấu hình ASR" tabindex="0"><table class="tactical">
					<thead>
						<tr>
							<th class="th-w-15"></th>
							<th>Tên</th>
							<th>Ngôn ngữ</th>
							<th>VAD</th>
							<th>Tách người nói</th>
							<th>Hai mô hình</th>
							<th>Chiến lược</th>
							<th>Hậu xử lý</th>
							<th>Mô hình</th>
							<th class="text-right">Thao tác</th>
						</tr>
					</thead>
					<tbody id="configs-table">
						` + configRows + `
					</tbody>
				</table></div>
			</div>
		</div>
	`
	return c.SendString(html)
}

func (h *AsrConfigHandler) GetNewConfigForm(c *fiber.Ctx) error {
	html := `
		<div class="card mb-3" x-data="{ open: true }">
			<div class="card-body">
				<div class="card-header px-0 pt-0">
					<span class="card-title"><i aria-hidden='true' class="fas fa-cog text-primary mr-15"></i> Tạo cấu hình mới</span>
					<button aria-label='Đóng' type="button" @click="open = false" class="btn-action btn-hover-text"><i aria-hidden='true' class="fas fa-times text-base"></i></button>
				</div>

				<form hx-post="/api/asr-configs" hx-target="#main-area" class="flex flex-col gap-3">
					
				<div class="mb-2">
					<span class="card-label block mb-1">Bạn dùng cho việc gì?</span>
					<div class="flex items-center gap-2 flex-wrap">
						<button type="button" data-asr-preset="hop-truc-tiep" aria-pressed="false" onclick="applyAsrPreset(this.form, 'hop-truc-tiep')" class="btn btn-ghost text-xs">Ghi trực tiếp trong cuộc họp</button>
						<button type="button" data-asr-preset="tep-nhieu-nguoi" aria-pressed="false" onclick="applyAsrPreset(this.form, 'tep-nhieu-nguoi')" class="btn btn-ghost text-xs">Tệp ghi âm — nhiều người nói</button>
						<button type="button" data-asr-preset="tep-mot-nguoi" aria-pressed="false" onclick="applyAsrPreset(this.form, 'tep-mot-nguoi')" class="btn btn-ghost text-xs">Tệp ghi âm — một người nói</button>
					</div>
					<p class="asr-preset-note text-xs text-dim mt-1" aria-live="polite"></p>
				</div>
<details class="mt-3">
						<summary class="card-label" style="cursor:pointer">⚙ Tuỳ chỉnh nâng cao — công tắc và thông số kỹ thuật (chỉ đổi khi bạn biết mình đang làm gì)</summary>
						<p class="text-xs text-dim mt-2 mb-1">Chọn mục đích ở trên là đủ cho hầu hết trường hợp. Phần dưới đây dành cho người cần tinh chỉnh sâu (VAD, độ dài đoạn, khử ồn, mô hình kép, hậu xử lý).</p>
<div class="preset-bar">
						<div>
							<p class="card-label card-label-text">Preset nhanh</p>
							<p class="preset-desc">Đưa các trường phức tạp về mức khuyến nghị.</p>
						</div>
						<div class="flex gap-1">
														
<button type="button" onclick="applyAsrRecommended(this.form, false)" class="btn btn-ghost text-xs">Ổn định</button>
							<button type="button" onclick="applyAsrRecommended(this.form, true)" class="btn btn-primary text-xs">+ Speaker</button>
						</div>
					</div>
					<div class="grid-2">
						<div>
							<label class="card-label block mb-1">Tên cấu hình</label>
							<input type="text" name="name" value="Cấu hình mới" required class="input">
						</div>
						<div>
							<label class="card-label block mb-1">Ngôn ngữ</label>
							<select name="language" class="input">
								<option value="vi" selected>Tiếng Việt</option>
								<option value="en">English</option>
								<option value="auto">Tự động</option>
							</select>
						</div>
					</div>

					<div class="toggle-grid">
						<div class="flex items-center gap-1">
							<input type="checkbox" name="use_vad" value="true" id="new_use_vad" checked class="checkbox checkbox-primary"> <label for="new_use_vad" class="checkbox-label">VAD</label>
						</div>
						<div class="flex items-center gap-1">
							<input type="checkbox" name="use_dedup" value="true" id="new_use_dedup" checked class="checkbox checkbox-primary"> <label for="new_use_dedup" class="checkbox-label">DEDUP</label>
						</div>
						<div class="flex items-center gap-1">
							<select name="use_diarization" class="input">
								<option value="false" selected>Tắt (A - transcript sạch)</option>
								<option value="true">Bật exclusive (B - có speaker label)</option>
							</select>
							<span class="text-dim text-xs">Mặc định Tắt để transcript không bị cắt giữa từ (đã verify). Bật exclusive khi cần phân biệt người nói.</span>
						</div>
						<div class="flex items-center gap-1">
							<input type="checkbox" name="use_webrtc_ns" value="true" id="new_use_webrtc_ns" class="checkbox checkbox-primary"> <label for="new_use_webrtc_ns" class="checkbox-label">NS realtime</label>
						</div>
						<div class="flex items-center gap-1">
							<input type="checkbox" name="use_spectral_gating" value="true" id="new_use_spectral_gating" class="checkbox checkbox-primary"> <label for="new_use_spectral_gating" class="checkbox-label">NS file</label>
						</div>
						<div class="flex items-center gap-1">
							<input type="checkbox" name="use_postprocess" value="true" id="new_use_postprocess" class="checkbox checkbox-primary"> <label for="new_use_postprocess" class="checkbox-label">Hậu xử lý</label>
						</div>
						<select name="postprocess_model" class="input text-xs select-xs-pad">
							<option value="tourmii">tourmii</option>
							<option value="vibert">vibert</option>
						</select>
						<div class="flex items-center gap-1">
							<input type="checkbox" name="use_dual_model" value="true" id="new_use_dual_model" class="checkbox checkbox-warning"> <label for="new_use_dual_model" class="checkbox-label">Hai mô hình</label>
						</div>
						<select name="dual_model_strategy" class="input text-xs select-xs-pad">
							<option value="cohere">Cohere</option>
							<option value="gipformer">Gipformer</option>
						</select>
					</div>

<div class="param-grid">
					<div>
						<label class="card-label block mb-1">VAD threshold</label>
						<input type="number" name="vad_threshold" value="0.5" step="0.01" min="0.05" max="0.95" class="input">
					</div>
					<div>
						<label class="card-label block mb-1">CHUNK SIZE (s)</label>
						<input type="number" name="chunk_size" value="5.0" step="0.1" min="0.3" max="30" class="input">
					</div>
					<div>
						<label class="card-label block mb-1">Chunk overlap</label>
						<input type="number" name="chunk_overlap" value="0.4" step="0.1" min="0" max="10" class="input">
					</div>
					<div>
						<label class="card-label block mb-1">BUFFER MAX (s)</label>
						<input type="number" name="buffer_max_duration" value="6.0" step="0.5" min="1.0" max="60" class="input">
					</div>
					<div>
						<label class="card-label block mb-1">DIARIZATION OVERLAP (s)</label>
						<input type="number" name="diarization_overlap" value="6.0" step="0.5" min="0" max="30" class="input">
					</div>
					<div>
						<label class="card-label block mb-1">Dedup min ngram</label>
						<input type="number" name="dedup_min_ngram" value="2" step="1" min="1" max="15" class="input">
					</div>
					<div>
						<label class="card-label block mb-1">Silence threshold <span class="tag tag-sm tag-file">Tệp</span></label>
						<input type="number" name="silence_threshold" value="0.6" step="0.1" min="0.1" max="2.0" class="input" title="Chỉ áp dụng cho xử lý tệp — realtime dùng VAD threshold">
					</div>
					<div>
						<label class="card-label block mb-1">Dedup overlap <span class="tag tag-sm tag-file">Tệp</span></label>
						<input type="number" name="dedup_overlap" value="0.5" step="0.1" min="0" max="1" class="input" title="Chỉ áp dụng cho xử lý tệp — realtime dùng CHUNK OVERLAP">
					</div>
				</div>
						<div class="text-xs text-dim mt-2" style="line-height:1.6">
							<p class="mb-1"><strong>VAD</strong> — cắt bỏ khoảng lặng. Bật để hệ thống không tự sinh chữ trong lúc không ai nói. <em>VAD threshold</em> cao hơn thì nhạy với tiếng ồn hơn (dễ tưởng nhầm là có tiếng nói), thấp hơn thì bỏ qua tiếng nói nhỏ.</p>
							<p class="mb-1"><strong>CHUNK SIZE / Chunk overlap</strong> — độ dài mỗi đoạn gửi cho mô hình và phần chồng lấn giữa hai đoạn. Chồng lấn giúp không mất chữ ở ranh giới đoạn nhưng làm mô hình đọc lặp, nên phải đi kèm DEDUP.</p>
							<p class="mb-1"><strong>DEDUP</strong> — bỏ câu bị lặp do các đoạn chồng nhau. <em>Dedup min ngram</em> là số từ tối thiểu để coi một câu là lặp.</p>
							<p class="mb-1"><strong>BUFFER MAX</strong> — chờ tối đa bao lâu trước khi chốt một đoạn, dùng khi người nói ngắt quãng nhiều.</p>
							<p class="mb-1"><strong>NS realtime / NS file</strong> — khử ồn cho luồng ghi trực tiếp / cho tệp ghi âm sẵn.</p>
							<p class="mb-1"><strong>POST + postprocess_model</strong> — chạy thêm một lượt sửa lỗi sau khi đã nhận dạng xong; chậm hơn nhưng sạch lỗi hơn.</p>
							<p class="mb-1"><strong>DUAL + dual_model_strategy</strong> — hai mô hình đọc song song rồi lấy câu tốt hơn: chậm hơn đáng kể, chỉ nên bật khi phần khó cần chính xác cao. Chiến lược chọn mô hình nào làm bản gốc (Cohere hay Gipformer).</p>
							<p class="mb-1"><strong>Silence threshold / Diarization overlap / Dedup overlap</strong> — ngưỡng im lặng và độ chồng lấn khi chia đoạn cho nhận ai đang nói / cho việc bỏ câu lặp. Chỉ áp dụng cho xử lý tệp; luồng trực tiếp dùng VAD và Chunk overlap.</p>
						</div>
						</details>

				<div class="border-t pt-3">
					<label class="card-label block mb-1">Cụm từ ưu tiên (Phrase list) <span class="text-dim" style="font-weight:400">— tên riêng/thuật ngữ hay sai; sửa hậu kỳ cho CẢ ghi âm trực tiếp LẪN tệp tải lên (không bias mô hình)</span></label>
					<div class="phrase-chip-input" id="new_phrase_input_wrap">
						<div class="attendee-roster" id="new_phrase_chips"></div>
						<input type="text" id="new_phrase_input" placeholder="Nhập tên riêng, thuật ngữ... Enter hoặc , để tạo" class="input" style="border:none;box-shadow:none;padding:0.25rem 0;">
						<input type="hidden" name="phrase_list" id="new_phrase_hidden" value="">
					</div>
					<p class="text-dim text-xs mt-1">Tối đa 50 cụm, mỗi cụm ≤20 ký tự. Ví dụ: tên viết tắt <span class="tag tag-sm">→</span> sửa cách đọc sai</p>
					<div class="flex gap-1 mt-1"><button type="button" onclick="document.getElementById('new_phrase_input').value='';document.getElementById('new_phrase_hidden').value='';document.getElementById('new_phrase_chips').innerHTML=''" class="btn btn-ghost text-xs">Xóa hết</button><label class="btn btn-ghost text-xs" style="cursor:pointer"><input type="file" accept=".txt" style="display:none" onchange="importPhraseFile(this,'new')"> Nhập .txt</label></div>
				</div>

					<div class="defaults-row">
						<div class="flex items-center gap-1">
							<input type="checkbox" name="is_default_file" value="true" id="new_is_default_file" class="checkbox checkbox-green"> <label for="new_is_default_file" class="checkbox-label">Mặc định tệp</label>
						</div>
						<div class="flex items-center gap-1">
							<input type="checkbox" name="is_default_realtime" value="true" id="new_is_default_realtime" class="checkbox checkbox-primary"> <label for="new_is_default_realtime" class="checkbox-label">Mặc định realtime</label>
						</div>
						<div class="flex items-center gap-1">
							<input type="checkbox" name="is_default" value="true" id="new_is_default" class="checkbox checkbox-primary"> <label for="new_is_default" class="checkbox-label">Mặc định cũ</label>
						</div>
					</div>

				<div class="form-action-row">
					<button type="button" hx-get="/api/asr-configs/page" hx-target="#main-area" class="btn btn-ghost flex-1 justify-center">Hủy</button>
					<button type="submit" class="btn btn-primary flex-1 justify-center"><i aria-hidden='true' class="fas fa-save mr-1"></i> Lưu</button>
				</div>
			</form>
			<script>initPhraseChips('new')</script>
		</div>
	</div>
	`
	return c.SendString(html)
}

func (h *AsrConfigHandler) renderConfigRow(cfg interface{}, star string) string {
	return `<tr>
			<td class="td-cell td-name-cell">` + star + `</td>
		<td class="td-cell">
			<p class="tr-name">` + h.getFieldString(cfg, "Name") + `</p>
		</td>
		<td class="td-cell">
			<span class="tag">` + h.getFieldString(cfg, "Language") + `</span>
		</td>
		<td class="td-cell">
			<span class="` + h.getBoolClass(cfg, "UseVAD") + ` text-xs">` + h.getBoolText(cfg, "UseVAD") + `</span>
		</td>
		<td class="td-cell">
			<span class="` + h.getBoolClass(cfg, "UseDiarization") + ` text-xs">` + h.getBoolText(cfg, "UseDiarization") + `</span>
		</td>
		<td class="td-cell">
			<span class="` + h.getBoolClass(cfg, "UseDualModel") + ` text-xs">` + h.getBoolText(cfg, "UseDualModel") + `</span>
		</td>
		<td class="td-cell">
			<span class="text-warning-mono text-xs">` + html.EscapeString(h.getFieldString(cfg, "DualModelStrategy")) + `</span>
		</td>
		<td class="td-cell">
			<span class="` + h.getBoolClass(cfg, "UsePostProcess") + ` text-xs">` + h.getBoolText(cfg, "UsePostProcess") + `</span>
		</td>
		<td class="td-cell">
			<span class="text-primary-mono text-xs">` + html.EscapeString(h.getFieldString(cfg, "PostprocessModel")) + `</span>
		</td>
		<td class="td-cell text-right">
			<div class="tr-actions">
				<button hx-post="/api/asr-configs/` + h.getFieldString(cfg, "ID") + `/default-file" hx-target="#main-area" class="btn-icon-sm btn-green-outline" title="Đặt làm mặc định cho tệp">
					<i aria-hidden='true' class="fas fa-file"></i>
				</button>
				<button hx-post="/api/asr-configs/` + h.getFieldString(cfg, "ID") + `/default-realtime" hx-target="#main-area" class="btn-icon-sm btn-primary-outline" title="Đặt làm mặc định cho realtime">
					<i aria-hidden='true' class="fas fa-microphone"></i>
				</button>
				<button aria-label='Sửa' hx-get="/api/asr-configs/` + h.getFieldString(cfg, "ID") + `/edit" hx-target="#config-form-area" class="btn-icon-sm btn-no-border btn-hover-primary">
					<i aria-hidden='true' class="fas fa-edit text-xs"></i>
				</button>
				<button aria-label='Xóa' hx-delete="/api/asr-configs/` + h.getFieldString(cfg, "ID") + `" hx-target="#main-area" hx-confirm="Xóa cấu hình này?" class="btn-icon-sm btn-no-border btn-hover-danger">
					<i aria-hidden='true' class="fas fa-trash text-xs"></i>
				</button>
			</div>
		</td>
	</tr>`
}

func (h *AsrConfigHandler) getFieldString(v interface{}, field string) string {
	cfg, ok := h.asConfig(v)
	if !ok {
		return ""
	}

	switch field {
	case "ID":
		return strconv.Itoa(int(cfg.ID))
	case "Name":
		return html.EscapeString(cfg.Name)
	case "Language":
		return html.EscapeString(cfg.Language)
	case "DualModelStrategy":
		return html.EscapeString(cfg.DualModelStrategy)
	case "PostprocessModel":
		return html.EscapeString(cfg.PostprocessModel)
	default:
		return ""
	}
}

func (h *AsrConfigHandler) getBoolClass(v interface{}, field string) string {
	if h.getBoolValue(v, field) {
		return "tag tag-primary"
	}
	return "tag"
}

func (h *AsrConfigHandler) getBoolText(v interface{}, field string) string {
	if h.getBoolValue(v, field) {
		return "ON"
	}
	return "OFF"
}

func (h *AsrConfigHandler) getBoolValue(v interface{}, field string) bool {
	cfg, ok := h.asConfig(v)
	if !ok {
		return false
	}

	switch field {
	case "UseVAD":
		return cfg.UseVAD
	case "UseDedup":
		return cfg.UseDedup
	case "UseEnhancement":
		return cfg.UseEnhancement
	case "UseWebRTCNS":
		return cfg.UseWebRTCNS
	case "UseSpectralGating":
		return cfg.UseSpectralGating
	case "UseDiarization":
		return cfg.UseDiarization
	case "UsePostProcess":
		return cfg.UsePostProcess
	case "UseDualModel":
		return cfg.UseDualModel
	case "IsDefault":
		return cfg.IsDefault
	case "IsDefaultFile":
		return cfg.IsDefaultFile
	case "IsDefaultRealtime":
		return cfg.IsDefaultRealtime
	default:
		return false
	}
}

func (h *AsrConfigHandler) asConfig(v interface{}) (models.UserAsrConfig, bool) {
	switch cfg := v.(type) {
	case models.UserAsrConfig:
		return cfg, true
	case *models.UserAsrConfig:
		if cfg != nil {
			return *cfg, true
		}
	}
	return models.UserAsrConfig{}, false
}

func (h *AsrConfigHandler) GetEditConfigForm(c *fiber.Ctx) error {
	id, _ := strconv.Atoi(c.Params("id"))
	config, err := h.service.GetConfig(uint(id))
	if err != nil {
		return c.SendString(`<div class="error-message">Không tìm thấy cấu hình</div>`)
	}

	html := `
		<div class="card mb-3">
			<div class="card-body">
				<div class="card-header px-0 pt-0">
					<span class="card-title"><i aria-hidden='true' class="fas fa-edit text-primary mr-15"></i> Chỉnh sửa cấu hình</span>
				</div>

				<form hx-put="/api/asr-configs/` + strconv.Itoa(int(config.ID)) + `" hx-target="#main-area" class="flex flex-col gap-3">` + "\n" +
		`								<div class="mb-2">
					<span class="card-label block mb-1">Bạn dùng cho việc gì?</span>
					<div class="flex items-center gap-2 flex-wrap">
						<button type="button" data-asr-preset="hop-truc-tiep" aria-pressed="false" onclick="applyAsrPreset(this.form, 'hop-truc-tiep')" class="btn btn-ghost text-xs">Ghi trực tiếp trong cuộc họp</button>
						<button type="button" data-asr-preset="tep-nhieu-nguoi" aria-pressed="false" onclick="applyAsrPreset(this.form, 'tep-nhieu-nguoi')" class="btn btn-ghost text-xs">Tệp ghi âm — nhiều người nói</button>
						<button type="button" data-asr-preset="tep-mot-nguoi" aria-pressed="false" onclick="applyAsrPreset(this.form, 'tep-mot-nguoi')" class="btn btn-ghost text-xs">Tệp ghi âm — một người nói</button>
					</div>
					<p class="asr-preset-note text-xs text-dim mt-1" aria-live="polite"></p>
				</div>
<details class="mt-3">
						<summary class="card-label" style="cursor:pointer">⚙ Tuỳ chỉnh nâng cao — công tắc và thông số kỹ thuật (chỉ đổi khi bạn biết mình đang làm gì)</summary>
						<p class="text-xs text-dim mt-2 mb-1">Chọn mục đích ở trên là đủ cho hầu hết trường hợp. Phần dưới đây dành cho người cần tinh chỉnh sâu (VAD, độ dài đoạn, khử ồn, mô hình kép, hậu xử lý).</p>
<div class="preset-bar">
					<div>
						<p class="card-label card-label-text">Preset nhanh</p>
						<p class="preset-desc">Reset các tham số phức tạp về mức khuyến nghị.</p>
					</div>
					<div class="flex gap-1">
													<button type="button" onclick="applyAsrRecommended(this.form, false)" class="btn btn-ghost text-xs">Ổn định</button>
						<button type="button" onclick="applyAsrRecommended(this.form, true)" class="btn btn-primary text-xs">+ Người nói</button>
						<button type="button" hx-post="/api/asr-configs/preset-meeting-room" hx-target="#main-area" class="btn btn-ghost text-xs">Phòng họp</button>
					</div>
				</div>
				<div class="grid-2">
					<div>
						<label class="card-label block mb-1">Tên cấu hình</label>
						<input type="text" name="name" value="` + html.EscapeString(config.Name) + `" required class="input">
					</div>
					<div>
						<label class="card-label block mb-1">Ngôn ngữ</label>
						<select name="language" class="input">
							<option value="vi"` + h.selected(config.Language, "vi") + `>Tiếng Việt</option>
							<option value="en"` + h.selected(config.Language, "en") + `>English</option>
							<option value="auto"` + h.selected(config.Language, "auto") + `>Tự động</option>
						</select>
					</div>
				</div>

				<div class="toggle-grid">
					<div class="flex items-center gap-1">
						<input type="checkbox" name="use_vad" value="true" id="edit_use_vad" ` + h.checked(config.UseVAD) + ` class="checkbox checkbox-primary"> <label for="edit_use_vad" class="checkbox-label">VAD</label>
					</div>
					<div class="flex items-center gap-1">
						<input type="checkbox" name="use_dedup" value="true" id="edit_use_dedup" ` + h.checked(config.UseDedup) + ` class="checkbox checkbox-primary"> <label for="edit_use_dedup" class="checkbox-label">DEDUP</label>
					</div>
<div class="flex items-center gap-1">
							<select name="use_diarization" class="input">
								<option value="false"` + h.selected(strconv.FormatBool(config.UseDiarization), "false") + `>Tắt (A - transcript sạch)</option>
								<option value="true"` + h.selected(strconv.FormatBool(config.UseDiarization), "true") + `>Bật exclusive (B - có speaker label)</option>
							</select>
							<span class="text-dim text-xs">Mặc định Tắt để transcript không bị cắt giữa từ (đã verify). Bật exclusive khi cần phân biệt người nói.</span>
						</div>
					<div class="flex items-center gap-1">
						<input type="checkbox" name="use_webrtc_ns" value="true" id="edit_use_webrtc_ns" ` + h.checked(config.UseWebRTCNS) + ` class="checkbox checkbox-primary"> <label for="edit_use_webrtc_ns" class="checkbox-label">NS realtime</label>
					</div>
					<div class="flex items-center gap-1">
						<input type="checkbox" name="use_spectral_gating" value="true" id="edit_use_spectral_gating" ` + h.checked(config.UseSpectralGating) + ` class="checkbox checkbox-primary"> <label for="edit_use_spectral_gating" class="checkbox-label">NS file</label>
					</div>
					<div class="flex items-center gap-1">
						<input type="checkbox" name="use_postprocess" value="true" id="edit_use_postprocess" ` + h.checked(config.UsePostProcess) + ` class="checkbox checkbox-primary"> <label for="edit_use_postprocess" class="checkbox-label">Hậu xử lý</label>
					</div>
					<select name="postprocess_model" class="input text-xs select-xs-pad">
						<option value="tourmii"` + h.selected(config.PostprocessModel, "tourmii") + `>tourmii</option>
						<option value="vibert"` + h.selected(config.PostprocessModel, "vibert") + `>vibert</option>
					</select>
					<div class="flex items-center gap-1">
						<input type="checkbox" name="use_dual_model" value="true" id="edit_use_dual_model" ` + h.checked(config.UseDualModel) + ` class="checkbox checkbox-warning"> <label for="edit_use_dual_model" class="checkbox-label">Hai mô hình</label>
					</div>
					<select name="dual_model_strategy" class="input text-xs select-xs-pad">
						<option value="cohere"` + h.selected(config.DualModelStrategy, "cohere") + `>Cohere</option>
						<option value="gipformer"` + h.selected(config.DualModelStrategy, "gipformer") + `>Gipformer</option>
					</select>
				</div>

<div class="param-grid">
					<div>
						<label class="card-label block mb-1">VAD threshold</label>
						<input type="number" name="vad_threshold" value="` + strconv.FormatFloat(config.VadThreshold, 'f', 2, 64) + `" step="0.01" min="0.05" max="0.95" class="input">
					</div>
					<div>
						<label class="card-label block mb-1">CHUNK SIZE (s)</label>
						<input type="number" name="chunk_size" value="` + strconv.FormatFloat(config.ChunkSize, 'f', 1, 64) + `" step="0.1" min="0.3" max="30" class="input">
					</div>
					<div>
						<label class="card-label block mb-1">Chunk overlap</label>
						<input type="number" name="chunk_overlap" value="` + strconv.FormatFloat(config.ChunkOverlap, 'f', 1, 64) + `" step="0.1" min="0" max="10" class="input">
					</div>
					<div>
						<label class="card-label block mb-1">BUFFER MAX (s)</label>
						<input type="number" name="buffer_max_duration" value="` + strconv.FormatFloat(config.BufferMaxDuration, 'f', 1, 64) + `" step="0.5" min="1.0" max="60" class="input">
					</div>
					<div>
						<label class="card-label block mb-1">DIARIZATION OVERLAP (s)</label>
						<input type="number" name="diarization_overlap" value="` + strconv.FormatFloat(config.DiarizationOverlap, 'f', 1, 64) + `" step="0.5" min="0" max="30" class="input">
					</div>
					<div>
						<label class="card-label block mb-1">Dedup min ngram</label>
						<input type="number" name="dedup_min_ngram" value="` + strconv.Itoa(config.DedupMinNgram) + `" step="1" min="1" max="15" class="input">
					</div>
					<div>
						<label class="card-label block mb-1">Silence threshold <span class="tag tag-sm tag-file">Tệp</span></label>
						<input type="number" name="silence_threshold" value="` + strconv.FormatFloat(config.SilenceThreshold, 'f', 1, 64) + `" step="0.1" min="0.1" max="2.0" class="input" title="Chỉ áp dụng cho xử lý tệp — realtime dùng VAD threshold">
					</div>
					<div>
						<label class="card-label block mb-1">Dedup overlap <span class="tag tag-sm tag-file">Tệp</span></label>
						<input type="number" name="dedup_overlap" value="` + strconv.FormatFloat(config.DedupOverlap, 'f', 1, 64) + `" step="0.1" min="0" max="1" class="input" title="Chỉ áp dụng cho xử lý tệp — realtime dùng CHUNK OVERLAP">
					</div>
				</div>
<div class="text-xs text-dim mt-2" style="line-height:1.6">
							<p class="mb-1"><strong>VAD</strong> — cắt bỏ khoảng lặng. Bật để hệ thống không tự sinh chữ trong lúc không ai nói. <em>VAD threshold</em> cao hơn thì nhạy với tiếng ồn hơn (dễ tưởng nhầm là có tiếng nói), thấp hơn thì bỏ qua tiếng nói nhỏ.</p>
							<p class="mb-1"><strong>CHUNK SIZE / Chunk overlap</strong> — độ dài mỗi đoạn gửi cho mô hình và phần chồng lấn giữa hai đoạn. Chồng lấn giúp không mất chữ ở ranh giới đoạn nhưng làm mô hình đọc lặp, nên phải đi kèm DEDUP.</p>
							<p class="mb-1"><strong>DEDUP</strong> — bỏ câu bị lặp do các đoạn chồng nhau. <em>Dedup min ngram</em> là số từ tối thiểu để coi một câu là lặp.</p>
							<p class="mb-1"><strong>BUFFER MAX</strong> — chờ tối đa bao lâu trước khi chốt một đoạn, dùng khi người nói ngắt quãng nhiều.</p>
							<p class="mb-1"><strong>NS realtime / NS file</strong> — khử ồn cho luồng ghi trực tiếp / cho tệp ghi âm sẵn.</p>
							<p class="mb-1"><strong>POST + postprocess_model</strong> — chạy thêm một lượt sửa lỗi sau khi đã nhận dạng xong; chậm hơn nhưng sạch lỗi hơn.</p>
							<p class="mb-1"><strong>DUAL + dual_model_strategy</strong> — hai mô hình đọc song song rồi lấy câu tốt hơn: chậm hơn đáng kể, chỉ nên bật khi phần khó cần chính xác cao. Chiến lược chọn mô hình nào làm bản gốc (Cohere hay Gipformer).</p>
							<p class="mb-1"><strong>Silence threshold / Diarization overlap / Dedup overlap</strong> — ngưỡng im lặng và độ chồng lấn khi chia đoạn cho nhận ai đang nói / cho việc bỏ câu lặp. Chỉ áp dụng cho xử lý tệp; luồng trực tiếp dùng VAD và Chunk overlap.</p>
						</div>
						</details>

				<div class="border-t pt-3">
					<label class="card-label block mb-1">Cụm từ ưu tiên (Phrase list) <span class="text-dim" style="font-weight:400">— tên riêng/thuật ngữ hay sai; sửa hậu kỳ cho CẢ ghi âm trực tiếp LẪN tệp tải lên (không bias mô hình)</span></label>
					<div class="phrase-chip-input" id="edit_phrase_input_wrap">
						<div class="attendee-roster" id="edit_phrase_chips"></div>
						<input type="text" id="edit_phrase_input" placeholder="Nhập tên riêng, thuật ngữ... Enter hoặc , để tạo" class="input" style="border:none;box-shadow:none;padding:0.25rem 0;">
						<input type="hidden" name="phrase_list" id="edit_phrase_hidden" value="` + html.EscapeString(config.PhraseList) + `">
					</div>
					<p class="text-dim text-xs mt-1">Tối đa 50 cụm, mỗi cụm ≤20 ký tự. Ví dụ: tên viết tắt <span class="tag tag-sm">→</span> sửa cách đọc sai</p>
					<div class="flex gap-1 mt-1"><button type="button" onclick="document.getElementById('edit_phrase_input').value='';document.getElementById('edit_phrase_hidden').value='';document.getElementById('edit_phrase_chips').innerHTML=''" class="btn btn-ghost text-xs">Xóa hết</button><label class="btn btn-ghost text-xs" style="cursor:pointer"><input type="file" accept=".txt" style="display:none" onchange="importPhraseFile(this,'edit')"> Nhập .txt</label></div>
				</div>

				<div class="defaults-row">
					<div class="flex items-center gap-1">
						<input type="checkbox" name="is_default_file" value="true" id="edit_is_default_file" ` + h.checked(config.IsDefaultFile) + ` class="checkbox checkbox-green"> <label for="edit_is_default_file" class="checkbox-label">Mặc định tệp</label>
					</div>
					<div class="flex items-center gap-1">
						<input type="checkbox" name="is_default_realtime" value="true" id="edit_is_default_realtime" ` + h.checked(config.IsDefaultRealtime) + ` class="checkbox checkbox-primary"> <label for="edit_is_default_realtime" class="checkbox-label">Mặc định realtime</label>
					</div>
					<div class="flex items-center gap-1">
						<input type="checkbox" name="is_default" value="true" id="edit_is_default" ` + h.checked(config.IsDefault) + ` class="checkbox checkbox-primary"> <label for="edit_is_default" class="checkbox-label">Mặc định cũ</label>
					</div>
				</div>

				<div class="form-action-row">
					<button type="button" hx-get="/api/asr-configs/page" hx-target="#main-area" class="btn btn-ghost flex-1 justify-center">Hủy</button>
					<button type="submit" class="btn btn-primary flex-1 justify-center"><i aria-hidden='true' class="fas fa-save mr-1"></i> Cập nhật</button>
				</div>
			</form>
			<script>initPhraseChips('edit');(function(){var h=document.getElementById('edit_phrase_hidden');if(h&&h.value){var t=h.value.split(',');var c=document.getElementById('edit_phrase_chips');var w=document.getElementById('edit_phrase_input_wrap');t.forEach(function(s){if(s.trim()&&w&&w.addChip)w.addChip(s);});}})()</script>
		</div>
	</div>
	`
	return c.SendString(html)
}

func (h *AsrConfigHandler) selected(current, value string) string {
	if current == value {
		return " selected"
	}
	return ""
}

func (h *AsrConfigHandler) checked(val bool) string {
	if val {
		return " checked"
	}
	return ""
}
