package handlers

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"cohere-stt-backend/internal/models"
	"cohere-stt-backend/internal/services"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// W06 (phần nối dây) — khai báo năng lực và ngữ cảnh của nhà cung cấp AI phải LƯU ĐƯỢC
// và phải HIỆN RA ĐƯỢC.
//
// Vì sao cần lớp này: tầng dịch vụ đã biết hạ cấp có kiểm soát, nhưng nếu lớp API/giao diện
// không gửi được khai báo xuống thì mọi nhà cung cấp mãi ở trạng thái "chưa xác minh" và hệ
// thống âm thầm chạy ở chế độ hạ cấp — đúng, nhưng người vận hành không biết vì sao.
//
// Ba điều phải khoá bằng test:
//   - biểu mẫu: KHÔNG tick = "chưa xác minh" (false), không phải "bỏ qua";
//   - API JSON: KHÔNG gửi trường = GIỮ NGUYÊN giá trị đang lưu (để không vô tình hạ cấp);
//   - màn hình: nói rõ chế độ đầu ra hiệu lực, kể cả khi đang bị hạ cấp.

type providerCapFixture struct {
	db   *gorm.DB
	app  *fiber.App
	auth *services.AuthService
	svc  *services.AIProviderService
	user models.User
}

func newProviderCapFixture(t *testing.T) *providerCapFixture {
	t.Helper()
	db := setupHandlerTestDB(t)
	svc := services.NewAIProviderService(db, "", "", "")
	auth := services.NewAuthService("w06-cap-local")

	f := &providerCapFixture{svc: svc, auth: auth, db: db}
	f.user = models.User{Username: "w06-cap-" + strings.TrimPrefix(t.Name(), "Test"), Role: "member", OrgID: 9601}
	if err := db.Create(&f.user).Error; err != nil {
		t.Fatalf("tạo người dùng: %v", err)
	}

	h := NewAIProviderHandler(svc)
	f.app = fiber.New()
	f.app.Get("/ai-providers/page", AuthMiddleware(auth), h.GetSettingsPage)
	f.app.Get("/ai-providers/:id/edit", AuthMiddleware(auth), h.GetEditProviderForm)
	f.app.Post("/ai-providers", AuthMiddleware(auth), h.CreateProvider)
	f.app.Put("/ai-providers/:id", AuthMiddleware(auth), h.UpdateProvider)
	return f
}

func (f *providerCapFixture) token(t *testing.T) string {
	t.Helper()
	token, err := f.auth.GenerateToken(f.user.ID, f.user.Username, f.user.Role, f.user.OrgID)
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	return token
}

func (f *providerCapFixture) send(t *testing.T, method, path, body, contentType string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+f.token(t))
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("HX-Request", "true")
	resp, err := f.app.Test(req, -1)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw := make([]byte, 0, 4096)
	buf := make([]byte, 2048)
	for {
		n, err := resp.Body.Read(buf)
		raw = append(raw, buf[:n]...)
		if err != nil {
			break
		}
	}
	return resp.StatusCode, string(raw)
}

func (f *providerCapFixture) form(t *testing.T, method, path string, values url.Values) (int, string) {
	t.Helper()
	return f.send(t, method, path, values.Encode(), "application/x-www-form-urlencoded")
}

func (f *providerCapFixture) get(t *testing.T, path string) (int, string) {
	t.Helper()
	req, err := http.NewRequest("GET", path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+f.token(t))
	req.Header.Set("HX-Request", "true")
	resp, err := f.app.Test(req, -1)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer resp.Body.Close()
	raw := make([]byte, 0, 4096)
	buf := make([]byte, 2048)
	for {
		n, err := resp.Body.Read(buf)
		raw = append(raw, buf[:n]...)
		if err != nil {
			break
		}
	}
	return resp.StatusCode, string(raw)
}

func (f *providerCapFixture) provider(t *testing.T, id uint) models.AIProviderConfig {
	t.Helper()
	var provider models.AIProviderConfig
	if err := f.db.First(&provider, id).Error; err != nil {
		t.Fatalf("đọc provider %d: %v", id, err)
	}
	return provider
}

// Biểu mẫu gửi lên: ô ngữ cảnh có giá trị, 2 trong 4 ô tick được tick ⇒ 2 ô còn lại là
// "chưa xác minh" (false), KHÔNG phải bỏ trống.
func TestAIProviderForm_SavesContextAndCapabilities(t *testing.T) {
	f := newProviderCapFixture(t)

	values := url.Values{
		"name":                 {"Nhà cung cấp nội bộ"},
		"base_url":             {"https://ai.local/v1"},
		"api_key":              {"khoa-gia-cho-test"},
		"model":                {"qwen3.5-9b"},
		"is_enabled":           {"true"},
		"context_tokens":       {"16384"},
		"supports_json_schema": {"true"},
		"supports_vision":      {"true"},
	}
	code, body := f.form(t, "POST", "/ai-providers", values)
	if code != 200 && code != 201 {
		t.Fatalf("tạo provider phải thành công, nhận %d: %s", code, head(body, 200))
	}

	var provider models.AIProviderConfig
	if err := f.db.Where("name = ?", "Nhà cung cấp nội bộ").First(&provider).Error; err != nil {
		t.Fatalf("không tìm thấy provider vừa tạo: %v", err)
	}
	if provider.ContextTokens != 16384 {
		t.Fatalf("ngữ cảnh phải được lưu 16384, nhận %d", provider.ContextTokens)
	}
	if !provider.SupportsJSONSchema {
		t.Fatalf("ô JSON schema đã tick mà không lưu")
	}
	if !provider.SupportsVision {
		t.Fatalf("ô nhận ảnh đã tick mà không lưu")
	}
	if provider.SupportsJSONObject || provider.SupportsStreaming {
		t.Fatalf("ô KHÔNG tick phải là 'chưa xác minh' (false), nhận json_object=%v streaming=%v",
			provider.SupportsJSONObject, provider.SupportsStreaming)
	}
}

// Sửa qua biểu mẫu mà KHÔNG tick lại ô đã bật ⇒ hạ cấp về "chưa xác minh".
// (Biểu mẫu luôn gửi đủ 4 ô, nên thiếu ô = người dùng bỏ tick.)
func TestAIProviderForm_UncheckedCapabilityDowngrades(t *testing.T) {
	f := newProviderCapFixture(t)

	create := url.Values{
		"name":                 {"Nhà cung cấp B"},
		"base_url":             {"https://ai.local/v1"},
		"api_key":              {"khoa-gia-cho-test"},
		"model":                {"qwen3.5-9b"},
		"is_enabled":           {"true"},
		"supports_json_schema": {"true"},
	}
	if code, body := f.form(t, "POST", "/ai-providers", create); code != 200 && code != 201 {
		t.Fatalf("tạo provider: %d %s", code, head(body, 200))
	}
	var provider models.AIProviderConfig
	if err := f.db.Where("name = ?", "Nhà cung cấp B").First(&provider).Error; err != nil {
		t.Fatalf("không tìm thấy provider: %v", err)
	}
	if !provider.SupportsJSONSchema {
		t.Fatal("điều kiện đầu: phải đang bật JSON schema")
	}

	update := url.Values{
		"name":       {"Nhà cung cấp B"},
		"base_url":   {"https://ai.local/v1"},
		"api_key":    {"khoa-gia-cho-test"},
		"model":      {"qwen3.5-9b"},
		"is_enabled": {"true"},
		// KHÔNG có supports_json_schema ⇒ người dùng bỏ tick
	}
	if code, body := f.form(t, "PUT", "/ai-providers/"+itoa(provider.ID), update); code != 200 {
		t.Fatalf("sửa provider: %d %s", code, head(body, 200))
	}
	after := f.provider(t, provider.ID)
	if after.SupportsJSONSchema {
		t.Fatalf("bỏ tick mà năng lực vẫn bật — người dùng không hạ cấp được")
	}
}

// API JSON: không gửi trường năng lực = GIỮ NGUYÊN (khác hẳn biểu mẫu), để script/API cũ
// không vô tình hạ cấp nhà cung cấp đang chạy tốt.
func TestAIProviderJSON_KeepsUnsentCapabilities(t *testing.T) {
	f := newProviderCapFixture(t)

	create := url.Values{
		"name":                 {"Nhà cung cấp C"},
		"base_url":             {"https://ai.local/v1"},
		"api_key":              {"khoa-gia-cho-test"},
		"model":                {"qwen3.5-9b"},
		"is_enabled":           {"true"},
		"context_tokens":       {"9000"},
		"supports_json_schema": {"true"},
	}
	if code, body := f.form(t, "POST", "/ai-providers", create); code != 200 && code != 201 {
		t.Fatalf("tạo provider: %d %s", code, head(body, 200))
	}
	var provider models.AIProviderConfig
	if err := f.db.Where("name = ?", "Nhà cung cấp C").First(&provider).Error; err != nil {
		t.Fatalf("không tìm thấy provider: %v", err)
	}

	// API JSON là "ghi đè toàn bộ": phải gửi đủ base_url/model như trước (điều kiện đã có từ
	// trước W06), nhưng CỐ Ý không gửi trường năng lực/ngữ cảnh — đó chính là điều cần khoá.
	code, body := f.send(t, "PUT", "/ai-providers/"+itoa(provider.ID),
		`{"name":"Nhà cung cấp C (đổi tên)","base_url":"https://ai.local/v1","model":"qwen3.5-9b","is_enabled":true}`,
		"application/json")
	if code != 200 {
		t.Fatalf("sửa qua JSON: %d %s", code, head(body, 200))
	}
	after := f.provider(t, provider.ID)
	if !after.SupportsJSONSchema {
		t.Fatalf("API JSON không gửi trường năng lực thì phải GIỮ NGUYÊN, không được hạ cấp")
	}
	if after.ContextTokens != 9000 {
		t.Fatalf("ngữ cảnh không gửi thì phải giữ nguyên 9000, nhận %d", after.ContextTokens)
	}
}

// Biểu mẫu sửa phải có ô ngữ cảnh và 4 ô tick, và phải tick sẵn đúng năng lực đang khai báo.
func TestAIProviderForm_ShowsCapabilityFields(t *testing.T) {
	f := newProviderCapFixture(t)

	create := url.Values{
		"name":                 {"Nhà cung cấp D"},
		"base_url":             {"https://ai.local/v1"},
		"api_key":              {"khoa-gia-cho-test"},
		"model":                {"qwen3.5-9b"},
		"is_enabled":           {"true"},
		"context_tokens":       {"32768"},
		"supports_streaming":   {"true"},
		"supports_json_object": {"true"},
	}
	if code, body := f.form(t, "POST", "/ai-providers", create); code != 200 && code != 201 {
		t.Fatalf("tạo provider: %d %s", code, head(body, 200))
	}
	var provider models.AIProviderConfig
	if err := f.db.Where("name = ?", "Nhà cung cấp D").First(&provider).Error; err != nil {
		t.Fatalf("không tìm thấy provider: %v", err)
	}

	code, page := f.get(t, "/ai-providers/"+itoa(provider.ID)+"/edit")
	if code != 200 {
		t.Fatalf("mở biểu mẫu sửa: %d", code)
	}
	for _, marker := range []string{
		`name="context_tokens"`,
		`value="32768"`,
		`name="supports_json_schema"`,
		`name="supports_json_object"`,
		`name="supports_streaming"`,
		`name="supports_vision"`,
		"chưa xác minh",
	} {
		if !strings.Contains(page, marker) {
			t.Fatalf("biểu mẫu thiếu %s", marker)
		}
	}
	// 2 ô đang bật phải được tick sẵn, 2 ô còn lại thì không.
	streamingBlock := page[strings.Index(page, `name="supports_streaming"`):]
	streamingBlock = streamingBlock[:strings.Index(streamingBlock, ">")]
	if !strings.Contains(streamingBlock, "checked") {
		t.Fatalf("ô streaming đang bật mà không tick sẵn: %s", streamingBlock)
	}
	visionBlock := page[strings.Index(page, `name="supports_vision"`):]
	visionBlock = visionBlock[:strings.Index(visionBlock, ">")]
	if strings.Contains(visionBlock, "checked") {
		t.Fatalf("ô nhận ảnh chưa khai báo mà lại tick sẵn: %s", visionBlock)
	}
}

// Màn hình danh sách phải nói rõ chế độ đầu ra hiệu lực: khai báo schema thì hiện "JSON schema",
// không khai báo gì thì hiện nhãn HẠ CẤP để người vận hành biết vì sao chất lượng khác đi.
func TestAIProviderPage_ShowsEffectiveOutputMode(t *testing.T) {
	f := newProviderCapFixture(t)

	declared := url.Values{
		"name":                 {"Có schema"},
		"base_url":             {"https://ai.local/v1"},
		"api_key":              {"khoa-gia-cho-test"},
		"model":                {"qwen3.5-9b"},
		"is_enabled":           {"true"},
		"supports_json_schema": {"true"},
	}
	if code, body := f.form(t, "POST", "/ai-providers", declared); code != 200 && code != 201 {
		t.Fatalf("tạo provider có schema: %d %s", code, head(body, 200))
	}
	undeclared := url.Values{
		"name":       {"Chưa khai báo"},
		"base_url":   {"https://ai.local/v1"},
		"api_key":    {"khoa-gia-cho-test"},
		"model":      {"model-la"},
		"is_enabled": {"true"},
	}
	if code, body := f.form(t, "POST", "/ai-providers", undeclared); code != 200 && code != 201 {
		t.Fatalf("tạo provider chưa khai báo: %d %s", code, head(body, 200))
	}

	code, page := f.get(t, "/ai-providers/page")
	if code != 200 {
		t.Fatalf("mở trang cài đặt: %d", code)
	}
	if !strings.Contains(page, ">JSON schema<") {
		t.Fatalf("provider khai báo schema phải hiện chế độ JSON schema")
	}
	if !strings.Contains(page, "tự kiểm tra JSON") {
		t.Fatalf("provider chưa khai báo phải hiện nhãn hạ cấp để người vận hành biết")
	}
	if !strings.Contains(page, "chưa khai báo ngữ cảnh") {
		t.Fatalf("phải nói rõ là chưa khai báo ngữ cảnh")
	}
}

// head — cắt ngắn để thông báo lỗi dễ đọc. Không dùng `body[:n]` trực tiếp: phản hồi lỗi
// thường RẤT NGẮN nên cắt thẳng sẽ panic và che mất nguyên nhân thật.
func head(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	return text[:limit]
}
