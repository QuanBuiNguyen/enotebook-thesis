package handlers

import (
	"strings"
	"testing"
)

// Tiền tố mã máy do ASR ghi kèm phải bị bỏ khi hiển thị; tên người nói đã có nhãn riêng.
func TestStripSpeakerPrefix(t *testing.T) {
	cases := []struct{ in, want string }{
		{"SPEAKER_00: Chiều ngày một tháng bảy", "Chiều ngày một tháng bảy"},
		{"SPEAKER_1: Nội dung", "Nội dung"},
		{"Người nói 2: Nội dung", "Nội dung"},
		{"  SPEAKER_00 :  Nội dung", "Nội dung"},
		{"Không có tiền tố", "Không có tiền tố"},
		{"Nội dung có SPEAKER_00 ở giữa", "Nội dung có SPEAKER_00 ở giữa"},
		{"SPEAKER_00:", ""},
	}
	for _, c := range cases {
		if got := stripSpeakerPrefix(c.in); got != c.want {
			t.Fatalf("%q: được %q, muốn %q", c.in, got, c.want)
		}
	}
}

// Bản "Tổng hợp" dựng từ văn bản thuần: mỗi dòng một đoạn, mã máy bị bỏ.
func TestTranscriptPlainTextToHTML_StripsSpeakerPrefix(t *testing.T) {
	html := transcriptPlainTextToHTML("SPEAKER_00: Một" + "\n" + "SPEAKER_01: Hai")
	if strings.Contains(html, "SPEAKER_") {
		t.Fatalf("còn mã máy trong HTML: %s", html)
	}
	if !strings.Contains(html, "Một") || !strings.Contains(html, "Hai") {
		t.Fatalf("mất nội dung: %s", html)
	}
}
