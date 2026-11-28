package services

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"
)

var reChiSoDoan = regexp.MustCompile(`\[(\d+)\]`)

// chiSoDauTien — chỉ số đoạn ĐẦU TIÊN xuất hiện trong phần user của yêu cầu gửi provider.
// Dùng để chứng minh mỗi phần mang chỉ số TOÀN CỤC (không đánh số lại từ 0 ở mỗi phần).
func chiSoDauTien(body string) int {
	var req struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal([]byte(body), &req); err != nil {
		return -1
	}
	for _, m := range req.Messages {
		if m.Role != "user" {
			continue
		}
		if found := reChiSoDoan.FindStringSubmatch(m.Content); len(found) == 2 {
			var n int
			fmt.Sscanf(found[1], "%d", &n)
			return n
		}
	}
	return -1
}

// Chia theo DÒNG: không mất dòng nào, không cắt giữa dòng (cắt giữa dòng là mất chỉ số đoạn,
// và trích dẫn sẽ trỏ sai — đây là ràng buộc số một của đường tóm tắt cuộc họp dài).
func TestChiaTranscriptTheoDong_GiuChiSoVaKhongMatDong(t *testing.T) {
	var sb strings.Builder
	const soDong = 120
	for i := 0; i < soDong; i++ {
		fmt.Fprintf(&sb, "[%d] Nội dung đoạn số %d của cuộc họp, đủ dài để vượt ngân sách một phần.\n", i, i)
	}
	numbered := strings.TrimSpace(sb.String())

	chunks, err := chiaTranscriptTheoDong(numbered, 120) // ngân sách nhỏ ⇒ nhiều phần
	if err != nil {
		t.Fatalf("chiaTranscriptTheoDong: %v", err)
	}
	if len(chunks) < 3 {
		t.Fatalf("ngân sách nhỏ phải chia nhiều phần, nhận %d", len(chunks))
	}

	// Không mất nội dung: ghép lại đúng bằng đầu vào.
	if got := strings.Join(chunks, "\n"); got != numbered {
		t.Fatalf("ghép các phần phải bằng transcript đầu vào:\n--- đầu vào %d ký tự\n--- ghép lại %d ký tự",
			len(numbered), len(got))
	}

	// Mỗi dòng giữ NGUYÊN chỉ số đoạn của nó, và chỉ số tăng dần xuyên các phần.
	truoc := -1
	for _, chunk := range chunks {
		for _, line := range strings.Split(chunk, "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			found := reChiSoDoan.FindStringSubmatch(line)
			if len(found) != 2 || !strings.HasPrefix(line, "[") {
				t.Fatalf("dòng mất chỉ số đoạn (cắt giữa dòng?): %q", line)
			}
			var n int
			fmt.Sscanf(found[1], "%d", &n)
			if n != truoc+1 {
				t.Fatalf("chỉ số đoạn phải liên tục và tăng dần: %d sau %d", n, truoc)
			}
			truoc = n
		}
	}
	if truoc != soDong-1 {
		t.Fatalf("phải đi hết %d đoạn, dừng ở %d", soDong-1, truoc)
	}
}

// Hợp nhất tất định: khử trùng theo nội dung, giữ trích dẫn (khử theo cặp chỉ số+ý).
func TestHopNhatTomTat_KhuTrungVaGiuTrichDan(t *testing.T) {
	p1 := &MeetingAISummary{
		Overview:    "Phần đầu bàn về kế hoạch.",
		KeyPoints:   []string{"Ngân sách được chốt", "Tiến độ tháng 10"},
		Decisions:   []string{"Chốt ngân sách 2027"},
		ActionItems: []string{"Việc: gửi báo cáo | Người phụ trách: An | Hạn: Chưa rõ | Căn cứ: [3]"},
		Citations: []SummaryCitation{
			{Claim: "Ngân sách được chốt", SegmentIndex: 3, Quote: "chốt ngân sách"},
		},
	}
	p2 := &MeetingAISummary{
		Overview:  "Phần sau bàn về nhân sự.",
		KeyPoints: []string{"  ngân sách   được chốt ", "Tuyển thêm 2 người"}, // trùng ý (khác khoảng trắng/hoa thường)
		Decisions: []string{"Chốt ngân sách 2027"},
		Citations: []SummaryCitation{
			{Claim: "Ngân sách được chốt", SegmentIndex: 3, Quote: "chốt ngân sách"}, // trùng hẳn
			{Claim: "Tuyển thêm 2 người", SegmentIndex: 41, Quote: "tuyển thêm hai"},
		},
	}

	got := hopNhatTomTat([]*MeetingAISummary{p1, p2})
	if len(got.KeyPoints) != 3 {
		t.Fatalf("key points phải là 3 sau khi khử trùng, nhận %d: %v", len(got.KeyPoints), got.KeyPoints)
	}
	if len(got.Decisions) != 1 {
		t.Fatalf("quyết định lặp phải còn 1, nhận %d: %v", len(got.Decisions), got.Decisions)
	}
	if len(got.Citations) != 2 {
		t.Fatalf("trích dẫn trùng (cùng đoạn + cùng ý) phải còn 2, nhận %d: %+v",
			len(got.Citations), got.Citations)
	}
	if got.Citations[1].SegmentIndex != 41 {
		t.Fatalf("trích dẫn của phần sau phải giữ chỉ số đoạn toàn cục: %+v", got.Citations)
	}
	if !strings.Contains(got.Overview, "Phần đầu") || !strings.Contains(got.Overview, "Phần sau") {
		t.Fatalf("tổng quan phải gộp cả hai phần: %q", got.Overview)
	}
}

// Hành vi thật: cuộc họp dài đi NHIỀU lời gọi (mỗi phần một lời gọi), mỗi phần đều đóng góp nội
// dung, và chỉ số đoạn trong trích dẫn là chỉ số TOÀN CỤC chứ không đánh số lại từng phần.
func TestTomTatCuocHopDai_ChiaPhanVaKhongMatPhanNao(t *testing.T) {
	var sb strings.Builder
	for i := 0; i < 400; i++ {
		fmt.Fprintf(&sb, "[%d] Nội dung của đoạn số %d trong cuộc họp, viết đủ dài cho transcript vượt ngân sách một phần.\n", i, i)
	}
	transcript := sb.String()

	stub := newStubAIProvider(t, func(call int, w http.ResponseWriter, body string) {
		dau := chiSoDauTien(body)
		replyChatRaw(w, fmt.Sprintf(
			`{"overview":"Phần mở đầu ở đoạn %d.","key_points":["Điểm của đoạn %d"],"decisions":[],"action_items":[],"citations":[{"claim":"Điểm của đoạn %d","segment_index":%d,"quote":"câu gốc"}]}`,
			dau, dau, dau, dau), "stop")
	})
	ai := aiServiceFor(stub)

	got, err := ai.summarizeLongTranscript(context.Background(), providerFor(stub), 1, "Cuộc họp dài", transcript, nil)
	if err != nil {
		t.Fatalf("summarizeLongTranscript: %v", err)
	}

	goi := stub.calls()
	if goi < 2 {
		t.Fatalf("cuộc họp dài phải được chia thành nhiều phần (mỗi phần một lời gọi), nhận %d lời gọi", goi)
	}
	if len(got.KeyPoints) != goi {
		t.Fatalf("mỗi phần phải đóng góp đúng một điểm: %d điểm cho %d phần — có phần bị mất",
			len(got.KeyPoints), goi)
	}
	if len(got.Citations) != goi {
		t.Fatalf("mỗi phần phải đóng góp đúng một trích dẫn: %d cho %d phần",
			len(got.Citations), goi)
	}
	for i := 1; i < len(got.Citations); i++ {
		if got.Citations[i].SegmentIndex <= got.Citations[i-1].SegmentIndex {
			t.Fatalf("chỉ số đoạn phải TĂNG DẦN xuyên các phần (chỉ số toàn cục), nhận: %+v",
				got.Citations)
		}
	}
	if got.Citations[len(got.Citations)-1].SegmentIndex < 100 {
		t.Fatalf("phần cuối phải mang chỉ số đoạn của cuối transcript, nhận %d",
			got.Citations[len(got.Citations)-1].SegmentIndex)
	}
	if strings.TrimSpace(got.Overview) == "" {
		t.Fatal("tổng quan không được rỗng")
	}
}
