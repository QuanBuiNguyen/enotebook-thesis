package services

import (
	"strings"
	"testing"

	"cohere-stt-backend/internal/models"
)

// TestMergeShortSegments — gộp mảnh câu realtime cùng speaker.
func TestMergeShortSegments(t *testing.T) {
	segs := []models.Segment{
		{Text: "Bước vào", Speaker: "SPEAKER_1", Start: 0, End: 1.2},
		{Text: "trạng thái này trong mỗi trận đấu", Speaker: "SPEAKER_1", Start: 1.2, End: 3.5},
		{Text: "bạn sẽ chơi ở một đẳng cấp mới.", Speaker: "SPEAKER_1", Start: 3.5, End: 6.0},
		{Text: "Đây là điều kiện thứ hai.", Speaker: "SPEAKER_1", Start: 6.0, End: 8.0},
		{Text: "Người khác nói chuyện.", Speaker: "SPEAKER_2", Start: 8.0, End: 10.0},
	}

	merged := mergeShortSegments(segs, 600)

	// 3 segment đầu gộp thành 1 (câu chưa kết thúc + cùng speaker)
	// segment 4 kết thúc bằng "." nên tách; segment 5 khác speaker nên tách
	if len(merged) != 3 {
		t.Fatalf("want 3 merged segments, got %d: %+v", len(merged), merged)
	}
	first := merged[0].Text
	if !strings.Contains(first, "Bước vào trạng thái này trong mỗi trận đấu bạn sẽ chơi") {
		t.Fatalf("merge sai nội dung: %q", first)
	}
	if !strings.HasSuffix(first, "cấp mới.") {
		t.Fatalf("merge phải dừng ở dấu kết câu: %q", first)
	}
	if merged[1].Text != "Đây là điều kiện thứ hai." {
		t.Fatalf("segment sau dấu câu không được gộp: %q", merged[1].Text)
	}
	if merged[2].Speaker != "SPEAKER_2" {
		t.Fatalf("speaker khác không được gộp: %+v", merged[2])
	}
	// End của segment gộp = max end
	if merged[0].End != 6.0 {
		t.Fatalf("End phải là max: got %v", merged[0].End)
	}
}

// TestMergeShortSegments_MaxLen — không gộp khi vượt maxRunes.
func TestMergeShortSegments_MaxLen(t *testing.T) {
	long1 := strings.Repeat("a", 300)
	long2 := strings.Repeat("b", 300)
	segs := []models.Segment{
		{Text: long1, Speaker: "S1", Start: 0, End: 1},
		{Text: long2, Speaker: "S1", Start: 1, End: 2},
	}
	merged := mergeShortSegments(segs, 600) // tổng 601 > 600
	if len(merged) != 2 {
		t.Fatalf("vượt max không được gộp: got %d", len(merged))
	}
}
