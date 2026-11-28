package services

import (
	"testing"
)

// Ràng buộc đã đo 2026-10-04: cặp `min_chunk_size > chunk_size` bị bộ chia khung realtime TỪ CHỐI
// ⇒ phiên chết sau ~0,1 giây, không có biên bản (0/6 lượt). Chuẩn hoá khi lưu PHẢI kẹp lại.
// Xem docs/sua-quy-tac-cham-va-ab-realtime-2026-10-04.md (mục 4).
func TestNormalizeAsrConfigInput_KhongDeMinLonHonChunk(t *testing.T) {
	cases := []struct {
		ten       string
		chunk     float64
		min       float64
		mongChunk float64
		mongMin   float64
	}{
		{"cặp realtime đang dùng (3,0 · 0,6) giữ nguyên", 3.0, 0.6, 3.0, 0.6},
		{"cặp tệp chuẩn đang giao (10,0 · 3,5) giữ nguyên", 10.0, 3.5, 10.0, 3.5},
		{"cặp LÀM CHẾT PHIÊN realtime (3,0 · 3,5) bị kẹp", 3.0, 3.5, 3.0, 3.0},
		{"min = 0 lấy 3,5 rồi kẹp theo chunk", 2.0, 0, 2.0, 2.0},
	}
	for _, c := range cases {
		in := &AsrConfigInput{ChunkSize: c.chunk, MinChunkSize: c.min}
		normalizeAsrConfigInput(in)
		if in.MinChunkSize > in.ChunkSize+1e-9 {
			t.Fatalf("%s: min_chunk_size %v vẫn lớn hơn chunk_size %v sau chuẩn hoá",
				c.ten, in.MinChunkSize, in.ChunkSize)
		}
		if in.ChunkSize != c.mongChunk || in.MinChunkSize != c.mongMin {
			t.Fatalf("%s: nhận (chunk=%v, min=%v), mong đợi (chunk=%v, min=%v)",
				c.ten, in.ChunkSize, in.MinChunkSize, c.mongChunk, c.mongMin)
		}
	}
}
