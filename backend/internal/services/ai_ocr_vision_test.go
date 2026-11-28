package services

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"cohere-stt-backend/internal/models"
)

// W06 (phần còn lại) — đường OCR/dịch ảnh phải nói được LỖI NĂNG LỰC khi provider từ chối
// vì ảnh, và mọi lỗi provider phải đi qua ma trận lỗi (có mã, có hướng dẫn, biết có nên thử
// lại hay không).
//
// Vì sao KHÔNG chặn cứng trước khi gọi: nhà cung cấp nội bộ hiện chưa khai báo năng lực nhận
// ảnh (chưa xác minh) mà OCR đang chạy thật — chặn cứng sẽ làm hỏng tính năng đang dùng. Cổng
// cứng chỉ có nghĩa khi hệ thống phân biệt được "chưa xác minh" và "đã khai báo là không có",
// mà mô hình dữ liệu hiện dùng cờ bool nên chưa phân biệt được (ghi ở docs).
func TestOcrTranslate_AnhBiTuChoi_LaLoiNangLuc(t *testing.T) {
	stub := newStubAIProvider(t, func(_ int, w http.ResponseWriter, _ string) {
		replyChatError(w, http.StatusBadRequest, `{"error":{"message":"this model does not support image input"}}`)
	})

	_, _, err := ocrServiceFor(t, stub).OcrTranslate(context.Background(), 1, "ZmFrZQ==", "image/png", "lo")
	if err == nil {
		t.Fatal("provider từ chối ảnh ⇒ phải trả lỗi")
	}
	var failure *AIFailure
	if !errors.As(err, &failure) {
		t.Fatalf("phải là *AIFailure, nhận %T: %v", err, err)
	}
	if failure.Kind != FailureCapability {
		t.Fatalf("từ chối VÌ ẢNH phải là lỗi năng lực, nhận %q", failure.Kind)
	}
	if failure.Code() == "" || failure.Hint() == "" {
		t.Fatalf("lỗi phải có mã và hướng dẫn xử lý, nhận mã=%q", failure.Code())
	}
	if failure.Retryable {
		t.Fatal("lỗi năng lực không phải lỗi tạm thời: thử lại chỉ tốn thời gian")
	}
}

func TestOcrTranslate_LoiMayChu_BietLaThuLaiDuoc(t *testing.T) {
	stub := newStubAIProvider(t, func(_ int, w http.ResponseWriter, _ string) {
		replyChatError(w, http.StatusInternalServerError, `{"error":{"message":"upstream boom"}}`)
	})

	_, _, err := ocrServiceFor(t, stub).OcrTranslate(context.Background(), 1, "ZmFrZQ==", "image/png", "lo")
	var failure *AIFailure
	if !errors.As(err, &failure) {
		t.Fatalf("phải là *AIFailure, nhận %T: %v", err, err)
	}
	if failure.Kind != FailureServer || !failure.Retryable {
		t.Fatalf("500 là lỗi tạm thời của provider, nhận loại=%q thử lại=%v", failure.Kind, failure.Retryable)
	}
}

func TestOcrTranslate_ThanhCong_TraVeVanBanGocVaBanDich(t *testing.T) {
	stub := newStubAIProvider(t, func(_ int, w http.ResponseWriter, _ string) {
		replyChatJSON(w, `{"source_text":"ສະບາຍດີ","translation":"Xin chào"}`)
	})

	source, translated, err := ocrServiceFor(t, stub).OcrTranslate(context.Background(), 1, "ZmFrZQ==", "image/png", "lo")
	if err != nil {
		t.Fatalf("OCR: %v", err)
	}
	if source != "ສະບາຍດີ" || translated != "Xin chào" {
		t.Fatalf("phải trả cả văn bản gốc và bản dịch, nhận %q / %q", source, translated)
	}
	if !strings.Contains(stub.body(0), "image_url") {
		t.Fatal("yêu cầu phải gửi ảnh dạng image_url")
	}
}

// Nhận diện lỗi "do ảnh" phải HẸP: nhận rộng tay sẽ dạy người vận hành đi sai đường.
func TestVisionRejectedByProvider_NhanDienHep(t *testing.T) {
	cases := []struct {
		status int
		body   string
		want   bool
		why    string
	}{
		{400, `{"error":{"message":"does not support image input"}}`, true, "400 nhắc tới ảnh"},
		{422, `{"error":{"message":"vision not available for this model"}}`, true, "422 nhắc tới vision"},
		{404, `{"error":{"message":"multimodal endpoint missing"}}`, true, "404 nhắc tới multimodal"},
		{400, `{"error":{"message":"invalid request payload"}}`, false, "400 không liên quan tới ảnh"},
		{500, `{"error":{"message":"image pipeline crashed"}}`, false, "lỗi máy chủ không phải lỗi năng lực"},
		{401, `{"error":{"message":"bad api key for image"}}`, false, "sai khoá không phải lỗi năng lực"},
	}
	for _, c := range cases {
		if got := visionRejectedByProvider(c.status, c.body); got != c.want {
			t.Errorf("%s: mã %d ⇒ mong %v, nhận %v", c.why, c.status, c.want, got)
		}
	}
}

// ocrServiceFor — dịch vụ AI có provider trỏ tới stub (provider nằm trong DB tạm, đúng như
// đường thật: OcrTranslate tự tra provider mặc định của người dùng).
func ocrServiceFor(t *testing.T, stub *stubAIProvider) *AIService {
	t.Helper()
	db := setupAIServiceTestDB(t)
	providers := NewAIProviderService(db, "", "", "")
	if err := providers.db.Create(&models.AIProviderConfig{
		UserID: 1, Name: "stub-ocr", BaseURL: stub.srv.URL, APIKey: "***",
		Model: "stub-model", IsDefault: true, IsEnabled: true,
	}).Error; err != nil {
		t.Fatalf("tạo provider: %v", err)
	}
	return &AIService{providers: providers, client: stub.srv.Client()}
}
