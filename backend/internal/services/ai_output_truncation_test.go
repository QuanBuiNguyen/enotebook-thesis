package services

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

// Đo trên máy chủ thật 2026-10-05 (provider nội bộ vLLM, cuộc họp 1074):
//
//	prompt_tokens  2453 / 8192
//	completion_tok 2048
//	finish_reason  length        ← provider CẮT đầu ra
//	tìm thấy JSON   KHÔNG        ← object JSON đứt giữa dòng
//
// Nghĩa là "AI tóm tắt không chạy" không phải vì model không biết trả JSON (nó mở đầu đúng
// `{"overview": ...`), mà vì app KHÔNG gửi `max_tokens` nên provider tự chọn trần 2048.
// Hai test dưới khoá lại: (1) ngân sách phải được gửi tường minh; (2) khi vẫn bị cắt thì phải
// báo ĐÚNG nguyên nhân để người vận hành không đi sửa sai chỗ.

func replyChatRaw(w http.ResponseWriter, body, finishReason string) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, fmt.Sprintf(
		`{"choices":[{"message":{"role":"assistant","content":%q},"finish_reason":%q}],"usage":{}}`,
		body, finishReason))
}

func TestStructuredJSON_GuiNganSachDauRaTuongMinh(t *testing.T) {
	stub := newStubAIProvider(t, func(call int, w http.ResponseWriter, body string) {
		replyChatRaw(w, `{"overview":"ok"}`, "stop")
	})
	svc := aiServiceFor(stub)
	provider := providerFor(stub)

	if _, err := svc.CallStructuredJSON(context.Background(), provider, 1, StructuredRequest{
		Stage: "tóm tắt cuộc họp", SystemPrompt: "s", UserPrompt: "u",
		Schema: MeetingSummarySchema(), Validate: requireOverview(),
	}); err != nil {
		t.Fatalf("lượt hợp lệ phải chạy được: %v", err)
	}

	body := stub.body(0)
	if !strings.Contains(body, fmt.Sprintf(`"max_tokens":%d`, structuredOutputTokenBudget)) {
		t.Fatalf("yêu cầu PHẢI mang max_tokens=%d (không gửi thì provider tự cắt ở 2048):\n%s",
			structuredOutputTokenBudget, body)
	}

	// Provider khai báo ngữ cảnh nhỏ hơn trần thời gian ⇒ phải tôn trọng ngữ cảnh.
	nho := providerFor(stub)
	nho.ContextTokens = structuredPromptReserve + 952
	if got := structuredOutputBudget(nho); got != 952 {
		t.Fatalf("ngữ cảnh %d phải chừa %d cho prompt ⇒ ngân sách 952, nhận %d",
			nho.ContextTokens, structuredPromptReserve, got)
	}
	to := providerFor(stub)
	to.ContextTokens = 32768
	if got := structuredOutputBudget(to); got != structuredOutputTokenBudget {
		t.Fatalf("ngữ cảnh lớn vẫn phải giữ trần theo thời gian %d, nhận %d",
			structuredOutputTokenBudget, got)
	}
}

func TestStructuredJSON_DauRaBiCatBaoDungNguyenNhan(t *testing.T) {
	stub := newStubAIProvider(t, func(call int, w http.ResponseWriter, body string) {
		// JSON mở đúng nhưng đứt giữa dòng — y hệt phản hồi thật của provider nội bộ.
		replyChatRaw(w, `{"overview":"Đảng ủy Bộ Tư lệnh 86 tập trung lãnh đạo, chỉ đạo thực hiện`, "length")
	})
	svc := aiServiceFor(stub)

	_, err := svc.CallStructuredJSON(context.Background(), providerFor(stub), 1, StructuredRequest{
		Stage: "tóm tắt cuộc họp", SystemPrompt: "s", UserPrompt: "u",
		Schema: MeetingSummarySchema(), Validate: requireJSONSummary(),
	})
	if err == nil {
		t.Fatal("đầu ra bị cắt KHÔNG được coi là thành công")
	}

	var failure *AIFailure
	if !errors.As(err, &failure) {
		t.Fatalf("lỗi phải là lỗi có mã (*AIFailure), nhận %T: %v", err, err)
	}
	if !strings.Contains(failure.Detail, "bị CẮT") {
		t.Fatalf("chi tiết lỗi phải nói rõ đầu ra BỊ CẮT, nhận: %s", failure.Detail)
	}
	if !strings.Contains(failure.Detail, "finish_reason") {
		t.Fatalf("chi tiết phải nêu dấu hiệu kỹ thuật để tra log, nhận: %s", failure.Detail)
	}
	if stub.calls() != 2 {
		t.Fatalf("phải dùng đúng MỘT lượt sửa rồi dừng (2 lượt gọi), nhận %d", stub.calls())
	}
	if !strings.Contains(stub.body(1), "NGẮN HƠN") {
		t.Fatalf("lượt sửa phải nhắc model trả NGẮN HƠN (đó là cách duy nhất để vừa ngân sách):\n%s",
			stub.body(1))
	}
}
