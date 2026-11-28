package services

import (
	"testing"

	"cohere-stt-backend/internal/models"
)

// W08 — kiểm chứng trích dẫn (AI-02): chỉ số đúng nhưng câu trích dẫn không có
// thật trong transcript thì phải bị TỪ CHỐI, không được làm "căn cứ" cho biên bản.

func segmentsFixture() []models.Segment {
	return []models.Segment{
		{Text: "Chào mừng các anh chị đến với cuộc họp về kế hoạch quý bốn.", Start: 0, End: 5, Speaker: "Chủ trì"},
		{Text: "Ngân sách dự kiến cho quý bốn là năm trăm triệu đồng.", Start: 5, End: 12, Speaker: "Kế toán"},
		{Text: "Chúng tôi sẽ hoàn thành báo cáo trước ngày ba mươi tháng mười hai.", Start: 12, End: 20, Speaker: "Kế toán"},
		{Text: "Ngân sách dự kiến cho quý bốn là năm trăm triệu đồng.", Start: 20, End: 26, Speaker: "Chủ trì"},
	}
}

func TestVerifyCitations_RejectsInventedQuoteWithValidIndex(t *testing.T) {
	cites := []SummaryCitation{
		{Claim: "Ngân sách đã được duyệt", SegmentIndex: 1, Quote: "Ngân sách đã được duyệt là tám trăm triệu đồng"},
	}
	got := VerifyCitations(cites, segmentsFixture())
	if len(got.Citations) != 0 {
		t.Fatalf("câu trích dẫn không có trong transcript phải bị từ chối: %+v", got.Citations)
	}
	if got.Rejected != 1 {
		t.Fatalf("phải đếm 1 trích dẫn bị từ chối, nhận %d", got.Rejected)
	}
}

func TestVerifyCitations_KeepsTrueQuoteAndStampsAudioPosition(t *testing.T) {
	cites := []SummaryCitation{
		{Claim: "Ngân sách quý bốn", SegmentIndex: 1, Quote: "Ngân sách dự kiến cho quý bốn là năm trăm triệu đồng"},
	}
	got := VerifyCitations(cites, segmentsFixture())
	if len(got.Citations) != 1 || got.Rejected != 0 {
		t.Fatalf("trích dẫn thật phải được giữ: %+v (từ chối %d)", got.Citations, got.Rejected)
	}
	cite := got.Citations[0]
	if !cite.Verified {
		t.Error("trích dẫn khớp phải được đánh dấu đã kiểm chứng")
	}
	if cite.Start != 5 || cite.End != 12 || cite.Speaker != "Kế toán" {
		t.Errorf("phải gắn mốc thời gian/người nói của đoạn: %+v", cite)
	}
	if cite.Corrected {
		t.Error("chỉ số đã đúng thì không được đánh dấu sửa")
	}
}

func TestVerifyCitations_NormalizesCasePunctuationAndSpacing(t *testing.T) {
	// "30/12" viết bằng chữ số so với "ba mươi tháng mười hai" trong bản ghi: lớp gần khớp KHÔNG tha
	// cho token định lượng/thời gian (hệ thống không có bộ đọc ngày tiếng Việt nên không biết hai cách
	// viết này là cùng một ngày). Thà từ chối còn hơn giữ một con số chưa được kiểm — giữ nguyên hợp
	// đồng cũ của phép thử này.
	cites := []SummaryCitation{
		{Claim: "a", SegmentIndex: 2, Quote: "  chúng tôi   SẼ HOÀN THÀNH báo cáo, trước ngày 30/12! "},
	}
	got := VerifyCitations(cites, segmentsFixture())
	if len(got.Citations) != 0 || got.Rejected != 1 {
		t.Fatalf("mốc thời gian viết khác dạng phải bị từ chối: %+v", got.Citations)
	}

	// Đổi hẳn mốc thời gian (tháng mười hai → tháng giêng) là ĐỔI NGHĨA: điểm tương đồng của câu dài
	// vẫn rất cao (0.92) nên nếu chỉ dựa vào ngưỡng thì hạn chót bị đổi vẫn lọt.
	wrongDate := VerifyCitations([]SummaryCitation{
		{Claim: "c", SegmentIndex: 2, Quote: "chúng tôi sẽ hoàn thành báo cáo trước ngày ba mươi tháng giêng"},
	}, segmentsFixture())
	if len(wrongDate.Citations) != 0 || wrongDate.Rejected != 1 {
		t.Fatalf("đổi mốc thời gian phải bị từ chối: %+v", wrongDate.Citations)
	}

	ok := VerifyCitations([]SummaryCitation{
		{Claim: "b", SegmentIndex: 2, Quote: "CHÚNG TÔI sẽ hoàn thành báo cáo trước ngày ba mươi tháng mười hai."},
	}, segmentsFixture())
	if len(ok.Citations) != 1 || !ok.Citations[0].Verified {
		t.Fatalf("khác hoa/thường và dấu câu phải được chấp nhận và đánh dấu đã đối chiếu: %+v", ok.Citations)
	}
}

func TestVerifyCitations_RejectsDiacriticMismatch(t *testing.T) {
	cites := []SummaryCitation{
		{Claim: "Ngân sách", SegmentIndex: 1, Quote: "ngan sach du kien cho quy bon la nam tram trieu dong"},
	}
	got := VerifyCitations(cites, segmentsFixture())
	if len(got.Citations) != 0 {
		t.Fatal("bỏ dấu làm câu khác nghĩa vẫn khớp — phải bị từ chối")
	}
}

func TestVerifyCitations_CorrectsNearbyIndex(t *testing.T) {
	cites := []SummaryCitation{
		{Claim: "Hạn báo cáo", SegmentIndex: 1, Quote: "Chúng tôi sẽ hoàn thành báo cáo trước ngày ba mươi tháng mười hai"},
	}
	got := VerifyCitations(cites, segmentsFixture())
	if len(got.Citations) != 1 {
		t.Fatalf("trích dẫn nằm ở đoạn lân cận phải được giữ: %+v", got.Citations)
	}
	cite := got.Citations[0]
	if cite.SegmentIndex != 2 || !cite.Corrected {
		t.Fatalf("chỉ số phải được sửa về đoạn đúng (2) và đánh dấu đã sửa: %+v", cite)
	}
}

func TestVerifyCitations_RejectsFarIndex(t *testing.T) {
	segs := []models.Segment{
		{Text: "Chào mừng các anh chị đến với cuộc họp về kế hoạch quý bốn.", Start: 0, End: 5, Speaker: "Chủ trì"},
		{Text: "Kết thúc cuộc họp, cảm ơn các anh chị đã tham dự.", Start: 26, End: 30, Speaker: "Chủ trì"},
		{Text: "Báo cáo tài chính năm sẽ nộp cho cơ quan cấp trên.", Start: 30, End: 35, Speaker: "Kế toán"},
		{Text: "Mọi người kiểm tra lại số liệu trước khi công bố.", Start: 35, End: 40, Speaker: "Chủ trì"},
		{Text: "Chúng tôi sẽ hoàn thành báo cáo trước ngày ba mươi tháng mười hai.", Start: 40, End: 45, Speaker: "Thư ký"},
	}
	cites := []SummaryCitation{
		{Claim: "Hạn báo cáo", SegmentIndex: 0, Quote: "Chúng tôi sẽ hoàn thành báo cáo trước ngày ba mươi tháng mười hai"},
	}
	got := VerifyCitations(cites, segs)
	if len(got.Citations) != 0 {
		t.Fatalf("gán sai đoạn ở xa thì phải bị từ chối: %+v", got.Citations)
	}
}

func TestVerifyCitations_DuplicateSentencePrefersCitedIndex(t *testing.T) {
	cites := []SummaryCitation{
		{Claim: "Kế toán nói", SegmentIndex: 1, Quote: "Ngân sách dự kiến cho quý bốn là năm trăm triệu đồng"},
		{Claim: "Chủ trì nhắc lại", SegmentIndex: 3, Quote: "Ngân sách dự kiến cho quý bốn là năm trăm triệu đồng"},
	}
	got := VerifyCitations(cites, segmentsFixture())
	if len(got.Citations) != 2 {
		t.Fatalf("cả hai trích dẫn đều có thật: %+v", got.Citations)
	}
	if got.Citations[0].SegmentIndex != 1 || got.Citations[1].SegmentIndex != 3 {
		t.Fatalf("câu lặp phải giữ đúng đoạn được trỏ tới: %+v", got.Citations)
	}
	if got.Citations[0].Speaker == got.Citations[1].Speaker {
		t.Error("người nói phải lấy theo đoạn tương ứng")
	}
}

func TestVerifyCitations_QuoteSpanningTwoSegments(t *testing.T) {
	segs := []models.Segment{
		{Text: "Chúng tôi sẽ hoàn thành báo cáo", Start: 0, End: 4, Speaker: "Kế toán"},
		{Text: "trước ngày ba mươi tháng mười hai năm nay.", Start: 4, End: 9, Speaker: "Kế toán"},
	}
	got := VerifyCitations([]SummaryCitation{
		{Claim: "Hạn nộp", SegmentIndex: 0, Quote: "hoàn thành báo cáo trước ngày ba mươi tháng mười hai"},
	}, segs)
	if len(got.Citations) != 1 {
		t.Fatalf("trích dẫn vắt qua hai đoạn phải được chấp nhận: %+v", got.Citations)
	}
}

func TestVerifyCitations_RejectsEmptyAndTooShortQuotes(t *testing.T) {
	got := VerifyCitations([]SummaryCitation{
		{Claim: "Thiếu câu trích dẫn", SegmentIndex: 1, Quote: ""},
		{Claim: "Quá ngắn", SegmentIndex: 1, Quote: "Ngân"},
		{Claim: "", SegmentIndex: 1, Quote: "Ngân sách dự kiến cho quý bốn"},
	}, segmentsFixture())
	if len(got.Citations) != 0 || got.Rejected != 3 {
		t.Fatalf("phải từ chối cả ba: %+v (từ chối %d)", got.Citations, got.Rejected)
	}
}

func TestVerifyCitations_WithoutTranscriptKeepsButMarksUnverified(t *testing.T) {
	got := VerifyCitations([]SummaryCitation{
		{Claim: "Không có transcript để đối chiếu", SegmentIndex: 0, Quote: "Ngân sách dự kiến cho quý bốn là năm trăm triệu đồng"},
	}, nil)
	if len(got.Citations) != 1 {
		t.Fatalf("không có transcript thì giữ lại để người đọc tự xem: %+v", got.Citations)
	}
	if got.Citations[0].Verified {
		t.Fatal("không có transcript thì KHÔNG được đánh dấu đã kiểm chứng")
	}
	if got.Rejected != 0 {
		t.Fatalf("không có transcript không phải lỗi của model: %d", got.Rejected)
	}
}
