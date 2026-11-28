package handlers

import (
	"cohere-stt-backend/internal/models"
	"cohere-stt-backend/internal/services"
	"context"
	"fmt"
	"html"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
)

type AIProviderHandler struct {
	service *services.AIProviderService
}

func NewAIProviderHandler(service *services.AIProviderService) *AIProviderHandler {
	return &AIProviderHandler{service: service}
}

func (h *AIProviderHandler) GetSettingsPage(c *fiber.Ctx) error {
	userID := currentUserID(c)
	providers, _ := h.service.GetProviders(userID)

	rows := ""
	for _, provider := range providers {
		rows += h.renderProviderRow(provider)
	}
	if rows == "" {
		rows = `<tr><td colspan="6" class="p-6 text-center font-sans text-base text-dim">Chưa có nhà cung cấp AI nào. Thêm một kết nối tương thích OpenAI để bật tóm tắt.</td></tr>`
	}

	return c.SendString(fmt.Sprintf(`
		<div class="p-6 swap-mask">
			<h1 class="sr-only">Cấu hình AI tóm tắt</h1>
			<div class="flex items-start justify-between mb-4 gap-3">
				<div>
					<h2 class="label flex items-center gap-1">
						<i aria-hidden='true' class="fas fa-brain text-primary label-sm"></i> Cấu hình AI tóm tắt
					</h2>
					<p class="font-sans text-sm text-dim mt-1">Kết nối OpenAI-compatible: Base URL, API key và model.</p>
				</div>
				<button hx-get="/api/ai-providers/new" hx-target="#ai-provider-form-area" class="btn btn-primary">
					<i aria-hidden='true' class="fas fa-plus"></i> Thêm nhà cung cấp
				</button>
			</div>

			<div id="ai-provider-form-area" class="mb-3"></div>
			<div id="ai-provider-test-global" class="mb-3"></div>

			<div class="card">
				<div class="table-scroll" role="region" aria-label="Kết nối AI" tabindex="0"><table class="tactical">
					<thead>
						<tr>
							<th>Tên</th>
							<th>Base URL</th>
							<th>Mô hình</th>
							<th>Khoá API</th>
							<th>Trạng thái</th>
							<th class="text-right">Thao tác</th>
						</tr>
					</thead>
					<tbody>%s</tbody>
				</table></div>
			</div>
		</div>
	`, rows))
}

func (h *AIProviderHandler) GetNewProviderForm(c *fiber.Ctx) error {
	return c.SendString(h.renderProviderForm(nil, "/api/ai-providers", "post", "Thêm AI provider"))
}

func (h *AIProviderHandler) GetEditProviderForm(c *fiber.Ctx) error {
	userID := currentUserID(c)
	id, _ := strconv.Atoi(c.Params("id"))
	provider, err := h.service.GetProvider(userID, uint(id))
	if err != nil {
		return c.Status(fiber.StatusNotFound).SendString(`<div class="alert-error font-sans">Không tìm thấy provider.</div>`)
	}
	return c.SendString(h.renderProviderForm(provider, fmt.Sprintf("/api/ai-providers/%d", provider.ID), "put", "Sửa AI provider"))
}

func (h *AIProviderHandler) CreateProvider(c *fiber.Ctx) error {
	userID := currentUserID(c)
	input, err := parseAIProviderInput(c)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	if input.BaseURL == "" || input.APIKey == "" || input.Model == "" {
		return c.Status(fiber.StatusBadRequest).SendString(`<div class="alert-error">Cần nhập đủ Base URL, API key và model.</div>`)
	}
	if !services.ValidateAIBaseURL(input.BaseURL) {
		return c.Status(fiber.StatusBadRequest).SendString(`<div class="alert-error">Base URL không hợp lệ.</div>`)
	}
	if _, err := h.service.CreateProvider(userID, input); err != nil {
		return c.Status(fiber.StatusInternalServerError).SendString(html.EscapeString(err.Error()))
	}
	return h.GetSettingsPage(c)
}

func (h *AIProviderHandler) UpdateProvider(c *fiber.Ctx) error {
	userID := currentUserID(c)
	id, _ := strconv.Atoi(c.Params("id"))
	input, err := parseAIProviderInput(c)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	if input.BaseURL == "" || input.Model == "" {
		return c.Status(fiber.StatusBadRequest).SendString(`<div class="alert-error">Cần nhập Base URL và model.</div>`)
	}
	if !services.ValidateAIBaseURL(input.BaseURL) {
		return c.Status(fiber.StatusBadRequest).SendString(`<div class="alert-error">Base URL không hợp lệ.</div>`)
	}
	if _, err := h.service.UpdateProvider(userID, uint(id), input); err != nil {
		return c.Status(fiber.StatusInternalServerError).SendString(html.EscapeString(err.Error()))
	}
	return h.GetSettingsPage(c)
}

func (h *AIProviderHandler) DeleteProvider(c *fiber.Ctx) error {
	userID := currentUserID(c)
	id, _ := strconv.Atoi(c.Params("id"))
	if err := h.service.DeleteProvider(userID, uint(id)); err != nil {
		return c.Status(fiber.StatusInternalServerError).SendString(html.EscapeString(err.Error()))
	}
	return h.GetSettingsPage(c)
}

func (h *AIProviderHandler) SetDefaultProvider(c *fiber.Ctx) error {
	userID := currentUserID(c)
	id, _ := strconv.Atoi(c.Params("id"))
	if err := h.service.SetDefault(userID, uint(id)); err != nil {
		return c.Status(fiber.StatusInternalServerError).SendString(html.EscapeString(err.Error()))
	}
	return h.GetSettingsPage(c)
}

func (h *AIProviderHandler) TestSavedProvider(c *fiber.Ctx) error {
	userID := currentUserID(c)
	id, _ := strconv.Atoi(c.Params("id"))
	provider, err := h.service.GetProvider(userID, uint(id))
	if err != nil {
		return c.Status(fiber.StatusNotFound).SendString(renderAIProviderTestError("Không tìm thấy provider."))
	}
	return h.runProviderTest(c, provider)
}

func (h *AIProviderHandler) TestProviderForm(c *fiber.Ctx) error {
	userID := currentUserID(c)
	input, err := parseAIProviderInput(c)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).SendString(renderAIProviderTestError(err.Error()))
	}

	apiKey := input.APIKey
	providerID, _ := strconv.Atoi(c.FormValue("provider_id"))
	if apiKey == "" && providerID > 0 {
		if saved, err := h.service.GetProvider(userID, uint(providerID)); err == nil {
			apiKey = saved.APIKey
		}
	}

	provider := &models.AIProviderConfig{
		UserID:    userID,
		Name:      input.Name,
		BaseURL:   input.BaseURL,
		APIKey:    apiKey,
		Model:     input.Model,
		IsEnabled: true,
	}
	return h.runProviderTest(c, provider)
}

func parseAIProviderInput(c *fiber.Ctx) (*services.AIProviderInput, error) {
	input := &services.AIProviderInput{}
	if err := c.BodyParser(input); err != nil {
		return nil, err
	}

	if value := c.FormValue("name"); value != "" {
		input.Name = value
	}
	if value := c.FormValue("base_url"); value != "" {
		input.BaseURL = value
	}
	if value := c.FormValue("api_key"); value != "" {
		input.APIKey = value
	}
	if value := c.FormValue("model"); value != "" {
		input.Model = value
	}
	if value := c.FormValue("context_tokens"); value != "" {
		if parsed, err := strconv.Atoi(strings.TrimSpace(value)); err == nil && parsed > 0 {
			input.ContextTokens = parsed
		}
	}
	contentType := strings.ToLower(c.Get("Content-Type"))
	if strings.Contains(contentType, "form") {
		input.IsDefault = checkboxValue(c.FormValue("is_default"))
		input.IsEnabled = checkboxValue(c.FormValue("is_enabled"))
		// Biểu mẫu luôn gửi đủ 4 ô: KHÔNG tick nghĩa là người dùng xác nhận "chưa xác minh"
		// ⇒ hạ cấp an toàn, chứ không phải "bỏ qua trường này".
		input.SupportsJSONSchema = boolPointer(checkboxValue(c.FormValue("supports_json_schema")))
		input.SupportsJSONObject = boolPointer(checkboxValue(c.FormValue("supports_json_object")))
		input.SupportsStreaming = boolPointer(checkboxValue(c.FormValue("supports_streaming")))
		input.SupportsVision = boolPointer(checkboxValue(c.FormValue("supports_vision")))
	}

	normalizeAIProviderInput(input)
	return input, nil
}

// boolPointer — con trỏ tới giá trị bool (để phân biệt "không gửi" với "gửi false").
func boolPointer(value bool) *bool { return &value }

func checkboxValue(value string) bool {
	value = strings.ToLower(strings.TrimSpace(value))
	return value == "true" || value == "on" || value == "1"
}

func (h *AIProviderHandler) runProviderTest(c *fiber.Ctx, provider *models.AIProviderConfig) error {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	result, err := h.service.TestProvider(ctx, provider)
	if err != nil {
		return c.SendString(renderAIProviderTestError(err.Error()))
	}
	return c.SendString(renderAIProviderTestSuccess(result))
}

func (h *AIProviderHandler) renderProviderRow(provider models.AIProviderConfig) string {
	defaultBadge := ""
	if provider.IsDefault {
		defaultBadge = fmt.Sprintf(` <span class="tag tag-primary text-xs">%s</span>`, "Mặc định")
	}
	status := `<span class="text-dim text-sm">Tắt</span>`
	if provider.IsEnabled {
		status = `<span class="text-primary text-sm fw-700">Bật</span>`
	}
	actions := fmt.Sprintf(`
		<div class="flex justify-end gap-2">
			<button hx-post="/api/ai-providers/%d/test" hx-target="#ai-provider-test-global" class="btn-action btn-action-success" title="Kiểm tra kết nối"><i aria-hidden='true' class="fas fa-plug-circle-check text-xs"></i></button>
			<button hx-post="/api/ai-providers/%d/default" hx-target="#main-area" class="btn-action" title="Đặt làm mặc định"><i aria-hidden='true' class="fas fa-star text-xs"></i></button>
			<button hx-get="/api/ai-providers/%d/edit" hx-target="#ai-provider-form-area" class="btn-action btn-hover-primary" title="Sửa"><i aria-hidden='true' class="fas fa-pen text-xs"></i></button>
			<button hx-delete="/api/ai-providers/%d" hx-target="#main-area" hx-confirm="Xóa provider này?" class="btn-action btn-action-danger btn-hover-danger" title="Xóa"><i aria-hidden='true' class="fas fa-trash text-xs"></i></button>
		</div>
	`, provider.ID, provider.ID, provider.ID, provider.ID)

	return fmt.Sprintf(`
		<tr>
			<td><span class="fw-700 text-base">%s</span>%s</td>
			<td class="font-mono text-sm text-muted truncate td-max-w-12" title="%s">%s</td>
			<td class="font-mono text-sm">%s%s</td>
			<td class="font-mono text-sm text-dim">%s</td>
			<td>%s</td>
			<td>%s</td>
		</tr>
	`, html.EscapeString(provider.Name), defaultBadge, html.EscapeString(provider.BaseURL), html.EscapeString(provider.BaseURL), html.EscapeString(provider.Model), renderProviderCapabilities(provider), html.EscapeString(maskAPIKey(provider.APIKey)), status, actions)
}

// renderProviderCapabilities — nói rõ đang có năng lực gì và chế độ đầu ra HIỆU LỰC.
//
// Vì sao cần: người vận hành phải nhìn ra ngay "provider này đang bị hạ cấp" thay vì phát hiện
// qua chất lượng biên bản. Không khai báo gì thì nói thẳng là chưa xác minh — KHÔNG suy ra
// năng lực từ tên model.
func renderProviderCapabilities(provider models.AIProviderConfig) string {
	decision := services.ResolveCapabilities(&provider, services.CapabilityRequest{Structured: true, Streaming: true, Vision: true})
	mark := func(ok bool, label string) string {
		if ok {
			return `<span class="text-success">✓ ` + label + `</span>`
		}
		return `<span class="text-dim">– ` + label + `</span>`
	}
	caps := decision.Capabilities
	context := `<span class="text-dim">chưa khai báo ngữ cảnh</span>`
	if provider.ContextTokens > 0 {
		context = fmt.Sprintf(`<span class="text-dim">%.1fk token</span>`, float64(provider.ContextTokens)/1024)
	}
	mode := `<span class="tag tag-sm tag-wrap text-warning">câu lệnh + tự kiểm tra JSON (đúng 1 lượt sửa)</span>`
	switch decision.OutputMode {
	case services.OutputModeJSONSchema:
		mode = `<span class="tag tag-sm tag-primary">JSON schema</span>`
	case services.OutputModeJSONObject:
		mode = `<span class="tag tag-sm tag-wrap text-warning">json_object (hạ cấp, tự kiểm tra schema)</span>`
	}
	return `<div class="flex flex-col gap-1 mt-1 text-xs">` + mode +
		`<span class="text-xs">` + mark(caps.JSONSchema, "JSON schema") + ` · ` + mark(caps.JSONMode, "json_object") +
		` · ` + mark(caps.Streaming, "truyền dần") + ` · ` + mark(caps.Vision, "nhận ảnh") + ` · ` + context + `</span></div>`
}

// checkedAttr — thuộc tính checked cho ô tick (rỗng nếu không bật).
func checkedAttr(value bool) string {
	if value {
		return "checked"
	}
	return ""
}

func (h *AIProviderHandler) renderProviderForm(provider *models.AIProviderConfig, action, method, title string) string {
	name := ""
	baseURL := "https://api.openai.com/v1"
	model := ""
	isDefault := ""
	isEnabled := "checked"
	keyPlaceholder := "sk-..."
	keyRequired := "required"
	keyHint := "API key sẽ được lưu sau khi bấm Lưu cấu hình."
	providerID := "0"
	// Năng lực mặc định KHÔNG tick: chưa xác minh thì hệ thống hạ cấp thay vì tin.
	contextTokens := 0
	capJSONSchema := ""
	capJSONObject := ""
	capStreaming := ""
	capVision := ""
	if provider != nil {
		providerID = strconv.Itoa(int(provider.ID))
		name = provider.Name
		baseURL = provider.BaseURL
		model = provider.Model
		keyPlaceholder = "Để trống nếu không đổi API key"
		keyRequired = ""
		if strings.TrimSpace(provider.APIKey) == "" {
			keyHint = "Provider này chưa có API key đã lưu."
		} else {
			keyHint = "Key hiện tại: " + maskAPIKey(provider.APIKey) + ". Để trống nếu không muốn đổi key."
		}
		if provider.IsDefault {
			isDefault = "checked"
		}
		if !provider.IsEnabled {
			isEnabled = ""
		}
		contextTokens = provider.ContextTokens
		capJSONSchema = checkedAttr(provider.SupportsJSONSchema)
		capJSONObject = checkedAttr(provider.SupportsJSONObject)
		capStreaming = checkedAttr(provider.SupportsStreaming)
		capVision = checkedAttr(provider.SupportsVision)
	}
	hxMethod := "hx-post"
	if method == "put" {
		hxMethod = "hx-put"
	}
	return fmt.Sprintf(`
		<div class="card mb-3">
			<div class="card-body">
				<div class="card-header px-0 pt-0">
					<span class="card-title">%s</span>
					<button aria-label='Đóng' type="button" onclick="document.getElementById('ai-provider-form-area').innerHTML=''" class="btn-action btn-hover-text"><i aria-hidden='true' class="fas fa-times text-base"></i></button>
				</div>
				<form %s="%s" hx-target="#main-area" class="grid-2">
					<input type="hidden" name="provider_id" value="%s">
					<label class="flex flex-col gap-1">
						<span class="card-label">Tên hiển thị</span>
						<input name="name" value="%s" class="input" placeholder="OpenRouter, OpenAI, 9Router..." required>
					</label>
					<label class="flex flex-col gap-1">
						<span class="card-label">Mô hình</span>
						<input name="model" value="%s" class="input font-mono" placeholder="gpt-4.1-mini hoặc model/provider" required>
					</label>
					<label class="flex flex-col gap-1 col-span-full">
						<span class="card-label">Base URL</span>
						<input name="base_url" value="%s" class="input font-mono" placeholder="https://.../v1" required>
						<p class="text-xs text-dim m-0">Có thể nhập dạng /v1 hoặc full endpoint /v1/chat/completions.</p>
					</label>
					<label class="flex flex-col gap-1 col-span-full">
						<span class="card-label">API key</span>
						<input name="api_key" type="password" class="input font-mono" placeholder="%s" %s>
						<p class="text-xs text-dim m-0">%s</p>
					</label>
					<label class="flex flex-col gap-1">
						<span class="card-label">Ngữ cảnh (token)</span>
						<input name="context_tokens" type="number" min="0" step="1024" value="%d" class="input font-mono" placeholder="8192">
						<p class="text-xs text-dim m-0">Để trống hoặc 0 = chưa khai báo, hệ thống dùng mặc định khi tính ngân sách biên bản.</p>
					</label>
					<div class="flex flex-col gap-1">
						<span class="card-label">Năng lực đã xác minh</span>
						<div class="flex flex-wrap gap-3">
							<label class="checkbox flex items-center gap-1"><input type="checkbox" name="supports_json_schema" value="true" %s class="checkbox"> <span class="text-base text-muted">JSON schema</span></label>
							<label class="checkbox flex items-center gap-1"><input type="checkbox" name="supports_json_object" value="true" %s class="checkbox"> <span class="text-base text-muted">json_object</span></label>
							<label class="checkbox flex items-center gap-1"><input type="checkbox" name="supports_streaming" value="true" %s class="checkbox"> <span class="text-base text-muted">truyền dần</span></label>
							<label class="checkbox flex items-center gap-1"><input type="checkbox" name="supports_vision" value="true" %s class="checkbox"> <span class="text-base text-muted">nhận ảnh</span></label>
						</div>
						<p class="text-xs text-dim m-0">Không tick = <b>chưa xác minh</b>: hệ thống KHÔNG gửi trường tương ứng và hạ cấp an toàn (câu lệnh + tự kiểm tra JSON kèm đúng một lượt sửa). Không suy ra năng lực từ tên model.</p>
					</div>
					<label class="checkbox flex items-center gap-1">
						<input type="checkbox" name="is_default" value="true" %s class="checkbox"> <span class="text-base text-muted">Đặt làm mặc định</span>
					</label>
					<label class="checkbox flex items-center gap-1">
						<input type="checkbox" name="is_enabled" value="true" %s class="checkbox"> <span class="text-base text-muted">Đang bật</span>
					</label>
					<div class="flex justify-end gap-2 pt-1 col-span-full">
						<div id="ai-provider-test-result" class="mr-auto"></div>
						<button type="button" hx-post="/api/ai-providers/test" hx-include="closest form" hx-target="#ai-provider-test-result" class="btn btn-ghost gap-1 text-xs">
							<i aria-hidden='true' class="fas fa-plug-circle-check text-xs"></i> Test kết nối
						</button>
						<button type="button" hx-get="/api/ai-providers/page" hx-target="#main-area" class="btn btn-ghost">Hủy</button>
						<button class="btn btn-primary">Lưu cấu hình</button>
					</div>
				</form>
			</div>
		</div>
	`, html.EscapeString(title), hxMethod, action, providerID, html.EscapeString(name), html.EscapeString(model), html.EscapeString(baseURL), html.EscapeString(keyPlaceholder), keyRequired, html.EscapeString(keyHint),
		contextTokens, capJSONSchema, capJSONObject, capStreaming, capVision, isDefault, isEnabled)
}

func normalizeAIProviderInput(input *services.AIProviderInput) {
	input.Name = strings.TrimSpace(input.Name)
	input.BaseURL = strings.TrimSpace(input.BaseURL)
	input.APIKey = strings.TrimSpace(input.APIKey)
	input.Model = strings.TrimSpace(input.Model)
}

func maskAPIKey(key string) string {
	key = strings.TrimSpace(key)
	if len(key) <= 8 {
		if key == "" {
			return "chưa có"
		}
		return "****"
	}
	return key[:4] + "..." + key[len(key)-4:]
}

func renderAIProviderTestSuccess(result *services.AIProviderTestResult) string {
	return fmt.Sprintf(`
		<div class="alert-success">
			<div class="alert-title"><i aria-hidden='true' class="fas fa-circle-check mr-1"></i>Kết nối AI hoạt động</div>
			<div class="alert-detail">Model: %s · %.0f ms</div>
			<div class="alert-msg">Phản hồi: %s</div>
		</div>
	`, html.EscapeString(result.Model), float64(result.Latency.Milliseconds()), html.EscapeString(result.Message))
}

func renderAIProviderTestError(message string) string {
	return fmt.Sprintf(`
		<div class="alert-error">
			<div class="alert-title"><i aria-hidden='true' class="fas fa-triangle-exclamation mr-1"></i>Chưa kết nối được AI</div>
			<div class="alert-detail">%s</div>
		</div>
	`, html.EscapeString(message))
}
