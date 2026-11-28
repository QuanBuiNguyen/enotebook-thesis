package handlers

import (
	"strings"
	"testing"
)

func TestNormalizeWordsVietnamese(t *testing.T) {
	got := normalizeWords("Có ghi trong phần sinh nhật là 18 tháng 3, em cũng là cung Song Ngư?")
	want := []string{"có", "ghi", "trong", "phần", "sinh", "nhật", "là", "18", "tháng", "3",
		"em", "cũng", "là", "cung", "song", "ngư"}
	if len(got) != len(want) {
		t.Fatalf("số từ = %d, muốn %d (%v)", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("từ %d = %q, muốn %q", i, got[i], want[i])
		}
	}
}

func TestWordChangeGuard(t *testing.T) {
	base := strings.Repeat("một hai ba bốn năm sáu bảy tám chín mười ", 10) // 100 từ

	// Chỉ thêm dấu câu và viết hoa ⇒ PHẢI chấp nhận.
	got := "Một hai ba, bốn năm sáu. Bảy tám chín mười? " + strings.Repeat("một hai ba bốn năm sáu bảy tám chín mười ", 9)
	if !wordChangeOK(base, got) {
		t.Fatal("thêm dấu câu + viết hoa mà bị từ chối")
	}

	// Đổi 5 từ trên 100 (5%) ⇒ PHẢI từ chối.
	words := strings.Fields(strings.TrimSpace(base))
	for i := 0; i < 5; i++ {
		words[i] = "sai"
	}
	if wordChangeOK(base, strings.Join(words, " ")) {
		t.Fatal("đổi 5% số từ mà vẫn được chấp nhận")
	}

	// Mất 10 từ (10%) ⇒ PHẢI từ chối.
	if wordChangeOK(base, strings.Join(words[10:], " ")) {
		t.Fatal("mất 10% số từ mà vẫn được chấp nhận")
	}

	// Bản rỗng ⇒ từ chối.
	if wordChangeOK(base, "") {
		t.Fatal("bản rỗng mà vẫn được chấp nhận")
	}
}

func TestSplitBatches(t *testing.T) {
	var segs []publicSegment
	for i := 0; i < 9; i++ {
		segs = append(segs, publicSegment{Text: "đoạn số " + string(rune('a'+i)) + " có vài từ"})
	}
	batches := splitBatches(segs, 4, 1800)
	if len(batches) != 3 {
		t.Fatalf("9 đoạn / 4 mỗi lô = 3 lô, được %d: %v", len(batches), batches)
	}
	if batches[0] != "đoạn số a có vài từ đoạn số b có vài từ đoạn số c có vài từ đoạn số d có vài từ" {
		t.Fatalf("lô đầu không đúng: %q", batches[0])
	}

	// Giới hạn ký tự phải cắt trước khi đủ số đoạn.
	long := []publicSegment{{Text: strings.Repeat("x", 1200)}, {Text: strings.Repeat("y", 1200)}}
	if got := splitBatches(long, 4, 1800); len(got) != 2 {
		t.Fatalf("vượt 1800 ký tự phải tách lô, được %d", len(got))
	}

	// Đoạn rỗng bị bỏ.
	if got := splitBatches([]publicSegment{{Text: "  "}, {Text: "thật"}}, 4, 100); len(got) != 1 || got[0] != "thật" {
		t.Fatalf("đoạn rỗng phải bị bỏ: %v", got)
	}
}

func TestWordEdits(t *testing.T) {
	a := []string{"một", "hai", "ba"}
	if d := wordEdits(a, a); d != 0 {
		t.Fatalf("giống hệt phải bằng 0, được %d", d)
	}
	if d := wordEdits(a, []string{"một", "ba"}); d != 1 {
		t.Fatalf("bỏ 1 từ phải bằng 1, được %d", d)
	}
	if d := wordEdits(a, []string{"một", "hai", "bốn"}); d != 1 {
		t.Fatalf("thay 1 từ phải bằng 1, được %d", d)
	}
}
