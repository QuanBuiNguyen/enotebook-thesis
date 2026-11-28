package handlers

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cohere-stt-backend/internal/services"
)

// W08 phần giao diện — khối trích dẫn của biên bản.
//
// Vì sao kiểm kỹ ở đây: trích dẫn là thứ duy nhất khiến biên bản do AI viết có thể bị đối chiếu
// ngược lại với bản ghi. Nếu nút nhảy sai chỉ số đoạn, hoặc câu trích bị chèn thẳng vào HTML,
// thì người đọc bị dẫn tới chỗ bản ghi KHÔNG nói điều đó — tệ hơn cả việc không có trích dẫn.

func TestFormatClock(t *testing.T) {
	cases := []struct {
		seconds float64
		want    string
	}{
		{0, "00:00"},
		{9, "00:09"},
		{65, "01:05"},
		{600, "10:00"},
		{3725, "1:02:05"},
		{-4, "00:00"},
	}
	for _, c := range cases {
		if got := formatClock(c.seconds); got != c.want {
			t.Errorf("formatClock(%v) = %q, mong %q", c.seconds, got, c.want)
		}
	}
}

func TestRenderSummaryCitations_TrichDanBamDuoc(t *testing.T) {
	cites := []services.SummaryCitation{{
		Claim: "Đơn vị thống nhất chuyển sang quy trình mới", SegmentIndex: 7,
		Quote: "thống nhất chuyển sang quy trình mới từ tháng sau", Verified: true,
		Start: 65.4, End: 72.9, Speaker: "SPEAKER_02",
	}}

	html := renderSummaryCitations(cites, nil)

	if !strings.Contains(html, `onclick="enoteJumpToSegment(7, 65.400)"`) {
		t.Fatalf("nút nhảy phải trỏ đúng chỉ số đoạn + mốc thời gian:\n%s", html)
	}
	if !strings.Contains(html, "01:05") {
		t.Fatal("phải hiện mốc thời gian dạng mm:ss")
	}
	if !strings.Contains(html, "Đoạn 8") {
		t.Fatal("nhãn cho người đọc phải đánh số đoạn từ 1 (chỉ số 7 = đoạn 8)")
	}
	if !strings.Contains(html, "SPEAKER_02") {
		t.Fatal("phải nói trích dẫn thuộc người nói nào")
	}
	if !strings.Contains(html, "thống nhất chuyển sang quy trình mới") {
		t.Fatal("phải hiện câu trích nguyên văn để người đọc tự đối chiếu")
	}
	if strings.Contains(html, "cần xem lại") {
		t.Fatal("trích dẫn đã đối chiếu được thì KHÔNG được gắn cờ cần xem lại")
	}
}

func TestRenderSummaryCitations_ChuaDoiChieuDuoc_CoCo(t *testing.T) {
	cites := []services.SummaryCitation{{
		Claim: "Chưa đối chiếu được", SegmentIndex: 2, Quote: "câu trích dài đủ để kiểm", Verified: false,
	}}
	html := renderSummaryCitations(cites, nil)
	if !strings.Contains(html, "cần xem lại") {
		t.Fatalf("trích dẫn chưa đối chiếu phải bị gắn cờ, không được im lặng coi như đúng:\n%s", html)
	}
}

func TestRenderSummaryCitations_KhongXacDinhDuocDoan_KhongCoNutNhay(t *testing.T) {
	cites := []services.SummaryCitation{{Claim: "x", SegmentIndex: -1, Quote: "y", Verified: false}}
	html := renderSummaryCitations(cites, nil)
	if strings.Contains(html, "enoteJumpToSegment") {
		t.Fatal("không biết đoạn thì KHÔNG được hiện nút nhảy tới đoạn không tồn tại")
	}
	if strings.Contains(html, "Đoạn -") || strings.Contains(html, "Đoạn 0") {
		t.Fatalf("không được hiện số đoạn vô nghĩa:\n%s", html)
	}
	if !strings.Contains(html, "citation-jump-off") {
		t.Fatal("phải có dấu hiệu nút bị vô hiệu để người dùng hiểu vì sao không bấm được")
	}
}

func TestRenderSummaryCitations_KhongCoTrichDan_NoiThat(t *testing.T) {
	html := renderSummaryCitations(nil, nil)
	if strings.Contains(html, "<ul") {
		t.Fatal("không có trích dẫn thì không được dựng danh sách rỗng")
	}
	if !strings.Contains(html, "không kèm trích dẫn nào đối chiếu được") {
		t.Fatalf("phải nói thẳng là biên bản không có trích dẫn đối chiếu được:\n%s", html)
	}
}

func TestRenderSummaryCitations_SoLieuKiemChung(t *testing.T) {
	status := &services.AISummaryStatus{RejectedCitations: 3, UnverifiedQuotes: 1}
	html := renderSummaryCitations(nil, status)
	if !strings.Contains(html, "3 trích dẫn không tìm thấy trong bản ghi") {
		t.Fatalf("phải nói rõ số trích dẫn bị bỏ:\n%s", html)
	}
	if !strings.Contains(html, "1 câu trích chưa đối chiếu được") || !strings.Contains(html, "cần xem lại") {
		t.Fatal("phải nói rõ số câu chưa đối chiếu và việc cần làm")
	}

	clean := renderSummaryCitations(nil, &services.AISummaryStatus{})
	if strings.Contains(clean, "cần xem lại") {
		t.Fatal("không mất căn cứ nào thì không được gắn cờ")
	}
}

func TestRenderSummaryCitations_KhongChenHTML(t *testing.T) {
	cites := []services.SummaryCitation{{
		Claim: `<script>alert(1)</script>`, SegmentIndex: 0,
		Quote: `<img src=x onerror=alert(2)>`, Verified: true,
	}}
	html := renderSummaryCitations(cites, nil)
	if strings.Contains(html, "<script>") || strings.Contains(html, "<img") {
		t.Fatalf("nội dung do model sinh phải được escape:\n%s", html)
	}
}

func TestRenderSummaryRevision_NoiRoPhienBanVaTrangThai(t *testing.T) {
	if got := renderSummaryRevision(nil, 218); got != "" {
		t.Fatalf("không có thông tin thì không được sinh dòng nào, nhận %q", got)
	}

	stale := renderSummaryRevision(&services.AISummaryStatus{
		SummaryRevision: 4, CurrentRevision: 6, Stale: true, ReviewStatus: services.ReviewStatusVerified,
	}, 218)
	for _, want := range []string{"phiên bản #4", "hiện tại #6", "biên bản cũ hơn bản ghi", "đã kiểm"} {
		if !strings.Contains(stale, want) {
			t.Errorf("dòng phiên bản phải có %q:\n%s", want, stale)
		}
	}

	unverified := renderSummaryRevision(&services.AISummaryStatus{
		SummaryRevision: 1, CurrentRevision: 1, ReviewStatus: services.ReviewStatusUnverified,
	}, 218)
	if !strings.Contains(unverified, "chưa kiểm") {
		t.Fatalf("trạng thái unverified phải đọc là 'chưa kiểm', không phải 'bản nháp':\n%s", unverified)
	}

	legacy := renderSummaryRevision(&services.AISummaryStatus{ReviewStatus: services.ReviewStatusLegacy}, 218)
	if !strings.Contains(legacy, "biên bản cũ") {
		t.Fatalf("dữ liệu cũ phải nói rõ là cũ, không được để hiểu nhầm là đã kiểm:\n%s", legacy)
	}

	draft := renderSummaryRevision(&services.AISummaryStatus{SummaryRevision: 2, CurrentRevision: 2}, 218)
	if !strings.Contains(draft, "bản nháp") {
		t.Fatalf("chưa kiểm thì phải ghi là bản nháp:\n%s", draft)
	}
	if strings.Contains(draft, "cũ hơn bản ghi") {
		t.Fatalf("cùng phiên bản thì không được nói là cũ:\n%s", draft)
	}
}

// Nút đánh dấu "đã kiểm": phải gửi giá trị ĐÍCH DANH và đổi nhãn theo trạng thái hiện tại —
// nếu không, bấm hai lần sẽ đảo trạng thái ngoài ý muốn.
func TestRenderSummaryRevision_NutDanhDauDaKiem(t *testing.T) {
	unverified := renderSummaryRevision(&services.AISummaryStatus{ReviewStatus: services.ReviewStatusUnverified}, 218)
	if !strings.Contains(unverified, `hx-post="/api/meetings/218/summary/review"`) {
		t.Fatalf("nút phải gửi tới endpoint đánh dấu:\n%s", unverified)
	}
	if !strings.Contains(unverified, `"verified": "true"`) || !strings.Contains(unverified, "Đánh dấu đã kiểm") {
		t.Fatalf("biên bản chưa kiểm ⇒ nút phải đặt verified=true và nhãn 'Đánh dấu đã kiểm':\n%s", unverified)
	}

	verified := renderSummaryRevision(&services.AISummaryStatus{ReviewStatus: services.ReviewStatusVerified}, 218)
	if !strings.Contains(verified, `"verified": "false"`) || !strings.Contains(verified, "Bỏ đánh dấu đã kiểm") {
		t.Fatalf("biên bản đã kiểm ⇒ nút phải đặt verified=false và nhãn 'Bỏ đánh dấu đã kiểm':\n%s", verified)
	}

	if got := renderSummaryRevision(&services.AISummaryStatus{ReviewStatus: services.ReviewStatusUnverified}, 0); strings.Contains(got, "summary/review") {
		t.Fatalf("không biết cuộc họp thì không được hiện nút (không có đích để gửi):\n%s", got)
	}
}

// Câu trích gần khớp (lệch chữ do nhận dạng sai) phải nói rõ TỈ LỆ: người đọc cần phân biệt "lệch
// một chữ" với "không tìm thấy", nếu không mọi cảnh báo đều giống nhau và sẽ bị bỏ qua.
func TestRenderSummaryCitations_GanKhopHienTiLe(t *testing.T) {
	html := renderSummaryCitations([]services.SummaryCitation{{
		Claim: "Chuyển ngân sách", Quote: "chuyển ngân sách cho đơn vị hai",
		SegmentIndex: 1, MatchScore: 0.87, Start: 6, End: 12,
	}}, nil)
	if !strings.Contains(html, "gần khớp 87%") {
		t.Fatalf("phải hiện tỉ lệ khớp:\n%s", html)
	}
	if !strings.Contains(html, "cần xem lại") {
		t.Fatalf("vẫn phải giữ nhãn 'cần xem lại':\n%s", html)
	}

	plain := renderSummaryCitations([]services.SummaryCitation{{
		Claim: "Không có bản ghi", Quote: "câu trích nào đó", SegmentIndex: 1,
	}}, nil)
	if strings.Contains(plain, "gần khớp") {
		t.Fatalf("không đo được tỉ lệ thì không được bịa ra tỉ lệ:\n%s", plain)
	}
	if !strings.Contains(plain, "cần xem lại") {
		t.Fatalf("không đối chiếu được vẫn phải nói là cần xem lại:\n%s", plain)
	}
}

// Nút nhảy đoạn là nút bấm mới trên màn hình cảm ứng: phải nằm trong cùng quy tắc vùng chạm
// 44px mà W10 đã đặt, nếu không thì bản vá này âm thầm hạ chuẩn accessibility của dự án.
func TestCitationJump_CoVungChamCamUng(t *testing.T) {
	cssPath := filepath.Join("..", "..", "public", "static", "css", "app.css")
	raw, err := os.ReadFile(cssPath)
	if err != nil {
		t.Fatalf("không đọc được %s: %v", cssPath, err)
	}
	css := string(raw)
	start := strings.Index(css, "@media (pointer: coarse)")
	if start < 0 {
		t.Fatal("không thấy khối @media (pointer: coarse) trong stylesheet")
	}
	block := css[start:]
	if end := strings.Index(block, "}"); end > 0 {
		block = block[:end]
	}
	if !strings.Contains(block, ".citation-jump") {
		t.Fatalf("nút nhảy đoạn phải có vùng chạm 44px trên thiết bị cảm ứng:\n%s", block)
	}
}

// Mẫu tóm tắt phải khớp số tham số: lệch một ô là giao diện hiện "%!s(MISSING)" ngay trên
// trang người dùng đang đọc.
func TestAiSummaryTemplate_DuThamSo(t *testing.T) {
	if n := strings.Count(aiSummaryHTML, "%s"); n != 9 {
		t.Fatalf("mẫu tóm tắt phải có 9 ô %%s, nhận %d", n)
	}
	if n := strings.Count(aiSummaryHTML, "%d"); n != 1 {
		t.Fatalf("mẫu tóm tắt phải có 1 ô %%d (id cuộc họp), nhận %d", n)
	}
	rendered := fmt.Sprintf(aiSummaryHTML, "chỗ ở", "tổng quan", "ý chính", "quyết định", "việc",
		"nguồn", "lưu", "trích dẫn", 218, "biểu mẫu")
	if strings.Contains(rendered, "%!") {
		t.Fatalf("mẫu bị lệch tham số:\n%s", rendered)
	}
	if !strings.Contains(rendered, "trích dẫn") {
		t.Fatal("khối trích dẫn phải được đặt vào mẫu")
	}
}
