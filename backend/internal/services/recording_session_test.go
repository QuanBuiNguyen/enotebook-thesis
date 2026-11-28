package services

import (
	"strings"
	"testing"
)

// W11 — đo mất/trùng gói và lệch thời gian của phiên thu âm.
// Đây là hàm thuần: mọi khẳng định dưới đây là số liệu máy chủ thực sự đếm được.

func observe(s *RecordingSession, seq int, startMs float64) (bool, string) {
	// 1 gói = 16000 mẫu = 1000ms audio ở 16kHz.
	return s.Observe(seq, true, startMs, 16000, 16000)
}

func TestRecordingSession_SequentialChunksAreForwarded(t *testing.T) {
	s := NewRecordingSession("rec-1", 213, 7)
	for i := 0; i < 5; i++ {
		ok, reason := observe(s, i, float64(i)*1000)
		if !ok {
			t.Fatalf("gói %d phải được chuyển tiếp, nhận %q", i, reason)
		}
	}
	stats := s.Snapshot()
	if stats.ChunksForwarded != 5 || stats.ChunksReceived != 5 {
		t.Fatalf("số liệu sai: %+v", stats)
	}
	if stats.DuplicatesDropped != 0 || stats.Gaps != 0 || stats.OutOfOrderDropped != 0 {
		t.Fatalf("phiên liền mạch không được báo lỗi: %+v", stats)
	}
	if stats.DriftMaxMillis != 0 {
		t.Fatalf("không có lệch thời gian khi audio khớp: %.1f", stats.DriftMaxMillis)
	}
	if s.HasProblems() {
		t.Fatal("phiên sạch không được coi là có vấn đề")
	}
}

func TestRecordingSession_DuplicateAndReorderedChunksAreDroppedButCounted(t *testing.T) {
	s := NewRecordingSession("rec-2", 213, 7)
	observe(s, 0, 0)
	observe(s, 1, 1000)
	// Gói 3 tới trước (mạng đảo thứ tự) ⇒ sinh lỗ hổng, gói 2 tới muộn.
	if ok, _ := observe(s, 3, 3000); !ok {
		t.Fatal("gói tới trước nhưng chưa từng nhận vẫn đi tiếp")
	}
	if ok, reason := observe(s, 2, 2000); ok || reason != "out_of_order" {
		t.Fatalf("gói muộn chưa từng nhận phải bị bỏ (out_of_order), nhận ok=%v reason=%q", ok, reason)
	}
	// Trình duyệt gửi lại gói đã nhận sau khi kết nối lại ⇒ bỏ, không đẩy sang ASR.
	if ok, reason := observe(s, 3, 3000); ok || reason != "duplicate" {
		t.Fatalf("gói gửi lại phải bị bỏ (duplicate), nhận ok=%v reason=%q", ok, reason)
	}
	if ok, reason := observe(s, 3, 3000); ok || reason != "duplicate" {
		t.Fatalf("gói gửi lại lần hai cũng phải bị bỏ, nhận ok=%v reason=%q", ok, reason)
	}
	// Dãy tiếp tục bình thường sau các lần bỏ.
	if ok, _ := observe(s, 4, 4000); !ok {
		t.Fatal("sau khi bỏ gói trùng, dãy phải tiếp tục được")
	}

	stats := s.Snapshot()
	if stats.DuplicatesDropped != 2 || stats.OutOfOrderDropped != 1 {
		t.Fatalf("đếm sai: %+v", stats)
	}
	// 7 gói được gửi tới: 4 chuyển tiếp (0,1,3,4), 2 trùng, 1 lệch thứ tự.
	if stats.ChunksReceived != 7 || stats.ChunksForwarded != 4 {
		t.Fatalf("đếm nhận/chuyển tiếp sai: %+v", stats)
	}
	if stats.LastSeq != 4 || stats.ExpectedNextSeq != 5 {
		t.Fatalf("mốc số thứ tự sai: %+v", stats)
	}
	if !s.HasProblems() {
		t.Fatal("có gói bị bỏ thì phải báo là có vấn đề")
	}
}

func TestRecordingSession_GapsAreCountedWithMissingAmount(t *testing.T) {
	s := NewRecordingSession("rec-3", 213, 7)
	observe(s, 0, 0)
	observe(s, 1, 1000)
	// Mất 3 gói (2,3,4) rồi tới 5.
	if ok, _ := observe(s, 5, 5000); !ok {
		t.Fatal("gói sau lỗ hổng vẫn phải được chuyển tiếp")
	}
	observe(s, 6, 6000)

	stats := s.Snapshot()
	if stats.Gaps != 1 || stats.MissingChunks != 3 {
		t.Fatalf("lỗ hổng phải là 1 lỗ hổng / 3 gói thiếu, nhận %+v", stats)
	}
	if stats.ChunksForwarded != 4 {
		t.Fatalf("chỉ gói thật sự nhận mới được chuyển tiếp: %+v", stats)
	}
}

func TestRecordingSession_LegacyStreamsWithoutSequenceAreNeverDropped(t *testing.T) {
	s := NewRecordingSession("rec-4", 213, 7)
	for i := 0; i < 4; i++ {
		ok, reason := s.Observe(0, false, 0, 16000, 16000)
		if !ok || reason != "legacy" {
			t.Fatalf("gói không có số thứ tự phải luôn được chuyển tiếp, nhận %v %q", ok, reason)
		}
	}
	stats := s.Snapshot()
	if stats.LegacyChunks != 4 || stats.ChunksForwarded != 4 || stats.DuplicatesDropped != 0 {
		t.Fatalf("chế độ cũ không được dính dedupe: %+v", stats)
	}
	if stats.HadSequenceNumber {
		t.Fatal("phiên không có số thứ tự thì không được đánh dấu là có")
	}
	line := s.LogLine()
	if !strings.Contains(line, "không có số thứ tự") {
		t.Fatalf("log phải nói rõ chế độ cũ: %q", line)
	}
}

func TestRecordingSession_DriftMeasuresAudioThatNeverArrived(t *testing.T) {
	s := NewRecordingSession("rec-5", 213, 7)
	// 10 gói liền mạch: audio máy chủ nhận = mốc trình duyệt khai ⇒ không lệch.
	for i := 0; i < 10; i++ {
		observe(s, i, float64(i)*1000)
	}
	if stats := s.Snapshot(); stats.DriftMaxMillis > 1 {
		t.Fatalf("phiên liền mạch phải gần như không lệch, nhận %.1f", stats.DriftMaxMillis)
	}
	// Mất 2 gói (10, 11) nhưng trình duyệt vẫn khai mốc thật ⇒ lệch 2000ms.
	observe(s, 12, 12000)
	stats := s.Snapshot()
	if stats.DriftMaxMillis < 1900 || stats.DriftMaxMillis > 2100 {
		t.Fatalf("lệch phải ~2000ms, nhận %.1f", stats.DriftMaxMillis)
	}
	if !s.HasProblems() {
		t.Fatal("lệch ≥1s phải được coi là có vấn đề")
	}
	line := s.LogLine()
	for _, want := range []string{"lệch thời gian", "lỗ hổng"} {
		if !strings.Contains(line, want) {
			t.Fatalf("log phải có %q: %q", want, line)
		}
	}
}

func TestRecordingSession_RegistryKeepsOnlyOwnSessionsAndLatestFirst(t *testing.T) {
	ResetRecordingSessionsForTest()
	t.Cleanup(ResetRecordingSessionsForTest)

	for i := 0; i < 3; i++ {
		s := NewRecordingSession("", 213, 7)
		observe(s, 0, 0)
		RecordRecordingSession(s.Snapshot())
	}
	mine := NewRecordingSession("", 213, 8)
	observe(mine, 0, 0)
	RecordRecordingSession(mine.Snapshot())
	// Phiên không có gói nào thì không lưu.
	RecordRecordingSession(NewRecordingSession("", 213, 7).Snapshot())

	if got := len(RecentRecordingSessions(7)); got != 3 {
		t.Fatalf("người dùng 7 phải có 3 phiên, nhận %d", got)
	}
	if got := len(RecentRecordingSessions(8)); got != 1 {
		t.Fatalf("người dùng 8 phải có 1 phiên, nhận %d", got)
	}
	if got := len(RecentRecordingSessions(99)); got != 0 {
		t.Fatalf("người dùng khác không được thấy phiên nào, nhận %d", got)
	}
}
