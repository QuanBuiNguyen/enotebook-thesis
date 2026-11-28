package services

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"cohere-stt-backend/internal/models"
)

// Tóm tắt cuộc họp DÀI: chia theo DÒNG (giữ nguyên chỉ số đoạn gốc) → mỗi phần một JSON nhỏ →
// hợp nhất TẤT ĐỊNH bằng Go.
//
// VÌ SAO KHÔNG GỌI AI MỘT LẦN CHO CẢ CUỘC HỌP — đo trên máy chủ thật 2026-10-05, cuộc họp 1074
// (provider nội bộ vLLM): prompt 2.453 token nhưng đầu ra cần hơn 2.048 token và mô hình vẫn
// chưa viết xong JSON; phản hồi bị cắt với `finish_reason=length` ⇒ object JSON không bao giờ
// đóng ngoặc ⇒ biên bản KHÔNG sinh được. Đầu ra phình chủ yếu ở phần citations (mỗi trích dẫn
// chép lại một câu gốc), nên hạ trần đầu ra không giải quyết được gốc.
//
// VÌ SAO HỢP NHẤT BẰNG GO CHỨ KHÔNG GỌI AI THÊM: khâu hợp nhất cũ vẫn phải sinh MỘT JSON cho CẢ
// cuộc họp ⇒ vẫn đâm đúng bức tường đó, chỉ lùi lại một bước. Hợp nhất tất định thì không lời
// gọi nào phải ôm cả cuộc họp, và nội dung không thể mất vì lời gọi hợp nhất thất bại.

// structuredSingleCallTokens — transcript tối đa (token) cho MỘT lời gọi JSON có cấu trúc.
//
// Không lấy ngân sách NGỮ CẢNH làm ngưỡng: với provider nội bộ ngữ cảnh là 8k nên mọi cuộc họp
// cỡ vừa đều lọt vào một lời gọi, trong khi thứ chặn thật là TRẦN ĐẦU RA (đã đo: 1.850 token
// vào ⇒ đầu ra vượt 2.048 token và bị cắt). Ngưỡng này giữ mỗi phần đủ nhỏ để JSON của phần đó
// viết xong trong ngân sách đầu ra và trong thời gian sinh cho phép.
const structuredSingleCallTokens = 1600

// chiaTranscriptTheoDong — cắt transcript ĐÃ ĐÁNH SỐ thành các phần theo ranh giới DÒNG.
//
// Cắt theo dòng (không theo ký tự) là điều kiện để trích dẫn còn đúng: mỗi dòng mang sẵn
// `[chỉ số đoạn]` của bảng segments, nên phần nào giữ nguyên dòng nào thì chỉ số vẫn trỏ đúng
// đoạn đó. Cắt giữa dòng sẽ làm mất chỉ số và trích dẫn sẽ trỏ sai.
func chiaTranscriptTheoDong(numbered string, budgetTokens int) ([]string, error) {
	if budgetTokens <= 0 {
		budgetTokens = transcriptBudgetTokens(0)
	}

	var chunks []string
	var cur []string
	flush := func() {
		if len(cur) > 0 {
			chunks = append(chunks, strings.Join(cur, "\n"))
			cur = nil
		}
	}
	for _, line := range strings.Split(numbered, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		// Kiểm ngân sách bằng CHÍNH hàm ước lượng mà khâu kiểm tra dùng, không suy ra từ số ký
		// tự: EstimateTokens tính cả dấu câu (mỗi dấu là một token), nên một phần "đủ ngắn theo
		// ký tự" vẫn có thể vượt ngân sách — đã vấp thật ở test đầu tiên.
		if len(cur) > 0 {
			ungVien := strings.Join(append(append([]string(nil), cur...), line), "\n")
			if EnsureTokenBudget("chia transcript thành phần", ungVien, budgetTokens) != nil {
				flush()
			}
		}
		cur = append(cur, line)
	}
	flush()

	if len(chunks) == 0 {
		return nil, NewInputFailure("chia transcript thành phần", "không có dòng nào để tóm tắt")
	}
	// Chốt an toàn: một dòng đơn lẻ dài hơn ngân sách vẫn phải báo rõ, không gửi đi rồi hỏng.
	for i, chunk := range chunks {
		if err := EnsureTokenBudget(fmt.Sprintf("chia transcript phần %d/%d", i+1, len(chunks)), chunk, budgetTokens); err != nil {
			return nil, err
		}
	}
	return chunks, nil
}

// hopNhatTomTat — gộp các phần thành MỘT biên bản, TẤT ĐỊNH (không gọi AI).
//
// Khử trùng theo nội dung đã chuẩn hoá (khoảng trắng + hoa/thường) để cùng một ý xuất hiện ở
// hai phần không thành hai dòng. Trích dẫn khử theo cặp (chỉ số đoạn, ý) — hai phần có thể
// cùng trích một đoạn. Có trần số lượng để biên bản không phình vô hạn khi cuộc họp rất dài.
func hopNhatTomTat(parts []*MeetingAISummary) *MeetingAISummary {
	merged := &MeetingAISummary{}
	var overviews, keyPoints, decisions, actionItems []string
	seenCite := make(map[string]bool)

	for _, part := range parts {
		if part == nil {
			continue
		}
		if o := strings.TrimSpace(part.Overview); o != "" {
			overviews = append(overviews, o)
		}
		keyPoints = append(keyPoints, part.KeyPoints...)
		decisions = append(decisions, part.Decisions...)
		actionItems = append(actionItems, part.ActionItems...)
		for _, c := range part.Citations {
			key := fmt.Sprintf("%d|%s", c.SegmentIndex, chuanHoaDeSoSanh(c.Claim))
			if seenCite[key] {
				continue
			}
			seenCite[key] = true
			merged.Citations = append(merged.Citations, c)
		}
	}

	merged.Overview = limitRunes(strings.Join(khuTrung(overviews), " "), 1500)
	merged.KeyPoints = compactStrings(khuTrung(keyPoints), 16)
	merged.Decisions = compactStrings(khuTrung(decisions), 16)
	merged.ActionItems = compactStrings(khuTrung(actionItems), 24)
	if len(merged.Citations) > 24 {
		merged.Citations = merged.Citations[:24]
	}
	return merged
}

func chuanHoaDeSoSanh(value string) string {
	return strings.ToLower(strings.Join(strings.Fields(value), " "))
}

// khuTrung — bỏ các mục trùng nội dung, GIỮ mục xuất hiện trước (thứ tự phần = thứ tự cuộc họp).
func khuTrung(values []string) []string {
	seen := make(map[string]bool, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		key := chuanHoaDeSoSanh(value)
		if seen[key] {
			continue
		}
		seen[key] = true
		result = append(result, value)
	}
	return result
}

// summarizeLongTranscript — đường tóm tắt cho cuộc họp dài (map tất định, không reduce bằng AI).
func (s *AIService) summarizeLongTranscript(ctx context.Context, provider *models.AIProviderConfig, userID uint, title, transcript string, tpl *models.SummaryTemplate) (*MeetingAISummary, error) {
	budget := transcriptBudgetTokens(ProviderContextTokens(provider))
	if budget > structuredSingleCallTokens {
		budget = structuredSingleCallTokens
	}
	chunks, err := chiaTranscriptTheoDong(numberedLines(transcript), budget)
	if err != nil {
		return nil, err
	}

	parts := make([]*MeetingAISummary, 0, len(chunks))
	for i, chunk := range chunks {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		chunkCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
		// Tiêu đề gửi vào model KHÔNG mang hậu tố "(phần i/n)": model hay nhại lại
		// chuỗi ấy vào chính văn bản tóm tắt, và người đọc biên bản nhận một nhãn
		// map-reduce lọt vào câu văn (đã đo: 4 chỗ "(phần 2/18)" trong bản 22.022 ký tự).
		// Vị trí phần vẫn còn nguyên trong thông điệp lỗi bên dưới, đủ để chẩn đoán.
		part, callErr := s.summarizeChunk(chunkCtx, provider, userID, title, chunk, tpl)
		cancel()
		if callErr != nil {
			return nil, fmt.Errorf("phần %d/%d: %w", i+1, len(chunks), callErr)
		}
		// Chốt chống mất nội dung: mỗi phần PHẢI đóng góp nội dung. Phần rỗng nghĩa là phần đó
		// của cuộc họp không được tóm tắt — dừng và báo rõ phần nào, không âm thầm trả biên bản
		// thiếu nội dung.
		if part == nil || (strings.TrimSpace(part.Overview) == "" && len(part.KeyPoints) == 0 &&
			len(part.Decisions) == 0 && len(part.ActionItems) == 0) {
			return nil, NewInternalFailure("tóm tắt cuộc họp",
				fmt.Errorf("phần %d/%d không có nội dung", i+1, len(chunks)))
		}
		parts = append(parts, part)
	}

	merged := hopNhatTomTat(parts)
	if merged == nil || (strings.TrimSpace(merged.Overview) == "" && len(merged.KeyPoints) == 0) {
		return nil, NewInternalFailure("hợp nhất tóm tắt", errors.New("không phần nào trả về nội dung"))
	}
	return merged, nil
}
