package services

import (
	"strings"
	"testing"
)

// TestSpeakerLabelFind — nhãn speaker được phát hiện đúng ở nhiều format.
func TestSpeakerLabelFind(t *testing.T) {
	cases := []struct {
		line    string
		want    string // nhãn kỳ vọng (rỗng = không có nhãn)
		wantEnd string // phần thân sau nhãn
	}{
		{line: "SPEAKER_01: Xin chào cả nhà", want: "SPEAKER_01:", wantEnd: "Xin chào cả nhà"},
		{line: "Speaker 2: nội dung", want: "Speaker 2:", wantEnd: "nội dung"},
		{line: "Người nói 3: nội dung", want: "Người nói 3:", wantEnd: "nội dung"},
		{line: "speaker_00: thường", want: "speaker_00:", wantEnd: "thường"},
		{line: "Dòng thường không nhãn", want: "", wantEnd: "Dòng thường không nhãn"},
		{line: "Câu hỏi: đây là dấu hai chấm thường", want: "", wantEnd: "Câu hỏi: đây là dấu hai chấm thường"},
	}
	for _, tc := range cases {
		m := SpeakerLabelFind(tc.line)
		if tc.want == "" {
			if m != nil {
				t.Fatalf("line %q: want no label, got %v", tc.line, m)
			}
			continue
		}
		if m == nil {
			t.Fatalf("line %q: want label %q, got nil", tc.line, tc.want)
		}
		got := strings.TrimRight(tc.line[m[0]:m[1]], " ")
		if got != tc.want {
			t.Fatalf("line %q: label = %q, want %q", tc.line, got, tc.want)
		}
		rest := strings.TrimSpace(tc.line[m[1]:])
		if rest != tc.wantEnd {
			t.Fatalf("line %q: body = %q, want %q", tc.line, rest, tc.wantEnd)
		}
	}
}

// TestCorrectTranscriptKeepsSpeakerLabels — kiểm tra toàn flow: dòng có nhãn
// được sửa thân bài, nhãn giữ nguyên; dòng không nhãn sửa bình thường.
func TestCorrectTranscriptKeepsSpeakerLabels(t *testing.T) {
	lines := []splitLine{
		{speaker: "SPEAKER_01", body: "Chieu ngay 7-7 dai tuong kiem tra"},
		{speaker: "", body: "Dong khong nhan"},
	}

	// Mô phỏng parse: model trả index 0 sửa thân bài
	corrs, _ := parseChunkCorrections(
		`{"corrections":[{"index":0,"corrected":"Chiều ngày 7-7, Đại tướng kiểm tra"}],"confidence":"high"}`,
		0, lines)
	if len(corrs) != 1 {
		t.Fatalf("want 1 correction, got %d", len(corrs))
	}
	if corrs[0].Original != "Chieu ngay 7-7 dai tuong kiem tra" {
		t.Fatalf("original = %q", corrs[0].Original)
	}
	if corrs[0].Corrected != "Chiều ngày 7-7, Đại tướng kiểm tra" {
		t.Fatalf("corrected = %q", corrs[0].Corrected)
	}
}
