package handlers

import (
	"strings"
	"testing"
)

// Khối "Việc chưa rõ người/hạn" trên trang chủ.
//
// Vì sao khoá bằng test: việc do máy trích xuất thường để trống người phụ trách/hạn (nguồn
// unknown/legacy). Nếu nhóm này vô hình thì người dùng không biết cần bổ sung; và vì đây là danh
// sách đọc đầu tiên sau khi đăng nhập nên sai phạm vi ở đây là rò dữ liệu.
func TestAttentionPanel_ShowsPendingInfoItems(t *testing.T) {
	f := newAttentionFixture(t)

	body := f.get(t, f.owner)
	if !strings.Contains(body, "Việc chưa rõ người/hạn") {
		t.Fatalf("thiếu khối việc chưa rõ người/hạn:\n%.700s", body)
	}
	block := body[strings.Index(body, "Việc chưa rõ người/hạn"):]
	// Việc của fixture có hạn nhưng KHÔNG có người phụ trách thật ⇒ phải nói rõ đang thiếu người.
	if !strings.Contains(block, "chưa rõ người") {
		t.Fatalf("phải nói rõ đang thiếu người phụ trách:\n%.700s", block)
	}
	// Tên cuộc họp trong dòng panel được cắt gọn ở 40 ký tự (dòng trang chủ phải ngắn), nên kiểm
	// theo phần đầu ổn định của tên.
	if !strings.Contains(block, "w10 cuộc họp lỗi") {
		t.Fatalf("dòng việc phải kèm tên cuộc họp để bấm tới:\n%.700s", block)
	}
	if !strings.Contains(block, `hx-get="/api/meetings/`) {
		t.Fatalf("dòng việc phải bấm tới được chi tiết cuộc họp")
	}
}

// Người chưa được chia sẻ: KHÔNG thấy việc chưa rõ người/hạn của người khác.
func TestAttentionPanel_PendingInfoScope(t *testing.T) {
	f := newAttentionFixture(t)

	body := f.get(t, f.viewer)
	if strings.Contains(body, "Việc chưa rõ người/hạn") {
		t.Fatalf("người chưa được chia sẻ không được thấy việc chưa rõ người/hạn:\n%.700s", body)
	}

	// Được chia sẻ ở mức xem: thấy đúng việc trong thư mục được chia sẻ.
	if _, err := f.svc.ShareFolder(f.folder.ID, f.owner.ID, f.owner.OrgID, f.owner.Role, f.viewer.ID, "view"); err != nil {
		t.Fatalf("chia sẻ thư mục: %v", err)
	}
	shared := f.get(t, f.viewer)
	if !strings.Contains(shared, "Việc chưa rõ người/hạn") {
		t.Fatalf("người được chia sẻ phải thấy việc chưa rõ người/hạn trong thư mục:\n%.700s", shared)
	}
}
