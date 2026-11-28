package services

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

// Nhãn lỗi phải nêu ĐÚNG endpoint đã trả lời.
//
// Vì sao: router có fallback (endpoint yêu cầu → nội bộ → đám mây). Khi endpoint đầu chết, lượt gọi
// rơi sang endpoint khác và lỗi trả về là của endpoint SAU. Nếu nhãn vẫn theo provider yêu cầu ban
// đầu thì người vận hành đi kiểm sai nhà cung cấp.
//
// Đo thật 05/10/2026: LLM nội bộ (id 3) bị tắt, router rơi sang tunnel dự phòng; banner ghi
// "provider: Local Qwen3.5 9B (vLLM) (enotebook-llm:8000, id=3)" trong khi thân lỗi là trang 403 của
// Cloudflare do tunnel trả về ⇒ cả lượt chẩn đoán đi nhầm hướng. Router ĐÃ đóng dấu endpoint thật
// (HeaderAIServedBy); test này khoá lại việc nhãn phải dùng dấu đó.
func TestStructuredJSON_NhanLoiNeuEndpointThucTeTraLoi(t *testing.T) {
	const idTraLoi = 42
	stub := newStubAIProvider(t, func(call int, w http.ResponseWriter, body string) {
		w.Header().Set(HeaderAIServedBy, "42")
		replyChatError(w, 400, `{"error":{"message":"Unsupported model mimo-auto"}}`)
	})
	svc := aiServiceFor(stub)
	provider := providerFor(stub) // endpoint YÊU CẦU ban đầu (id 7)
	if provider.ID == idTraLoi {
		t.Fatal("fixture sai: id yêu cầu trùng id trả lời")
	}

	_, err := svc.CallStructuredJSON(context.Background(), provider, 1, StructuredRequest{
		Stage: "tóm tắt cuộc họp", SystemPrompt: "s", UserPrompt: "u",
		Schema: MeetingSummarySchema(), Validate: requireOverview(),
	})
	if err == nil {
		t.Fatal("lỗi nhà cung cấp không được coi là thành công")
	}
	var failure *AIFailure
	if !errors.As(err, &failure) {
		t.Fatalf("lỗi phải là lỗi có mã (*AIFailure), nhận %T: %v", err, err)
	}
	if !strings.Contains(err.Error(), "id=42") {
		t.Fatalf("nhãn phải nêu endpoint ĐÃ TRẢ LỜI (id=42), nhận: %s", err.Error())
	}
	if !strings.Contains(err.Error(), "TRẢ LỜI thật") {
		t.Fatalf("phải nói rõ lượt gọi đã chuyển endpoint: %s", err.Error())
	}
	if !strings.Contains(err.Error(), "HTTP 400") {
		t.Fatalf("vẫn phải giữ mã HTTP để tra log: %s", err.Error())
	}
	if !strings.Contains(err.Error(), "mimo-auto") {
		t.Fatalf("vẫn phải giữ thân lỗi của provider để chẩn đoán: %s", err.Error())
	}
}

// Đường NHANH: khi endpoint trả lời ĐÚNG là endpoint đã yêu cầu thì nhãn giữ nguyên như trước —
// không được thêm chữ "chuyển endpoint" vào mọi lỗi.
func TestStructuredJSON_NhanLoiKhongDoiKhiDungEndpoint(t *testing.T) {
	stub := newStubAIProvider(t, func(call int, w http.ResponseWriter, body string) {
		replyChatError(w, 400, `{"error":{"message":"bad"}}`)
	})
	svc := aiServiceFor(stub)

	_, err := svc.CallStructuredJSON(context.Background(), providerFor(stub), 1, StructuredRequest{
		Stage: "tóm tắt cuộc họp", SystemPrompt: "s", UserPrompt: "u",
		Schema: MeetingSummarySchema(), Validate: requireOverview(),
	})
	var failure *AIFailure
	if !errors.As(err, &failure) {
		t.Fatalf("lỗi phải có mã: %v", err)
	}
	if strings.Contains(failure.Detail, "TRẢ LỜI thật") {
		t.Fatalf("không chuyển endpoint thì không được thêm chữ chuyển endpoint: %s", failure.Detail)
	}
}
