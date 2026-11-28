package handlers

import (
	"fmt"
	"strings"
	"testing"
)

func seg(merged []map[string]interface{}, i int) map[string]interface{} {
	return merged[i]
}

func TestMergeSegmentsWithSpeakersSplitsStraddlingChunk(t *testing.T) {
	// Khung 10–20s có ĐỔI người nói ở 15s ⇒ phải chia thành 2 mục, mỗi mục một người.
	// Bản cũ ép cả khung về một người (SPEAKER_00) và giữ nguyên toàn bộ chữ ⇒ chữ của
	// SPEAKER_01 (một nửa khung) bị gán cho SPEAKER_00.
	segments := []interface{}{
		map[string]interface{}{"text": "chao anh", "start": 10.0, "end": 20.0},
	}
	speakers := []interface{}{
		map[string]interface{}{"speaker": "SPEAKER_00", "start": 0.0, "end": 15.0},
		map[string]interface{}{"speaker": "SPEAKER_01", "start": 15.0, "end": 30.0},
	}

	merged := mergeSegmentsWithSpeakers(segments, speakers)
	if len(merged) != 2 {
		t.Fatalf("len(merged) = %d, want 2 (chia tại ranh giới người nói)", len(merged))
	}
	if got := seg(merged, 0)["speaker"]; got != "SPEAKER_00" {
		t.Fatalf("mục 0 speaker = %v, want SPEAKER_00", got)
	}
	if got := seg(merged, 1)["speaker"]; got != "SPEAKER_01" {
		t.Fatalf("mục 1 speaker = %v, want SPEAKER_01", got)
	}
	if a, b := seg(merged, 0)["start"].(float64), seg(merged, 0)["end"].(float64); a != 10.0 || b != 15.0 {
		t.Fatalf("mục 0 mốc %v-%v, want 10-15", a, b)
	}
	if a, b := seg(merged, 1)["start"].(float64), seg(merged, 1)["end"].(float64); a != 15.0 || b != 20.0 {
		t.Fatalf("mục 1 mốc %v-%v, want 15-20", a, b)
	}
	// Chữ chỉ bị CHIA, không bị đổi: ghép lại đúng văn bản gốc.
	got := fmt.Sprintf("%v %v", seg(merged, 0)["text"], seg(merged, 1)["text"])
	if got != "chao anh" {
		t.Fatalf("text ghép = %q, want %q", got, "chao anh")
	}
}

func TestSplitChunkTextConservesTextAndWordBoundaries(t *testing.T) {
	spans := []speakerSpan{
		{speaker: "A", start: 0.0, end: 4.0},
		{speaker: "B", start: 4.0, end: 7.0},
		{speaker: "A", start: 7.0, end: 10.0},
	}
	text := "mot hai ba bon nam sau bay tam chin muoi"
	pieces := splitChunkTextBySpeakerTurns(text, 0.0, 10.0, spans)
	if len(pieces) != 3 {
		t.Fatalf("len(pieces) = %d, want 3", len(pieces))
	}
	// Ghép lại đúng văn bản gốc (không mất chữ, không lặp chữ).
	joined := ""
	for i, p := range pieces {
		if i > 0 {
			joined += " "
		}
		joined += p["text"].(string)
	}
	if joined != text {
		t.Fatalf("chữ ghép = %q, want %q", joined, text)
	}
	// Không cắt giữa từ: mọi mảnh phải là dãy từ có thật trong câu gốc.
	words := map[string]bool{}
	for _, w := range strings.Fields(text) {
		words[w] = true
	}
	for _, p := range pieces {
		for _, w := range strings.Fields(p["text"].(string)) {
			if !words[w] {
				t.Fatalf("mảnh chứa từ không có trong câu gốc: %q", w)
			}
		}
	}
}

func TestMergeSegmentsWithSpeakersKeepsTinySpill(t *testing.T) {
	// Ranh giới người nói ở 9,9s trong khung 0–10s ⇒ mảnh 0,1s là vụn, phải gộp vào mảnh
	// trước chứ không sinh mục một-từ.
	segments := []interface{}{
		map[string]interface{}{"text": "mot hai ba", "start": 0.0, "end": 10.0},
	}
	speakers := []interface{}{
		map[string]interface{}{"speaker": "SPEAKER_00", "start": 0.0, "end": 9.9},
		map[string]interface{}{"speaker": "SPEAKER_01", "start": 9.9, "end": 20.0},
	}
	merged := mergeSegmentsWithSpeakers(segments, speakers)
	if len(merged) != 1 {
		t.Fatalf("len(merged) = %d, want 1 (mảnh vụn phải được gộp)", len(merged))
	}
	if got := seg(merged, 0)["speaker"]; got != "SPEAKER_00" {
		t.Fatalf("speaker = %v, want SPEAKER_00", got)
	}
	if got := seg(merged, 0)["text"]; got != "mot hai ba" {
		t.Fatalf("text = %v, want nguyên văn", got)
	}
}

func TestMergeSegmentsWithSpeakersUsesNearestWhenNoOverlap(t *testing.T) {
	segments := []interface{}{
		map[string]interface{}{"text": "silence gap", "start": 5.0, "end": 6.0},
	}
	speakers := []interface{}{
		map[string]interface{}{"speaker": "SPEAKER_01", "start": 10.0, "end": 20.0},
		map[string]interface{}{"speaker": "SPEAKER_00", "start": 0.0, "end": 3.0},
	}

	merged := mergeSegmentsWithSpeakers(segments, speakers)
	if got := seg(merged, 0)["speaker"]; got != "SPEAKER_00" {
		t.Fatalf("speaker = %v, want SPEAKER_00 (nearest: gap 2.0 to 3.0 < 4.0 to 10.0)", got)
	}
}

func TestMergeSegmentsWithSpeakersDropsInvalidSpans(t *testing.T) {
	segments := []interface{}{
		map[string]interface{}{"text": "a", "start": 10.0, "end": 12.0},
	}
	speakers := []interface{}{
		map[string]interface{}{"speaker": "", "start": 9.0, "end": 13.0},
		map[string]interface{}{"start": 9.0, "end": 13.0},
		map[string]interface{}{"speaker": "SPEAKER_00", "start": "9", "end": 13.0},
		map[string]interface{}{"speaker": "SPEAKER_00", "start": 9.0, "end": "13"},
		"not-a-map",
	}

	merged := mergeSegmentsWithSpeakers(segments, speakers)
	// Mọi mục người nói đều không hợp lệ ⇒ KHÔNG có dữ liệu tách giọng ⇒ nhãn RỖNG.
	// (Bản cũ bịa "SPEAKER_1" — người đọc tin vào một người nói chưa hề được đo.)
	if got := seg(merged, 0)["speaker"]; got != "" {
		t.Fatalf("speaker = %v, want empty (no valid diarization span)", got)
	}
}

func TestMergeSegmentsWithSpeakersEmptyInput(t *testing.T) {
	if got := mergeSegmentsWithSpeakers(nil, nil); len(got) != 0 {
		t.Fatalf("len = %d, want 0", len(got))
	}
	if got := mergeSegmentsWithSpeakers([]interface{}{}, nil); len(got) != 0 {
		t.Fatalf("len = %d, want 0", len(got))
	}
}

func TestMergeSegmentsWithSpeakersNearTieResolvedByBoundaryProximity(t *testing.T) {
	// Hai người nói chồng lấn CÙNG một khoảng (nói chồng tiếng) ⇒ khung KHÔNG có ranh giới
	// bên trong, nên câu hỏi "ai nói khung này" vẫn phải giải quyết hoà theo khoảng cách biên.
	segments := []interface{}{
		map[string]interface{}{"text": "vắt qua biên", "start": 3.0, "end": 7.0},
	}
	speakers := []interface{}{
		// Cả hai chồng lấn 4,0s và KHÔNG span nào có mốc nằm trong khung (0 và 10; 3 và 8)
		// ⇒ không chia. Hoà ⇒ xét khoảng cách từ trung điểm 5.0 tới biên gần nhất:
		// SPEAKER_00 lệch 5,0s; SPEAKER_01 lệch 2,0s ⇒ SPEAKER_01.
		map[string]interface{}{"speaker": "SPEAKER_00", "start": 0.0, "end": 10.0},
		map[string]interface{}{"speaker": "SPEAKER_01", "start": 3.0, "end": 8.0},
	}

	merged := mergeSegmentsWithSpeakers(segments, speakers)
	if len(merged) != 1 {
		t.Fatalf("len(merged) = %d, want 1 (không có ranh giới bên trong khung)", len(merged))
	}
	if got := seg(merged, 0)["speaker"]; got != "SPEAKER_01" {
		t.Fatalf("speaker = %v, want SPEAKER_01 (boundary proximity tie-break)", got)
	}
}

func TestMergeSegmentsWithSpeakersNoSpansLeavesSpeakerEmpty(t *testing.T) {
	segments := []interface{}{
		map[string]interface{}{"text": "mot", "start": 0.0, "end": 1.0},
		map[string]interface{}{"text": "hai", "start": 2.0, "end": 3.0},
	}

	// Không có dữ liệu tách giọng: nhãn phải RỖNG cho MỌI đoạn. Bản cũ dựng "SPEAKER_1",
	// "SPEAKER_2", … như thể đã nhận ra hai người nói.
	merged := mergeSegmentsWithSpeakers(segments, nil)
	for i := range merged {
		if got := seg(merged, i)["speaker"]; got != "" {
			t.Fatalf("segment %d speaker = %v, want empty (no diarization data)", i, got)
		}
	}
}

func TestNearestSpeakerPrefersContainingSpan(t *testing.T) {
	spans := []speakerSpan{
		{speaker: "SPEAKER_A", start: 0.0, end: 10.0},
		{speaker: "SPEAKER_B", start: 30.0, end: 40.0},
	}
	// Đoạn nằm GỌN trong lượt của A: câu trả lời đúng là A, không phải bỏ trống rồi bịa nhãn.
	if got := nearestSpeaker(2.0, 5.0, spans); got != "SPEAKER_A" {
		t.Fatalf("nearestSpeaker = %q, want SPEAKER_A (containing span)", got)
	}
	// Không span nào chứa và không span nào gần hơn A ⇒ A. Xa tất cả ⇒ rỗng, KHÔNG bịa.
	if got := nearestSpeaker(12.0, 13.0, spans); got != "SPEAKER_A" {
		t.Fatalf("nearestSpeaker = %q, want SPEAKER_A (nearest)", got)
	}
	if got := nearestSpeaker(2.0, 5.0, nil); got != "" {
		t.Fatalf("nearestSpeaker(nil) = %q, want empty", got)
	}
}
