package handlers

import (
	"errors"
	"fmt"
	"html"
	"strings"
	"testing"

	"cohere-stt-backend/internal/services"
)

// W06 (phần còn lại) — banner lỗi AI trên màn hình cuộc họp phải dùng mã máy đọc được và
// hướng dẫn xử lý của ma trận lỗi (*AIFailure), không chỉ in một câu lỗi thô.
//
// Vì sao quan trọng: mã lỗi là thứ người vận hành tra log/correlation, còn hướng dẫn là thứ
// nói phải làm gì (kiểm API key? chờ quota? bỏ ép schema?). Một câu "AI provider HTTP 500"
// không giúp được ai.

// Lỗi AI đã phân loại ⇒ banner có mã + hướng dẫn; lỗi thường (không thuộc ma trận AI) ⇒
// banner giữ nguyên như cũ, không thêm dòng trống vô nghĩa.
func TestAIFailureGuidance_ChiHienVoiLoiDaPhanLoai(t *testing.T) {
	failure := services.NewConfigFailure("tóm tắt cuộc họp", "stub-provider")
	block := aiFailureGuidanceHTML(failure)
	if block == "" {
		t.Fatal("lỗi đã phân loại phải có dòng mã lỗi/hướng dẫn")
	}
	if !strings.Contains(block, failure.Code()) || !strings.Contains(block, html.EscapeString(failure.Hint())) {
		t.Fatalf("dòng hướng dẫn phải chứa mã %q và hướng dẫn đã escape:\n%s", failure.Code(), block)
	}
	if !strings.Contains(block, "text-xs") {
		t.Fatal("phải dùng lớp CSS sẵn có (text-xs/text-dim) để không đổi phong cách giao diện")
	}

	// Bọc qua %w vẫn phải nhận ra (errors.As xuyên lớp bọc).
	wrapped := fmt.Errorf("tóm tắt thất bại: %w", failure)
	if aiFailureGuidanceHTML(wrapped) == "" {
		t.Fatal("lỗi được bọc (%w) vẫn phải nhận ra được")
	}

	// Lỗi không thuộc ma trận AI: không thêm gì.
	if got := aiFailureGuidanceHTML(errors.New("lỗi mạng của tầng khác")); got != "" {
		t.Fatalf("lỗi ngoài ma trận AI không được thêm dòng hướng dẫn, nhận %q", got)
	}
	if aiFailureGuidanceHTML(nil) != "" {
		t.Fatal("nil không được sinh dòng hướng dẫn")
	}
}

// Banner phải điền đủ tham số (thiếu/thừa tham số ⇒ giao diện hiện "%!s(MISSING)").
func TestSummaryErrorBanner_DienDuThamSo(t *testing.T) {
	if n := strings.Count(summaryErrorHTML, "%s"); n != 3 {
		t.Fatalf("mẫu banner phải có đúng 3 ô %%s (mã lỗi/hướng dẫn, chi tiết, trích đoạn), nhận %d", n)
	}
	if n := strings.Count(summaryErrorHTML, "%d"); n != 1 {
		t.Fatalf("mẫu banner phải có đúng 1 ô %%d (id cuộc họp), nhận %d", n)
	}

	guidance := aiFailureGuidanceHTML(services.NewConfigFailure("tóm tắt cuộc họp", "stub"))
	rendered := fmt.Sprintf(summaryErrorHTML, guidance, html.EscapeString("chi tiết lỗi"), html.EscapeString("trích đoạn"), 42)

	if strings.Contains(rendered, "%!") {
		t.Fatalf("banner thiếu tham số:\n%s", rendered)
	}
	if !strings.Contains(rendered, "chi tiết lỗi") || !strings.Contains(rendered, "trích đoạn") {
		t.Fatal("banner phải giữ chi tiết lỗi và trích đoạn như trước")
	}
	if !strings.Contains(rendered, "/api/meetings/42/summary") {
		t.Fatal("nút Làm mới phải trỏ đúng cuộc họp")
	}
	if !strings.Contains(rendered, "Mã lỗi:") {
		t.Fatal("banner phải hiện mã lỗi để tra log")
	}
}

// Nội dung do model/provider trả về không được chèn thẳng vào HTML.
func TestAIFailureGuidance_KhongChenHTML(t *testing.T) {
	failure := services.NewConfigFailure("tóm tắt cuộc họp", `<script>alert(1)</script>`)
	block := aiFailureGuidanceHTML(failure)
	if strings.Contains(block, "<script>") {
		t.Fatalf("phải escape nội dung từ provider:\n%s", block)
	}
}
