package services

import (
	"errors"
	"strings"
	"testing"
)

// W06 — hợp đồng đầu ra của AI provider (finding AI-01).
//
// Bản gốc chỉ chấp nhận một hình dạng JSON duy nhất: mảng chuỗi, không rào
// ```, không chữ thừa quanh JSON. Model thật trả về rất nhiều biến thể (rào
// ~~~, object thay vì chuỗi, null, lời dẫn trước JSON) nên kết quả bị coi là
// lỗi dù dữ liệu hoàn toàn dùng được. Các test dưới đây phải FAIL trên bản gốc.

func TestParseMeetingAISummary_TolerantFormats(t *testing.T) {
	cases := []struct {
		name    string
		content string
		check   func(t *testing.T, s *MeetingAISummary)
	}{
		{
			name:    "JSON trần (đường cũ vẫn phải chạy)",
			content: `{"overview":"Họp về kế hoạch quý","key_points":["điểm 1"]}`,
			check: func(t *testing.T, s *MeetingAISummary) {
				if s.Overview != "Họp về kế hoạch quý" || len(s.KeyPoints) != 1 {
					t.Errorf("parse sai: %+v", s)
				}
			},
		},
		{
			name:    "rào ```json",
			content: "```json\n{\"overview\":\"Tóm tắt A\",\"key_points\":[\"x\"]}\n```",
			check: func(t *testing.T, s *MeetingAISummary) {
				if s.Overview != "Tóm tắt A" || len(s.KeyPoints) != 1 {
					t.Errorf("parse sai: %+v", s)
				}
			},
		},
		{
			name:    "rào ~~~ (model hay dùng)",
			content: "~~~json\n{\"overview\":\"Tóm tắt B\",\"decisions\":[\"quyết định\"]}\n~~~",
			check: func(t *testing.T, s *MeetingAISummary) {
				if s.Overview != "Tóm tắt B" || len(s.Decisions) != 1 {
					t.Errorf("parse sai: %+v", s)
				}
			},
		},
		{
			name:    "có lời dẫn trước và chữ thừa sau JSON",
			content: "Dưới đây là kết quả:\n{\"overview\":\"Tóm tắt C\",\"key_points\":[\"a\",\"b\"]}\nHy vọng hữu ích!",
			check: func(t *testing.T, s *MeetingAISummary) {
				if s.Overview != "Tóm tắt C" || len(s.KeyPoints) != 2 {
					t.Errorf("parse sai: %+v", s)
				}
			},
		},
		{
			name:    "mảng object thay vì mảng chuỗi",
			content: `{"overview":"Tóm tắt D","key_points":[{"text":"ý một"},{"point":"ý hai"}],"action_items":[{"task":"Nộp báo cáo","assignee":"A"}],"decisions":[{"content":"chốt phương án X"}]}`,
			check: func(t *testing.T, s *MeetingAISummary) {
				if len(s.KeyPoints) != 2 || s.KeyPoints[0] != "ý một" || s.KeyPoints[1] != "ý hai" {
					t.Errorf("key_points object: %+v", s.KeyPoints)
				}
				if len(s.Decisions) != 1 || s.Decisions[0] != "chốt phương án X" {
					t.Errorf("decisions object: %+v", s.Decisions)
				}
				if len(s.ActionItems) != 1 || !strings.Contains(s.ActionItems[0], "Nộp báo cáo") {
					t.Errorf("action_items object: %+v", s.ActionItems)
				}
			},
		},
		{
			name:    "null và thiếu trường được biểu diễn là rỗng, không phải lỗi",
			content: `{"overview":"Tóm tắt E","key_points":null,"decisions":[],"citations":null}`,
			check: func(t *testing.T, s *MeetingAISummary) {
				if s.Overview != "Tóm tắt E" {
					t.Errorf("overview sai: %q", s.Overview)
				}
				if len(s.KeyPoints) != 0 || len(s.Decisions) != 0 || len(s.Citations) != 0 {
					t.Errorf("mảng null phải thành rỗng: %+v", s)
				}
			},
		},
		{
			name:    "bỏ qua phần tử rỗng và khoảng trắng thừa trong mảng",
			content: `{"overview":"  Tóm tắt F  ","key_points":["  ","ý thật",""]}`,
			check: func(t *testing.T, s *MeetingAISummary) {
				if s.Overview != "Tóm tắt F" {
					t.Errorf("overview phải được trim: %q", s.Overview)
				}
				if len(s.KeyPoints) != 1 || s.KeyPoints[0] != "ý thật" {
					t.Errorf("phần tử rỗng phải bị bỏ: %+v", s.KeyPoints)
				}
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := parseMeetingAISummary(c.content, 3)
			if err != nil {
				t.Fatalf("không được lỗi: %v", err)
			}
			c.check(t, got)
		})
	}
}

func TestParseMeetingAISummary_RejectsWithClearError(t *testing.T) {
	t.Run("JSON hỏng", func(t *testing.T) {
		if _, err := parseMeetingAISummary(`{"overview": "bị cắt giữa`, 3); err == nil {
			t.Fatal("JSON hỏng phải trả lỗi")
		}
	})
	t.Run("không có JSON", func(t *testing.T) {
		if _, err := parseMeetingAISummary("Xin lỗi, tôi không thể tóm tắt.", 3); err == nil {
			t.Fatal("nội dung không có JSON phải trả lỗi")
		}
	})
	t.Run("JSON đúng nhưng rỗng nội dung", func(t *testing.T) {
		if _, err := parseMeetingAISummary(`{"overview":"","key_points":[],"decisions":[],"action_items":[]}`, 3); err == nil {
			t.Fatal("summary rỗng phải trả lỗi")
		}
	})
	t.Run("citation giữ nguyên chỉ số đoạn để lớp kiểm chứng quyết định (W08)", func(t *testing.T) {
		// Số dòng văn bản không còn là dải hợp lệ của segment_index: chỉ số do
		// model trả về nằm trong không gian chỉ số của BẢNG ĐOẠN, việc đối chiếu
		// câu trích với transcript do VerifyCitations làm khi lưu biên bản.
		got, err := parseMeetingAISummary(`{"overview":"x","citations":[{"claim":"c","quote":"q","segment_index":9}]}`, 3)
		if err != nil {
			t.Fatalf("không được lỗi: %v", err)
		}
		if len(got.Citations) != 1 || got.Citations[0].SegmentIndex != 9 {
			t.Errorf("phải giữ trích dẫn và chỉ số: %+v", got.Citations)
		}
		if got.Citations[0].Verified {
			t.Error("lớp parse không được tự nhận đã kiểm chứng")
		}
	})
}

// W06 (phần ngân sách token) — AI-03: ngân sách phải tính bằng TOKEN, gồm cả
// system prompt và phần output, thay vì lấy 12.000 ký tự làm số token.

func TestEstimateTokens_Conservative(t *testing.T) {
	if got := EstimateTokens(""); got != 0 {
		t.Errorf("chuỗi rỗng phải là 0 token, nhận %d", got)
	}
	if got := EstimateTokens("   \n\t "); got != 0 {
		t.Errorf("chuỗi chỉ có khoảng trắng phải là 0 token, nhận %d", got)
	}

	short := EstimateTokens("họp")
	long := EstimateTokens("họp về kế hoạch quý sau và phân công công việc cho từng nhóm")
	if long <= short {
		t.Errorf("text dài hơn phải ước lượng nhiều token hơn: %d vs %d", long, short)
	}

	// Chuỗi dài không khoảng trắng (tokenizer thật tách theo ký tự con) phải
	// được ước lượng cao, không được coi là "một từ".
	run := strings.Repeat("a", 4000)
	if got := EstimateTokens(run); got < 1000 {
		t.Errorf("chuỗi 4000 ký tự liền phải ước lượng ≥1000 token, nhận %d", got)
	}

	// Tiếng Việt có dấu: không được ước lượng thấp hơn số ký tự/4.
	vn := strings.Repeat("Nộp báo cáo quý. ", 100)
	if got, floor := EstimateTokens(vn), len([]rune(vn))/4; got < floor {
		t.Errorf("ước lượng %d thấp bất thường so với %d", got, floor)
	}
}

func TestTranscriptBudgetTokens_DerivedFromContext(t *testing.T) {
	cases := []struct{ context, want int }{
		{0, 5192},     // chưa khai báo -> mặc định 8192 - 1500 - 1500
		{8192, 5192},  // bằng cấu hình vLLM local
		{32768, 6000}, // context lớn -> chặn ở trần chunk
		{2000, 1024},  // context nhỏ -> giữ sàn tối thiểu
		{1000, 1024},  // context rất nhỏ -> sàn
	}
	for _, c := range cases {
		if got := transcriptBudgetTokens(c.context); got != c.want {
			t.Errorf("transcriptBudgetTokens(%d) = %d, mong đợi %d", c.context, got, c.want)
		}
	}
}

func TestSplitTranscriptChunksByTokens_KeepsWholeTranscript(t *testing.T) {
	sentence := "Hôm nay chúng ta bàn về kế hoạch quý sau và phân công công việc cho từng nhóm. "
	transcript := strings.Repeat(sentence, 3000) + "KẾT-THÚC-CUỘC-HỌP"
	budget := transcriptBudgetTokens(defaultContextTokens)

	chunks, err := splitTranscriptChunksByTokens(transcript, budget)
	if err != nil {
		t.Fatalf("chia chunk: %v", err)
	}
	if len(chunks) < 2 {
		t.Fatalf("transcript dài phải được chia thành nhiều phần, nhận %d", len(chunks))
	}
	for i, chunk := range chunks {
		if est := EstimateTokens(chunk); est > budget {
			t.Errorf("phần %d/%d vượt ngân sách: %d > %d token", i+1, len(chunks), est, budget)
		}
	}
	// Không được mất phần cuối: nối lại phải khớp nội dung gốc.
	joined := strings.Join(strings.Fields(strings.Join(chunks, " ")), " ")
	if want := strings.Join(strings.Fields(transcript), " "); joined != want {
		t.Errorf("nội dung sau khi chia bị mất/đổi: %d ký tự vs %d ký tự gốc", len(joined), len(want))
	}
	if !strings.Contains(chunks[len(chunks)-1], "KẾT-THÚC-CUỘC-HỌP") {
		t.Errorf("phần cuối transcript bị mất")
	}
}

func TestSplitTranscriptChunksByTokens_ErrorsInsteadOfTruncating(t *testing.T) {
	// Chuỗi toàn "từ" một ký tự: tokenizer thật tách từng mảnh, ước lượng theo
	// từ vượt ngân sách. Phải báo lỗi hướng dẫn, không âm thầm gửi thiếu.
	transcript := strings.TrimSpace(strings.Repeat("a ", 4000))
	_, err := splitTranscriptChunksByTokens(transcript, minChunkTokens)
	if err == nil {
		t.Fatal("phải trả lỗi khi không thể chia vừa ngân sách")
	}
	var budgetErr *TokenBudgetError
	if !errors.As(err, &budgetErr) {
		t.Fatalf("lỗi phải là *TokenBudgetError, nhận %T: %v", err, err)
	}
	if !strings.Contains(err.Error(), "ngân sách token") {
		t.Errorf("thông báo lỗi phải nêu ngân sách token: %q", err.Error())
	}
}
