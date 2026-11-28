package services

import (
	"strings"
	"testing"

	"cohere-stt-backend/internal/models"
)

// W05 — bí mật ở trạng thái lưu trữ (OPS-01): API key không còn nằm chữ thường
// trong DB; giá trị cũ vẫn đọc được; sai khoá KHÔNG làm mất cấu hình; log không
// chứa credential.

const testSecretMaterial = "khoa-thu-nghiem-32-ky-tu-tro-len-abcdef"

func newTestSecretBox(t *testing.T) *SecretBox {
	t.Helper()
	box, err := NewSecretBox(testSecretMaterial)
	if err != nil {
		t.Fatalf("không tạo được hộp bí mật: %v", err)
	}
	if !box.Enabled() {
		t.Fatal("hộp bí mật phải ở trạng thái bật khi có khoá")
	}
	return box
}

func TestSecretBox_RoundTripAndLegacy(t *testing.T) {
	box := newTestSecretBox(t)

	enc, err := box.Encrypt("ogw_live_bi_mat_that_123456")
	if err != nil {
		t.Fatalf("mã hoá lỗi: %v", err)
	}
	if !IsEncryptedSecret(enc) || strings.Contains(enc, "bi_mat_that") {
		t.Fatalf("bản mã phải có tiền tố enc:v1: và không lộ key: %q", enc)
	}
	if enc1, _ := box.Encrypt("ogw_live_bi_mat_that_123456"); enc1 == enc {
		t.Fatal("mỗi lần mã hoá phải dùng nonce khác nhau")
	}

	plain, err := box.Decrypt(enc)
	if err != nil || plain != "ogw_live_bi_mat_that_123456" {
		t.Fatalf("giải mã sai: %q, %v", plain, err)
	}

	// Dữ liệu cũ (chưa mã hoá) vẫn đọc được trong cửa sổ nâng cấp.
	legacy, err := box.Decrypt("key-cu-chua-ma-hoa")
	if err != nil || legacy != "key-cu-chua-ma-hoa" {
		t.Fatalf("phải đọc được giá trị cũ: %q, %v", legacy, err)
	}

	// Rỗng giữ nguyên rỗng; giá trị đã mã hoá không bị mã hoá hai lần.
	if v, _ := box.Encrypt(""); v != "" {
		t.Fatalf("chuỗi rỗng phải giữ nguyên: %q", v)
	}
	if v, _ := box.Encrypt(enc); v != enc {
		t.Fatal("không được mã hoá hai lần")
	}
}

func TestSecretBox_WrongKeyKeepsCiphertext(t *testing.T) {
	box := newTestSecretBox(t)
	enc, _ := box.Encrypt("key-quan-trong")

	other, err := NewSecretBox("khoa-khac-hoan-toan-32-ky-tu-abcdefgh")
	if err != nil {
		t.Fatalf("không tạo được hộp bí mật thứ hai: %v", err)
	}
	if _, err := other.Decrypt(enc); err == nil {
		t.Fatal("khoá sai phải báo lỗi, không được im lặng trả giá trị sai")
	}
	// Bản mã không đổi → khôi phục đúng khoá là đọc lại được (không mất cấu hình).
	if plain, err := box.Decrypt(enc); err != nil || plain != "key-quan-trong" {
		t.Fatalf("khoá gốc phải giải mã lại được: %q, %v", plain, err)
	}
}

func TestSecretBox_DisabledAndWeakKey(t *testing.T) {
	box, err := NewSecretBox("")
	if err != nil {
		t.Fatalf("khoá rỗng không được coi là lỗi: %v", err)
	}
	if box.Enabled() {
		t.Fatal("không cấu hình khoá thì hộp phải tắt")
	}
	if _, err := box.Decrypt("enc:v1:abcdef"); err == nil {
		t.Fatal("hộp tắt phải báo lỗi khi gặp giá trị đã mã hoá")
	}
	if _, err := NewSecretBox("ngan"); err == nil {
		t.Fatal("khoá ngắn hơn 32 ký tự phải bị từ chối")
	}
	fileBox, err := NewSecretBox("base64:" + strings.Repeat("QUJD", 16))
	if err != nil || !fileBox.Enabled() {
		t.Fatalf("khoá base64 hợp lệ phải dùng được: %v", err)
	}
}

func TestAIProviderKeys_EncryptedAtRestButUsable(t *testing.T) {
	db := setupMeetingTestDB(t)
	if err := db.AutoMigrate(&models.AIProviderConfig{}); err != nil {
		t.Fatalf("không migrate được ai_provider_configs: %v", err)
	}
	svc := NewAIProviderService(db, "", "", "")
	svc.SetSecretBox(newTestSecretBox(t))

	user := &models.User{Username: "w05-secret-user", FullName: "W05", Password: "x", OrgID: 1, Role: "member", SessionVersion: 1}
	if err := db.Create(user).Error; err != nil {
		t.Fatalf("không tạo được user: %v", err)
	}

	created, err := svc.CreateProvider(user.ID, &AIProviderInput{
		Name: "vLLM local", BaseURL: "http://127.0.0.1:8000/v1", APIKey: "sk-bi-mat-that-su-1234567890", Model: "enotebook-local",
	})
	if err != nil {
		t.Fatalf("tạo provider lỗi: %v", err)
	}

	// Trong DB phải là bản mã.
	var stored models.AIProviderConfig
	if err := db.First(&stored, created.ID).Error; err != nil {
		t.Fatalf("đọc lại provider lỗi: %v", err)
	}
	if !IsEncryptedSecret(stored.APIKey) {
		t.Fatalf("api_key trong DB phải được mã hoá, nhận được: %q", stored.APIKey)
	}

	// Nhưng tầng service phải trả về key dùng được (để gọi provider và hiển thị mask).
	got, err := svc.GetProvider(user.ID, created.ID)
	if err != nil || got.APIKey != "sk-bi-mat-that-su-1234567890" {
		t.Fatalf("GetProvider phải giải mã: %q, %v", got.APIKey, err)
	}
	def, err := svc.GetDefaultProvider(user.ID)
	if err != nil || def.APIKey != "sk-bi-mat-that-su-1234567890" {
		t.Fatalf("GetDefaultProvider phải giải mã: %q, %v", def.APIKey, err)
	}
	list, err := svc.GetProviders(user.ID)
	if err != nil || len(list) == 0 || list[0].APIKey != "sk-bi-mat-that-su-1234567890" {
		t.Fatalf("GetProviders phải giải mã: %+v, %v", list, err)
	}

	// Cập nhật không gửi key mới thì key cũ giữ nguyên (đọc → ghi lại vẫn đúng).
	updated, err := svc.UpdateProvider(user.ID, created.ID, &AIProviderInput{
		Name: "vLLM local", BaseURL: "http://127.0.0.1:8000/v1", APIKey: "", Model: "enotebook-local",
	})
	if err != nil {
		t.Fatalf("cập nhật lỗi: %v", err)
	}
	if updated.APIKey != "sk-bi-mat-that-su-1234567890" {
		t.Fatalf("giữ nguyên key khi input để trống: %q", updated.APIKey)
	}

	// Di trú key cũ dạng chữ thường → mã hoá, và idempotent.
	legacy := &models.AIProviderConfig{UserID: user.ID, Name: "cũ", BaseURL: "http://127.0.0.1:8000/v1", APIKey: "key-cu-chua-ma-hoa-1234567890", Model: "m", IsEnabled: true}
	if err := db.Create(legacy).Error; err != nil {
		t.Fatalf("không tạo được provider cũ: %v", err)
	}
	n, err := svc.EncryptExistingKeys()
	if err != nil {
		t.Fatalf("di trú lỗi: %v", err)
	}
	if n == 0 {
		t.Fatal("di trú phải mã hoá ít nhất một key cũ")
	}
	var migrated models.AIProviderConfig
	db.First(&migrated, legacy.ID)
	if !IsEncryptedSecret(migrated.APIKey) {
		t.Fatalf("key cũ phải được mã hoá sau di trú: %q", migrated.APIKey)
	}
	if again, err := svc.EncryptExistingKeys(); err != nil || again != 0 {
		t.Fatalf("di trú phải idempotent: n=%d, err=%v", again, err)
	}
	if got, err := svc.GetProvider(user.ID, legacy.ID); err != nil || got.APIKey != "key-cu-chua-ma-hoa-1234567890" {
		t.Fatalf("key đã di trú vẫn phải đọc được: %q, %v", got.APIKey, err)
	}
}

func TestAIProviderKey_DisabledBoxKeepsPlaintext(t *testing.T) {
	db := setupMeetingTestDB(t)
	if err := db.AutoMigrate(&models.AIProviderConfig{}); err != nil {
		t.Fatalf("không migrate được ai_provider_configs: %v", err)
	}
	svc := NewAIProviderService(db, "", "", "")
	box, _ := NewSecretBox("")
	svc.SetSecretBox(box)

	user := &models.User{Username: "w05-plaintext-user", FullName: "W05", Password: "x", OrgID: 1, Role: "member", SessionVersion: 1}
	db.Create(user)
	created, err := svc.CreateProvider(user.ID, &AIProviderInput{
		Name: "dev", BaseURL: "http://127.0.0.1:8000/v1", APIKey: "key-dev-1234567890", Model: "m",
	})
	if err != nil {
		t.Fatalf("tạo provider lỗi: %v", err)
	}
	var stored models.AIProviderConfig
	db.First(&stored, created.ID)
	if IsEncryptedSecret(stored.APIKey) {
		t.Fatal("chưa cấu hình khoá thì key giữ nguyên chữ thường (hành vi cũ)")
	}
}

func TestRedactSecrets(t *testing.T) {
	cases := map[string]string{
		"Authorization: Bearer eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.payload.sig": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9",
		"gọi provider lỗi 401 key sk-abc123def456ghi789":                         "sk-abc123def456ghi789",
		"key ogw_live_9f8e7d6c5b4a3210 thất bại":                                 "ogw_live_9f8e7d6c5b4a3210",
		"ws://host/api/ws/watch?token=eyJhbGciOiJIUzI1NiJ9.abc&x=1":              "token=eyJhbGciOiJIUzI1NiJ9",
		`{"api_key":"bi-mat-1234567890","model":"m"}`:                            "bi-mat-1234567890",
	}
	for input, secret := range cases {
		got := RedactSecrets(input)
		if strings.Contains(got, secret) {
			t.Errorf("log còn lộ bí mật %q trong: %s", secret, got)
		}
		if !strings.Contains(got, "***") {
			t.Errorf("phải có dấu che: %s", got)
		}
	}
	if RedactSecrets("") != "" {
		t.Error("chuỗi rỗng giữ nguyên")
	}
	// Không được che nhầm nội dung thường.
	if got := RedactSecrets("cuộc họp 213 có 5 người tham gia"); got != "cuộc họp 213 có 5 người tham gia" {
		t.Errorf("che nhầm nội dung thường: %s", got)
	}
}
