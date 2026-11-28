package models

import "time"

// W08 — phiên bản transcript.
//
// Biên bản AI phải trỏ được về ĐÚNG phiên bản transcript đã sinh ra nó: khi
// transcript bị sửa (sửa câu, sửa tài liệu, ASR chạy lại), biên bản cũ trở thành
// cũ (stale) và phải nhìn ra được, thay vì lặng lẽ trộn nội dung của hai phiên
// bản khác nhau.
type TranscriptRevision struct {
	ID           uint `gorm:"primaryKey" json:"id"`
	MeetingID    uint `gorm:"not null;index" json:"meeting_id"`
	TranscriptID uint `gorm:"index" json:"transcript_id"`
	// Revision — số phiên bản, tăng dần từ 1 trong phạm vi một cuộc họp.
	Revision int `gorm:"not null" json:"revision"`
	// Source — nguồn tạo phiên bản: asr | correction | document | import.
	Source string `gorm:"size:32" json:"source"`
	// SegmentsHash — băm nội dung đã chuẩn hoá; chỉ ghi phiên bản mới khi khác.
	SegmentsHash string `gorm:"size:64;index" json:"segments_hash"`
	SegmentCount int    `json:"segment_count"`
	// SnapshotText — ảnh chụp nội dung bản ghi tại ĐÚNG thời điểm ghi phiên bản,
	// mỗi đoạn một dòng "Người nói: nội dung". Rỗng ⇒ phiên bản ghi trước khi có
	// ảnh chụp; KHÔNG hồi tố được nên giao diện phải nói rõ là thiếu, không được
	// dựng lại từ nội dung hiện tại (làm vậy là diff hai phiên bản khác nhau).
	SnapshotText string `gorm:"type:text" json:"-"`
	// SnapshotTruncated — ảnh chụp bị cắt vì quá dài; diff phải nói rõ là không đầy đủ.
	SnapshotTruncated bool      `json:"snapshot_truncated"`
	CreatedAt         time.Time `gorm:"autoCreateTime" json:"created_at"`
}
