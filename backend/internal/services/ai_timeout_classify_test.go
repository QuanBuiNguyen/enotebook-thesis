package services

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// Lỗi hết hạn của http.Client mang CẢ dấu hiệu "canceled" ⇒ phải bị phân loại là HẾT HẠN (thử lại được),
// không được coi là "bị huỷ theo yêu cầu".
//
// Đo 05/10/2026: bản tóm tắt CÓ mẫu hỏng (họp 214 và 119 đều trả 2.088 byte là khối báo lỗi) vì provider
// tunnel id=13 chậm hơn hạn chờ; log báo `ai_canceled` kèm câu "không thử lại và không nối model khác
// vào" ⇒ mất cả bản tóm tắt lẫn fallback, và còn làm sai hướng chẩn đoán (tưởng nơi gọi tự huỷ).
func TestPhanLoaiLoiHetHan_KhongBiCoiLaBiHuy(t *testing.T) {
	hetHan := fmt.Errorf("Post \"https://x/v1/chat/completions\": context canceled (Client.Timeout exceeded while awaiting headers)")
	f := ClassifyTransportFailure("tom-tat", "provider id=13", hetHan)
	if f.Kind != FailureTimeout {
		t.Fatalf("lỗi hết hạn phải là %q, nhận %q (detail: %s)", FailureTimeout, f.Kind, f.Detail)
	}
	if !f.Retryable {
		t.Fatal("lỗi hết hạn phải thử lại được")
	}

	// Huỷ THẬT của nơi gọi thì vẫn là "bị huỷ" và không thử lại.
	f2 := ClassifyTransportFailure("tom-tat", "provider id=13", fmt.Errorf("gọi AI: %w", context.Canceled))
	if f2.Kind != FailureCanceled {
		t.Fatalf("huỷ thật phải là %q, nhận %q", FailureCanceled, f2.Kind)
	}
	if f2.Retryable {
		t.Fatal("huỷ theo yêu cầu thì không được thử lại")
	}

	// DeadlineExceeded thuần cũng là hết hạn.
	f3 := ClassifyTransportFailure("x", "p", fmt.Errorf("chờ mãi: %w", context.DeadlineExceeded))
	if f3.Kind != FailureTimeout || !f3.Retryable {
		t.Fatalf("DeadlineExceeded phải là hết hạn và thử lại được, nhận %q retry=%v", f3.Kind, f3.Retryable)
	}
}

// Hạn của client PHẢI lớn hơn hạn mỗi lần thử; nếu nhỏ hơn thì lỗi của client cắt lời gọi trước hạn thử
// và bị đọc nhầm thành "bị huỷ" ⇒ không thử lại, không nối model khác (đúng ca hỏng 05/10/2026).
func TestHanClient_LonHonHanMoiLanThu(t *testing.T) {
	r := NewAICallRouter(nil, nil, AIRouterConfig{AttemptTimeout: 120 * time.Second, TotalDeadline: 220 * time.Second})
	if r.client.Timeout <= 120*time.Second {
		t.Fatalf("hạn client (%s) phải LỚN HƠN hạn mỗi lần thử (120s)", r.client.Timeout)
	}

	// Tắt hạn mỗi lần thử (AttemptTimeout=0) thì lấy tổng hạn làm mốc.
	r2 := NewAICallRouter(nil, nil, AIRouterConfig{TotalDeadline: 220 * time.Second})
	if r2.client.Timeout <= 220*time.Second {
		t.Fatalf("khi tắt hạn mỗi lần thử, hạn client (%s) phải lớn hơn tổng hạn (220s)", r2.client.Timeout)
	}

	// Mặc định mới phải đủ rộng cho provider chậm (trước là 45s/120s).
	def := DefaultAIRouterConfig()
	if def.AttemptTimeout < 90*time.Second || def.TotalDeadline < 200*time.Second {
		t.Fatalf("mặc định phải rộng hơn bản cũ 45s/120s, nhận %s/%s", def.AttemptTimeout, def.TotalDeadline)
	}
}
