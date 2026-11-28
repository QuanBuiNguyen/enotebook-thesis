package handlers

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"cohere-stt-backend/internal/models"
	"cohere-stt-backend/internal/services"

	"github.com/gofiber/fiber/v2"
)

// W10 phần 3 — biểu mẫu cấu hình ASR: chọn theo MỤC ĐÍCH, và thuật ngữ kỹ thuật nằm trong "Nâng cao".
//
// Vì sao khoá bằng test: đây là màn hình dày đặc nút bật/tắt viết tắt; chỉ cần một lần sửa biểu mẫu
// là hàng preset hoặc phần giải thích có thể biến mất mà không ai nhận ra cho tới khi người dùng hỏi
// "VAD là gì". Test cũng kiểm thẻ HTML cân đối — biểu mẫu vỡ thẻ là bố cục vỡ.

type asrPresetFixture struct {
	app      *fiber.App
	auth     *services.AuthService
	user     models.User
	configID uint
}

func newASRPresetFixture(t *testing.T) *asrPresetFixture {
	t.Helper()
	db := setupHandlerTestDB(t)
	asrService := services.NewAsrConfigService(db)
	auth := services.NewAuthService("w10-asr-preset-local")

	f := &asrPresetFixture{auth: auth}
	f.user = models.User{Username: "w10-asr-" + strings.TrimPrefix(t.Name(), "Test"), Role: "member", OrgID: 9632}
	if err := db.Create(&f.user).Error; err != nil {
		t.Fatalf("tạo người dùng: %v", err)
	}

	handler := NewAsrConfigHandler(asrService)
	if _, err := asrService.EnsureDefaultFileConfig(f.user.ID); err != nil {
		t.Fatalf("tạo cấu hình ASR để kiểm biểu mẫu sửa: %v", err)
	}
	configs, err := asrService.GetConfigs(f.user.ID)
	if err != nil || len(configs) == 0 {
		t.Fatalf("cần ít nhất một cấu hình ASR (err=%v, số=%d)", err, len(configs))
	}
	f.configID = configs[0].ID

	f.app = fiber.New()
	f.app.Get("/asr-configs/page", AuthMiddleware(auth), handler.GetSettingsPage)
	f.app.Get("/asr-configs/new", AuthMiddleware(auth), handler.GetNewConfigForm)
	f.app.Get("/asr-configs/:id/edit", AuthMiddleware(auth), handler.GetEditConfigForm)
	return f
}

func (f *asrPresetFixture) get(t *testing.T, path string) string {
	t.Helper()
	token, err := f.auth.GenerateToken(f.user.ID, f.user.Username, f.user.Role, f.user.OrgID)
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	req, _ := http.NewRequest("GET", path, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("HX-Request", "true")
	resp, err := f.app.Test(req, -1)
	if err != nil {
		t.Fatalf("gọi %s: %v", path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		t.Fatalf("%s phải trả 200, nhận %d", path, resp.StatusCode)
	}
	return string(raw)
}

func TestASRFormOffersPurposePresets(t *testing.T) {
	f := newASRPresetFixture(t)
	for _, path := range []string{"/asr-configs/new", "/asr-configs/" + itoa(f.configID) + "/edit"} {
		body := f.get(t, path)

		if !strings.Contains(body, "applyAsrPreset") {
			t.Fatalf("%s: thiếu hàm áp preset theo mục đích", path)
		}
		for _, preset := range []string{"hop-truc-tiep", "tep-nhieu-nguoi", "tep-mot-nguoi"} {
			if !strings.Contains(body, "applyAsrPreset(this.form, '"+preset+"')") {
				t.Fatalf("%s: thiếu nút chọn mục đích %q", path, preset)
			}
		}
		if !strings.Contains(body, "Bạn dùng cho việc gì?") {
			t.Fatalf("%s: hàng chọn mục đích phải có nhãn tiếng Việt thường", path)
		}
		// Thông báo sau khi áp preset phải là vùng sống để trình đọc màn hình đọc được thay đổi.
		if !strings.Contains(body, "asr-preset-note") || !strings.Contains(body, `aria-live="polite"`) {
			t.Fatalf("%s: thiếu vùng thông báo sau khi áp preset", path)
		}
		// Trạng thái "mục đích đang áp" phải đọc được, không chỉ là màu sắc.
		if strings.Count(body, "data-asr-preset=") != 3 || !strings.Contains(body, `aria-pressed="false"`) {
			t.Fatalf("%s: ba nút preset phải mang trạng thái đọc được (aria-pressed)", path)
		}
		// Nút cũ giữ nguyên: người dùng đã quen, bỏ đi là phá thói quen.
		if !strings.Contains(body, "applyAsrRecommended(this.form, false)") {
			t.Fatalf("%s: không được bỏ hai nút nhanh sẵn có", path)
		}
	}
}

func TestASRFormHidesTechnicalTermsUnderAdvanced(t *testing.T) {
	f := newASRPresetFixture(t)
	for _, path := range []string{"/asr-configs/new", "/asr-configs/" + itoa(f.configID) + "/edit"} {
		body := f.get(t, path)

		// Không phân biệt hoa/thường: giao diện ghi "Tuỳ chỉnh nâng cao", còn test đòi đúng chuỗi
		// "Nâng cao" nên báo đỏ OAN (đã kiểm 05/10/2026: phần Nâng cao CÓ, chỉ khác chữ hoa).
		if !strings.Contains(body, "<details") || !strings.Contains(strings.ToLower(body), "nâng cao") {
			t.Fatalf("%s: phần kỹ thuật phải nằm trong mục Nâng cao", path)
		}
		for _, term := range []string{"VAD", "DEDUP", "DUAL", "dual_model_strategy", "CHUNK SIZE", "postprocess_model"} {
			if !strings.Contains(body, term) {
				t.Fatalf("%s: bảng giải thích phải nhắc tới %q", path, term)
			}
		}

		// Thẻ phải cân đối: vỡ thẻ là bố cục vỡ.
		if open, close := strings.Count(body, "<div"), strings.Count(body, "</div>"); open != close {
			t.Fatalf("%s: thẻ <div> không cân đối (%d mở / %d đóng)", path, open, close)
		}
		if open, close := strings.Count(body, "<details"), strings.Count(body, "</details>"); open != close || open == 0 {
			t.Fatalf("%s: thẻ <details> không cân đối (%d mở / %d đóng)", path, open, close)
		}

		// Lưới thông số kỹ thuật phải NẰM TRONG phần Nâng cao, không phơi ra ngoài.
		advanced := strings.Index(body, "<details")
		grid := strings.Index(body, `class="param-grid"`)
		if advanced == -1 || grid == -1 || grid < advanced {
			t.Fatalf("%s: lưới thông số kỹ thuật phải nằm sau khi mở mục Nâng cao (details@%d, grid@%d)",
				path, advanced, grid)
		}
	}
}

func TestASRSettingsPageLoadsPresetScript(t *testing.T) {
	// Biểu mẫu được nạp vào trang này qua HTMX, nên hàm áp preset phải có sẵn ở PHẠM VI TRANG.
	// Thiếu nó thì nút chọn mục đích bấm vào không làm gì — lỗi im lặng, không báo.
	f := newASRPresetFixture(t)
	body := f.get(t, "/asr-configs/page")
	if !strings.Contains(body, "function applyAsrPreset") || !strings.Contains(body, "const ASR_PRESETS") {
		t.Fatal("trang cấu hình ASR phải nạp sẵn hàm áp preset theo mục đích")
	}
	if !strings.Contains(body, "setAttribute('aria-pressed'") {
		t.Fatal("hàm áp preset phải cập nhật trạng thái đọc được của nút đang áp")
	}
	for _, preset := range []string{"hop-truc-tiep", "tep-nhieu-nguoi", "tep-mot-nguoi"} {
		if !strings.Contains(body, "'"+preset+"'") {
			t.Fatalf("thiếu định nghĩa preset %q", preset)
		}
	}
}
