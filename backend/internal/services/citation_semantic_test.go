package services

import (
	"testing"

	"cohere-stt-backend/internal/models"
)

// W08 — lớp "gần khớp" cho kiểm chứng trích dẫn.
//
// Vấn đề: bản ghi do ASR tạo nên model hay nghe lệch một chữ ("chị" thành "chỉ"). Trước đây câu
// trích như vậy bị TỪ CHỐI SẠCH — mất một căn cứ có thật chỉ vì một chữ, trong khi mục đích của lớp
// kiểm chứng là bắt câu trích BỊA, không phải bắt lỗi chính tả của ASR.
//
// Luật: giữ lại nhưng KHÔNG được đánh dấu "đã đối chiếu", và phải nói rõ mức khớp để người đọc biết
// đây là "lệch chữ" chứ không phải "đúng nguyên văn".

func segmentsForVerification() []models.Segment {
	return []models.Segment{
		{Text: "Chào các anh chị, hôm nay chúng ta họp về kế hoạch quý bốn.", Start: 0, End: 6, Speaker: "A"},
		{Text: "Tôi đề nghị chuyển ngân sách cho đơn vị hai sang tháng mười hai.", Start: 6, End: 12, Speaker: "B"},
		{Text: "Vậy chốt là giữ nguyên chỉ tiêu của đơn vị một.", Start: 12, End: 18, Speaker: "B"},
		{Text: "Dạ vâng ạ, em xin ghi nhận và báo lại cho phòng tài chính.", Start: 18, End: 24, Speaker: "C"},
		{Text: "Kết thúc cuộc họp, cảm ơn mọi người đã tham gia.", Start: 24, End: 30, Speaker: "A"},
	}
}

func TestVerifyCitations_KhopChinhXacVanDuocDanhDau(t *testing.T) {
	result := VerifyCitations([]SummaryCitation{{
		Claim:        "Giữ nguyên chỉ tiêu đơn vị một",
		SegmentIndex: 2,
		Quote:        "chốt là giữ nguyên chỉ tiêu của đơn vị một",
	}}, segmentsForVerification())

	if len(result.Citations) != 1 || result.Rejected != 0 || result.Fuzzy != 0 {
		t.Fatalf("khớp chính xác phải giữ nguyên, không tính là gần khớp: %+v", result)
	}
	if !result.Citations[0].Verified || result.Citations[0].MatchScore != 0 {
		t.Fatalf("khớp chính xác phải Verified và không có điểm gần khớp: %+v", result.Citations[0])
	}
}

func TestVerifyCitations_NgheLechMotChuThiGiuLaiNhungChuaDoiChieu(t *testing.T) {
	// ASR nghe "chỉ" thành "chị" (hai từ khác nghĩa, khác dấu — KHÔNG được bỏ dấu khi so khớp).
	result := VerifyCitations([]SummaryCitation{{
		Claim:        "Giữ nguyên chỉ tiêu đơn vị một",
		SegmentIndex: 2,
		Quote:        "chốt là giữ nguyên chị tiêu của đơn vị một",
	}}, segmentsForVerification())

	if result.Rejected != 0 {
		t.Fatalf("lệch một chữ mà từ chối sạch là mất căn cứ có thật (đây chính là lỗi cần chữa)")
	}
	if len(result.Citations) != 1 {
		t.Fatalf("phải giữ lại đúng một trích dẫn, nhận %d", len(result.Citations))
	}
	cite := result.Citations[0]
	if cite.Verified {
		t.Fatal("câu trích lệch chữ KHÔNG được đánh dấu đã đối chiếu — nói dối người đọc")
	}
	if cite.MatchScore < fuzzyMatchThreshold || cite.MatchScore >= 1 {
		t.Fatalf("điểm khớp phải nằm trong [%.2f, 1), nhận %.2f", fuzzyMatchThreshold, cite.MatchScore)
	}
	if cite.SegmentIndex != 2 {
		t.Fatalf("phải trỏ đúng đoạn 2, nhận %d", cite.SegmentIndex)
	}
	if cite.Start != 12 || cite.End != 18 {
		t.Fatalf("phải gắn mốc thời gian để UI nhảy tới audio, nhận %.0f-%.0f", cite.Start, cite.End)
	}
	if cite.Speaker != "B" {
		t.Fatalf("phải điền người nói của đoạn, nhận %q", cite.Speaker)
	}
	if result.Fuzzy != 1 {
		t.Fatalf("phải đếm riêng số câu gần khớp, nhận %d", result.Fuzzy)
	}
}

func TestVerifyCitations_CauKhacNghiaThiTuChoi(t *testing.T) {
	result := VerifyCitations([]SummaryCitation{{
		Claim:        "Đã thống nhất tăng ngân sách đơn vị ba",
		SegmentIndex: 1,
		Quote:        "thống nhất tăng ngân sách cho đơn vị ba trong quý sau",
	}}, segmentsForVerification())

	if len(result.Citations) != 0 || result.Rejected != 1 {
		t.Fatalf("câu trích không có trong bản ghi phải bị TỪ CHỐI, nhận %+v", result)
	}
	if result.Fuzzy != 0 {
		t.Fatalf("bị từ chối thì không được tính là gần khớp, nhận %d", result.Fuzzy)
	}
}

// Đảo thứ tự từ là câu khác nghĩa ⇒ không được coi là "gần khớp" chỉ vì dùng cùng bộ từ.
func TestVerifyCitations_DaoThuTuTuKhongDuocCoiLaGanKhop(t *testing.T) {
	result := VerifyCitations([]SummaryCitation{{
		Claim:        "Đảo thứ tự",
		SegmentIndex: 1,
		Quote:        "tháng mười hai sang đơn vị hai ngân sách chuyển",
	}}, segmentsForVerification())

	if len(result.Citations) != 0 {
		t.Fatalf("cùng bộ từ nhưng sai thứ tự thì không phải căn cứ, nhận %+v", result.Citations[0])
	}
}

// Số tiền bị đổi vẫn cho điểm tương đồng rất cao (câu dài), nên phải chặn riêng theo token định lượng.
func TestVerifyCitations_DoiSoTienThiTuChoi(t *testing.T) {
	result := VerifyCitations([]SummaryCitation{{
		Claim:        "Chuyển ngân sách cho đơn vị hai",
		SegmentIndex: 1,
		Quote:        "đề nghị chuyển năm trăm triệu ngân sách cho đơn vị hai sang tháng mười hai",
	}}, segmentsForVerification())

	if len(result.Citations) != 0 {
		t.Fatalf("thêm số tiền không có trong bản ghi ⇒ phải từ chối, nhận %+v", result.Citations[0])
	}
}

// Chỉ dò trong cửa sổ hẹp: câu hao hao ở đoạn cách xa không phải căn cứ cho nhận định này.
func TestVerifyCitations_KhongDoRaNgoaiCuaSo(t *testing.T) {
	result := VerifyCitations([]SummaryCitation{{
		Claim:        "Nói về kế hoạch quý bốn",
		SegmentIndex: 3,
		Quote:        "hôm nay chúng ta họp về kế hoạch quý bốn của đơn vị",
	}}, segmentsForVerification())

	if len(result.Citations) != 0 {
		t.Fatalf("đoạn 0 cách đoạn 3 quá xa, không được nhận làm căn cứ: %+v", result.Citations[0])
	}
}

func TestVerifyCitations_TrichDanNganKhongDuDeKetLuan(t *testing.T) {
	// Hai token lệch một chữ ("chị tiêu" so với "chỉ tiêu" trong bản ghi) là quá ít để kết luận:
	// ngưỡng gần khớp đòi tối thiểu fuzzyMinTokens token, thà bỏ sót còn hơn nhận bừa.
	result := VerifyCitations([]SummaryCitation{{
		Claim:        "Ngắn",
		SegmentIndex: 2,
		Quote:        "chị tiêu",
	}}, segmentsForVerification())

	if len(result.Citations) != 0 {
		t.Fatalf("trích dẫn quá ngắn không đủ để kết luận gần khớp: %+v", result.Citations[0])
	}
	if result.Fuzzy != 0 {
		t.Fatalf("không được tính là gần khớp, nhận %d", result.Fuzzy)
	}
}

// Câu gần khớp phải trỏ được sang đoạn lân cận khi chỉ số model đưa ra bị lệch một đoạn.
func TestVerifyCitations_GanKhopSuaDuocChiSoDoan(t *testing.T) {
	result := VerifyCitations([]SummaryCitation{{
		Claim:        "Chuyển ngân sách",
		SegmentIndex: 2,
		Quote:        "đề nghị chuyển ngân sách cho đơn vị hai sang tháng mười hai",
	}}, segmentsForVerification())

	if len(result.Citations) != 1 {
		t.Fatalf("phải giữ lại trích dẫn, nhận %+v", result)
	}
	cite := result.Citations[0]
	if cite.SegmentIndex != 1 || !cite.Corrected {
		t.Fatalf("phải sửa chỉ số về đoạn thật (1) và đánh dấu Corrected, nhận %d/%v", cite.SegmentIndex, cite.Corrected)
	}
	if result.Corrected != 1 {
		t.Fatalf("phải đếm được số chỉ số đã sửa, nhận %d", result.Corrected)
	}
}

func TestLongestCommonSubsequence_DemTheoDungThuTu(t *testing.T) {
	cases := []struct {
		left, right []string
		want        int
	}{
		{[]string{"a", "b", "c"}, []string{"a", "b", "c"}, 3},
		{[]string{"a", "b", "c"}, []string{"c", "b", "a"}, 1},
		{[]string{"a", "b"}, []string{"x", "y"}, 0},
		{[]string{"a", "x", "b"}, []string{"a", "b"}, 2},
	}
	for _, tc := range cases {
		if got := longestCommonSubsequence(tc.left, tc.right); got != tc.want {
			t.Fatalf("LCS(%v,%v) = %d, mong đợi %d", tc.left, tc.right, got, tc.want)
		}
	}
}
