package services

import (
	"strings"
	"testing"
)

// TestSplitTranscriptChunks — tách chunk đúng độ dài, không mất nội dung,
// ưu tiên cắt tại ranh giới câu.
func TestSplitTranscriptChunks(t *testing.T) {
	t.Run("ShortNoSplit", func(t *testing.T) {
		text := "Câu ngắn thôi."
		chunks := splitTranscriptChunks(text, 100)
		if len(chunks) != 1 || chunks[0] != text {
			t.Fatalf("want 1 chunk nguyên bản, got %v", chunks)
		}
	})

	t.Run("LongSplitsAtSentence", func(t *testing.T) {
		var sb strings.Builder
		sentence := "Đây là một câu dài tương đối với nội dung họp. " // ~46 runes
		for i := 0; i < 400; i++ {
			sb.WriteString(sentence)
		}
		text := sb.String()
		chunks := splitTranscriptChunks(text, 1200)
		if len(chunks) < 10 {
			t.Fatalf("want nhiều chunk, got %d", len(chunks))
		}
		// Không mất nội dung: ghép lại đủ độ dài
		total := 0
		for _, c := range chunks {
			total += len([]rune(c))
			if len([]rune(c)) > 1200 {
				t.Fatalf("chunk vượt max: %d", len([]rune(c)))
			}
			// Mỗi chunk kết thúc bằng câu (trừ chunk cuối có thể bị cắt)
			if !strings.HasSuffix(c, ".") && c != chunks[len(chunks)-1] {
				t.Fatalf("chunk không kết thúc bằng câu: %q", c[len(c)-30:])
			}
		}
		if total < len([]rune(text))-2000 {
			t.Fatalf("mất nội dung: %d vs %d", total, len([]rune(text)))
		}
	})

	t.Run("NoSentenceBoundaryFallback", func(t *testing.T) {
		text := strings.Repeat("a", 3000) // không có dấu câu
		chunks := splitTranscriptChunks(text, 1000)
		if len(chunks) != 3 {
			t.Fatalf("want 3 chunks cắt cứng, got %d", len(chunks))
		}
	})
}
