package services

import (
	"cohere-stt-backend/internal/models"
	"strings"
	"testing"
)

func TestFormatSegmentsAsReadableTranscriptKeepsEachSegmentOnOwnParagraph(t *testing.T) {
	segments := []models.Segment{
		{Speaker: "SPEAKER_00", Text: "hôm nay chúng ta họp về kế hoạch quý hai cần hoàn thành báo cáo trước thứ sáu.", Start: 0, End: 3},
		{Speaker: "SPEAKER_01", Text: "tôi sẽ phụ trách phần ngân sách", Start: 6, End: 9},
	}

	got := formatSegmentsAsReadableTranscript(segments)

	if !strings.Contains(got, "SPEAKER_00: Hôm nay chúng ta họp về kế hoạch quý hai cần hoàn thành báo cáo trước thứ sáu.\n\nSPEAKER_01: Tôi sẽ phụ trách phần ngân sách.") {
		t.Fatalf("complete sentences should stay as separate paragraphs:\n%s", got)
	}
}

// Realtime xé một câu nói thành nhiều segment theo chunk 3-6s — các mảnh
// cùng speaker phải được gộp lại thành 1 đoạn liền mạch.
func TestFormatSegmentsAsReadableTranscriptMergesFragmentedRealtime(t *testing.T) {
	segments := []models.Segment{
		{Speaker: "SPEAKER_00", Text: "hôm nay chúng ta họp về kế hoạch", Start: 0, End: 3},
		{Speaker: "SPEAKER_00", Text: "quý hai cần hoàn thành báo cáo trước thứ sáu", Start: 3, End: 6},
		{Speaker: "SPEAKER_01", Text: "tôi sẽ phụ trách phần ngân sách", Start: 6, End: 9},
	}

	got := formatSegmentsAsReadableTranscript(segments)

	if !strings.Contains(got, "SPEAKER_00: Hôm nay chúng ta họp về kế hoạch quý hai cần hoàn thành báo cáo trước thứ sáu.") {
		t.Fatalf("fragments of the same sentence should merge into one paragraph:\n%s", got)
	}
	if !strings.Contains(got, "\n\nSPEAKER_01: Tôi sẽ phụ trách phần ngân sách.") {
		t.Fatalf("speaker change should create a new paragraph:\n%s", got)
	}
}

func TestNormalizeTranscriptSentenceAddsQuestionMark(t *testing.T) {
	got := normalizeTranscriptSentence("anh đã gửi tài liệu chưa")
	if got != "Anh đã gửi tài liệu chưa?" {
		t.Fatalf("normalizeTranscriptSentence() = %q", got)
	}
}

func TestNormalizeTranscriptSentenceDoesNotOveruseQuestionMark(t *testing.T) {
	got := normalizeTranscriptSentence("chúng ta cần làm sao cho đúng tiến độ")
	if got != "Chúng ta cần làm sao cho đúng tiến độ." {
		t.Fatalf("normalizeTranscriptSentence() = %q", got)
	}
}
