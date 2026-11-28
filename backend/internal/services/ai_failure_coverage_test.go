package services

import (
	"context"
	"errors"
	"testing"

	"cohere-stt-backend/internal/models"
)

// W06 (phần còn lại) — MỌI bước AI phải trả lỗi ĐÃ PHÂN LOẠI khi chưa cấu hình provider.
//
// Trước đây các bước này trả `errors.New("chưa cấu hình AI provider...")`: banner trên màn
// hình cuộc họp không có mã lỗi để tra log, không có hướng dẫn, và người dùng không biết
// đây là việc phải vào Thiết lập AI. Ma trận lỗi đã có sẵn mục `provider_config` với đúng
// câu hướng dẫn đó — chỗ này chỉ là chưa nối vào.
func TestMoiBuocAI_ChuaCauHinhProvider_DeuCoMaLoi(t *testing.T) {
	db := setupAIServiceTestDB(t)
	ai := &AIService{providers: NewAIProviderService(db, "", "", "")}

	steps := []struct {
		name string
		call func() error
	}{
		{"tóm tắt cuộc họp", func() error {
			_, err := ai.SummarizeMeeting(context.Background(), 1, "Tiêu đề", "[1] A: xin chào")
			return err
		}},
		{"tóm tắt lượt nói", func() error {
			_, err := ai.SummarizeTurn(context.Background(), 1, "A", "Tiêu đề", "xin chào")
			return err
		}},
		{"dịch văn bản", func() error {
			_, err := ai.TranslateText(context.Background(), 1, "hello", "en")
			return err
		}},
		{"dịch ảnh (OCR)", func() error {
			_, _, err := ai.OcrTranslate(context.Background(), 1, "ZmFrZQ==", "image/png", "lo")
			return err
		}},
		{"sửa lỗi ASR", func() error {
			_, err := ai.CorrectTranscript(context.Background(), 1,
				[]TranscriptSegment{{Speaker: "A", Text: "xin chao"}}, nil)
			return err
		}},
		{"trò chuyện với AI", func() error {
			_, err := ai.ChatWithContext(context.Background(), 1, "system", "user")
			return err
		}},
		{"phân tích nhịp cuộc họp", func() error {
			_, err := ai.AnalyzeMeetingPulse(context.Background(), 1, "Tiêu đề", "nội dung")
			return err
		}},
	}

	for _, step := range steps {
		err := step.call()
		if err == nil {
			t.Errorf("%s: chưa cấu hình provider ⇒ phải trả lỗi", step.name)
			continue
		}
		var failure *AIFailure
		if !errors.As(err, &failure) {
			t.Errorf("%s: lỗi phải được phân loại (*AIFailure), nhận %T: %v", step.name, err, err)
			continue
		}
		if failure.Kind != FailureConfig {
			t.Errorf("%s: phải là lỗi cấu hình, nhận %q", step.name, failure.Kind)
		}
		if failure.Code() != "ai_provider_config" {
			t.Errorf("%s: mã lỗi phải là ai_provider_config, nhận %q", step.name, failure.Code())
		}
		if failure.Hint() == "" {
			t.Errorf("%s: phải có hướng dẫn (vào Thiết lập AI)", step.name)
		}
		if failure.Stage == "" {
			t.Errorf("%s: phải ghi rõ bước nào để tra log", step.name)
		}
	}
}

// Cuộc họp chưa có bản ghi là lỗi ĐẦU VÀO (người dùng tự sửa được), không phải lỗi hệ thống.
func TestTomTatCuocHop_ChuaCoBanGhi_LaLoiDauVao(t *testing.T) {
	db := setupAIServiceTestDB(t)
	providers := NewAIProviderService(db, "", "", "")
	if err := providers.db.Create(&models.AIProviderConfig{
		UserID: 1, Name: "stub", BaseURL: "http://127.0.0.1:1/v1", APIKey: "k",
		Model: "m", IsDefault: true, IsEnabled: true,
	}).Error; err != nil {
		t.Fatalf("tạo provider: %v", err)
	}
	ai := &AIService{providers: providers}

	_, err := ai.SummarizeMeeting(context.Background(), 1, "Tiêu đề", "")
	if err == nil {
		t.Fatal("bản ghi trống ⇒ phải trả lỗi")
	}
	var failure *AIFailure
	if !errors.As(err, &failure) {
		t.Fatalf("phải là lỗi đã phân loại, nhận %T: %v", err, err)
	}
	if failure.Kind != FailureInput || failure.Code() != "ai_input_missing" {
		t.Fatalf("phải là lỗi đầu vào ai_input_missing, nhận %q/%q", failure.Kind, failure.Code())
	}
	if failure.Action != ActionFailFast {
		t.Fatalf("lỗi đầu vào không thử lại: nhận %q", failure.Action)
	}
	if failure.Hint() == "" {
		t.Fatal("phải nói cho người dùng biết cách sửa (ghi âm/nhập bản ghi)")
	}
}
