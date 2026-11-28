package services

import (
	"testing"

	"cohere-stt-backend/internal/models"
)

// Khoá API KHÔNG được nằm trần trong CSDL sau khi đổi provider mặc định.
//
// Đo thật 05/10/2026: `SetDefault` gọi `GetProvider` (hàm này GIẢI MÃ khoá vào struct) rồi `db.Save`
// ⇒ ghi lại khoá dạng CHỮ THƯỜNG. Trên máy chủ, `api_key` của provider id 3 thành `oZJ8QwRX…` trong
// khi các provider khác vẫn `enc:v1:`; chỉ được sửa lại nhờ hàm di trú chạy lúc khởi động ⇒ giữa hai
// lần khởi động khoá nằm trần, và mọi bản sao CSDL chụp trong khoảng đó đều lộ khoá.
func TestSetDefault_KhongGhiKhoaApiChuThuong(t *testing.T) {
	db := setupAIServiceTestDB(t)
	box, err := NewSecretBox("khoa-thu-nghiem-cho-test-32-ky-tu-abc")
	if err != nil {
		t.Fatalf("tạo hộp mã hoá: %v", err)
	}
	if !box.Enabled() {
		t.Fatal("hộp mã hoá phải bật khi có khoá khác rỗng")
	}
	svc := NewAIProviderService(db, "", "", "")
	svc.SetSecretBox(box)

	created, err := svc.CreateProvider(1, &AIProviderInput{
		Name: "QA", BaseURL: "https://nha-cung-cap.local/v1",
		APIKey: "khoa-that-cua-toi", Model: "m", IsEnabled: true,
	})
	if err != nil {
		t.Fatalf("tạo provider: %v", err)
	}

	var raw models.AIProviderConfig
	if err := db.First(&raw, created.ID).Error; err != nil {
		t.Fatalf("đọc lại: %v", err)
	}
	if !IsEncryptedSecret(raw.APIKey) {
		t.Fatalf("tạo xong khoá phải ở dạng mã hoá, nhận %q", raw.APIKey)
	}

	if err := svc.SetDefault(1, created.ID); err != nil {
		t.Fatalf("đặt mặc định: %v", err)
	}
	if err := db.First(&raw, created.ID).Error; err != nil {
		t.Fatalf("đọc lại sau khi đặt mặc định: %v", err)
	}
	if !IsEncryptedSecret(raw.APIKey) {
		t.Fatalf("đổi mặc định KHÔNG được ghi khoá dạng chữ thường, nhận %q", raw.APIKey)
	}

	got, err := svc.GetProvider(1, created.ID)
	if err != nil {
		t.Fatalf("lấy provider: %v", err)
	}
	if got.APIKey != "khoa-that-cua-toi" {
		t.Fatalf("sau khi đổi mặc định, khoá phải giải mã đúng, nhận %q", got.APIKey)
	}

	// Gọi liên tiếp không được mã hoá CHỒNG (chồng thì lần giải mã sau hỏng và cuộc gọi AI chết).
	if err := svc.SetDefault(1, created.ID); err != nil {
		t.Fatalf("đặt mặc định lần 2: %v", err)
	}
	got2, err := svc.GetProvider(1, created.ID)
	if err != nil {
		t.Fatalf("lấy provider lần 2: %v", err)
	}
	if got2.APIKey != "khoa-that-cua-toi" {
		t.Fatalf("mã hoá chồng: khoá phải giải ra nguyên vẹn, nhận %q", got2.APIKey)
	}
}
