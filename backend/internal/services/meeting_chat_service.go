package services

import (
	"cohere-stt-backend/internal/models"
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"

	"gorm.io/gorm"
)

type ChatCitation struct {
	MeetingID uint    `json:"meeting_id"`
	Timestamp float64 `json:"timestamp"`
	Quote     string  `json:"quote"`
}

type ChatAnswer struct {
	Answer    string         `json:"answer"`
	Citations []ChatCitation `json:"citations"`
}

type MeetingChatService struct {
	db       *gorm.DB
	meetings *MeetingService
	ai       *AIService
}

func NewMeetingChatService(db *gorm.DB, meetings *MeetingService, ai *AIService) *MeetingChatService {
	return &MeetingChatService{db: db, meetings: meetings, ai: ai}
}

func (s *MeetingChatService) AskCrossMeeting(ctx context.Context, userID, orgID uint, role, question string) (*ChatAnswer, error) {
	question = strings.TrimSpace(question)
	if question == "" {
		return nil, fmt.Errorf("cau hoi rong")
	}
	hits, err := s.meetings.SearchTranscripts(userID, orgID, role, question, 8)
	if err != nil {
		return nil, err
	}
	if len(hits) == 0 {
		hits = s.keywordFallbackSearch(userID, orgID, role, question)
	}
	if len(hits) == 0 {
		return &ChatAnswer{Answer: "Khong tim thay noi dung lien quan trong cac cuoc hop cua ban."}, nil
	}
	allowed := map[uint]bool{}
	var ctxLines []string
	for _, h := range hits {
		allowed[h.MeetingID] = true
		ts := ""
		if h.Timestamp > 0 {
			ts = fmt.Sprintf(" @%.0fs", h.Timestamp)
		}
		// Ngữ cảnh: mẩu snippet của FTS nhưng ĐÃ XOÁ dấu "…" ở chỗ bị cắt — mô hình hay chép
		// cả dấu đó vào câu trích nên bộ kiểm loại (đo 01/10/2026). Phần còn lại là một đoạn
		// LIỀN MẠCH nguyên văn của biên bản, chép ra là kiểm được.
		clean := strings.Join(strings.Fields(strings.NewReplacer("…", " ", "...", " ").Replace(h.Snippet)), " ")
		ctxLines = append(ctxLines, fmt.Sprintf("[meeting %d%s] %s", h.MeetingID, ts, clean))
	}
	systemPrompt := strings.Join([]string{
		"Ban la tro ly bien ban hop tieng Viet. Tra loi CHI tu context cac doan trich duoi day.",
		"Moi khang dinh quan trong phai co trich dan: citations gom meeting_id, timestamp, quote NGUYEN VAN — chep y nguyen mot cau trong context, khong dien giai, khong rut gon bang dau ba cham.",
		"Chi trich meeting_id co trong context. Khong suy dien vuot qua trich dan.",
		"Neu context KHONG chua cau tra loi: noi ro chua co trong cac doan trich va de citations RONG — tuyet doi khong bia.",
		"Tra loi CHI bang JSON: {\"answer\":\"...\",\"citations\":[{\"meeting_id\":0,\"timestamp\":0,\"quote\":\"...\"}]}",
	}, "\n")
	userPrompt := "Cau hoi: " + question + "\n\nContext:\n" + limitRunes(strings.Join(ctxLines, "\n"), 6000)

	chatCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	content, err := s.ai.ChatWithContext(chatCtx, userID, systemPrompt, userPrompt)
	if err != nil {
		return nil, err
	}
	answer := parseChatAnswer(content, allowed)
	// verify — chỉ nhận trích dẫn có câu trích THẬT trong biên bản (chống bịa); trả về danh
	// sách đã kiểm. Lỗi đọc CSDL thì bỏ qua chính trích dẫn đó, không làm hỏng cả câu trả lời.
	verify := func(cites []ChatCitation) []ChatCitation {
		verified := make([]ChatCitation, 0, len(cites))
		for _, citation := range cites {
			var transcripts []models.Transcript
			if err := s.db.Where("meeting_id = ?", citation.MeetingID).Find(&transcripts).Error; err != nil {
				continue
			}
			quote := strings.Join(strings.Fields(citation.Quote), " ")
			if quote == "" {
				continue
			}
			// Mô hình có thể chép cả dấu "…"/"..." khi trích từ mẩu snippet: cắt thành từng
			// mảnh, mỗi mảnh đủ dài (>=12 ký tự chuẩn hoá) đều phải có thật trong biên bản.
			fragments := splitQuoteFragments(quote)
			// Kiểm trên TOÀN VĂN đã ghép của cuộc họp, không chỉ trong MỘT đoạn: câu văn của
			// mô hình thường dài hơn một đoạn máy cắt (chunk 3–10 giây) nên điều kiện cũ
			// "quote nằm trọn trong đoạn chứa mốc thời gian" loại bỏ gần như mọi trích dẫn
			// ĐÚNG ⇒ chat luôn trả lời "chưa xác minh được nguồn" (đo 01/10/2026).
			normQuote := normalizeCitationText(quote)
			if normQuote == "" {
				continue
			}
			prefix := normQuote
			if runes := []rune(prefix); len(runes) > 30 {
				prefix = string(runes[:30])
			}
			accepted := false
			for _, transcript := range transcripts {
				var segments []models.Segment
				if json.Unmarshal([]byte(transcript.Segments), &segments) != nil {
					continue
				}
				joined := make([]string, 0, len(segments))
				for _, segment := range segments {
					joined = append(joined, segment.Text)
				}
				full := normalizeCitationText(strings.Join(joined, " "))
				matched := strings.Contains(full, normQuote)
				if !matched && len([]rune(prefix)) >= 12 {
					matched = strings.Contains(full, prefix)
				}
				if !matched && len(fragments) > 0 {
					all := true
					for _, frag := range fragments {
						if !strings.Contains(full, frag) {
							all = false
							break
						}
					}
					matched = all
				}
				if !matched {
					continue
				}
				// Mốc thời gian: mốc do mô hình đưa (>0) PHẢI nằm trong một đoạn, đúng như
				// trước — không tự "sửa" mốc mà model bịa. Chỉ khi model để trống (0) mới suy
				// ra mốc từ đoạn chứa phần đầu câu trích, để bấm nghe vẫn đúng chỗ.
				if citation.Timestamp > 0 {
					inSpan := false
					for _, segment := range segments {
						if citation.Timestamp >= segment.Start && citation.Timestamp <= segment.End {
							inSpan = true
							break
						}
					}
					if !inSpan {
						continue
					}
				} else {
					for _, segment := range segments {
						if strings.Contains(normalizeCitationText(segment.Text), prefix) {
							citation.Timestamp = segment.Start
							break
						}
					}
				}
				accepted = true
				break
			}
			if accepted {
				verified = append(verified, citation)
			}
		}
		return verified
	}

	verified := verify(answer.Citations)

	// Mô hình KHÔNG kèm trích dẫn nào ⇒ thử lại MỘT lần với nhắc nhở siết. KHÔNG tự gắn
	// trích dẫn thay mô hình: làm vậy là hợp thức hoá câu trả lời chưa kiểm chứng.
	if len(answer.Citations) == 0 && len(ctxLines) > 0 {
		retryPrompt := userPrompt + "\n\nLUU Y: cau tra loi truoc thieu trich dan. BAT BUOC tra ve JSON co mang citations; moi trich dan chep NGUYEN VAN mot cau trong context kem meeting_id va timestamp dung nhu context ghi. Neu context khong co cau tra loi, hay noi ro va de citations rong."
		if content2, err2 := s.ai.ChatWithContext(chatCtx, userID, systemPrompt, retryPrompt); err2 == nil {
			alt := parseChatAnswer(content2, allowed)
			if cites := verify(alt.Citations); len(cites) > 0 {
				answer = alt
				verified = cites
			}
		}
	}
	answer.Citations = verified
	if len(verified) == 0 {
		// Mô hình không đưa được trích dẫn kiểm chứng được. KHÔNG tự gắn trích dẫn cho câu trả
		// lời chưa kiểm chứng, nhưng cũng không để người dùng tay trắng: trả về các ĐOẠN
		// TRÍCH KHỚP nguyên văn (từ kết quả tìm kiếm thật) để tự đối chiếu.
		answer.Answer = "Chưa xác minh được nguồn trích dẫn cho câu trả lời. Dưới đây là các đoạn biên bản khớp với câu hỏi để bạn tự đối chiếu."
		excerpts := make([]ChatCitation, 0, 3)
		for _, h := range hits {
			if len(excerpts) >= 3 {
				break
			}
			excerpt := longestSnippetFragment(h.Snippet)
			if len([]rune(excerpt)) < 20 {
				continue
			}
			excerpts = append(excerpts, ChatCitation{
				MeetingID: h.MeetingID,
				Timestamp: h.Timestamp,
				Quote:     limitRunes(excerpt, 200),
			})
		}
		if len(excerpts) > 0 {
			answer.Citations = excerpts
		}
	}
	return answer, nil
}

// longestSnippetFragment — mẩu snippet của FTS có thể bị cắt bằng dấu "…" ở nhiều chỗ; lấy
// MẢNH DÀI NHẤT (liền mạch, nguyên văn) để còn đối chiếu được với biên bản.
func longestSnippetFragment(snippet string) string {
	raw := strings.NewReplacer("…", "...", "\u2026", "...").Replace(snippet)
	best := ""
	for _, part := range strings.Split(raw, "...") {
		part = strings.Join(strings.Fields(part), " ")
		if len([]rune(part)) > len([]rune(best)) {
			best = part
		}
	}
	return best
}

// splitQuoteFragments — cắt câu trích theo dấu "…"/"..." và trả về các mảnh đủ dài đã
// chuẩn hoá (>=12 ký tự). Rỗng nghĩa là không có mảnh nào dùng được (khi đó bộ kiểm dùng
// nguyên câu như trước).
func splitQuoteFragments(quote string) []string {
	raw := strings.ReplaceAll(quote, "…", "...")
	parts := strings.Split(raw, "...")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		norm := normalizeCitationText(strings.Join(strings.Fields(p), " "))
		if len([]rune(norm)) >= 12 {
			out = append(out, norm)
		}
	}
	return out
}

// normalizeCitationText — chuẩn hoá để so câu trích với biên bản: chữ thường, bỏ dấu câu,
// gộp khoảng trắng (GIỮ dấu tiếng Việt vì câu trích nguyên văn phải khớp cả dấu).
func normalizeCitationText(s string) string {
	var b strings.Builder
	lastSpace := true
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			lastSpace = false
			continue
		}
		if !lastSpace {
			b.WriteRune(' ')
			lastSpace = true
		}
	}
	return strings.TrimSpace(b.String())
}

func (s *MeetingChatService) keywordFallbackSearch(userID, orgID uint, role, question string) []SearchHit {
	// Từ DÀI (đặc trưng) thử trước: câu hỏi tự nhiên hay có nhiều từ chung ("quốc", "hội")
	// chiếm hết chỗ trước khi tới từ mang nghĩa ("luật"), khiến đoạn chứa câu trả lời không
	// được đưa vào ngữ cảnh (đo 01/10/2026).
	words := strings.Fields(strings.ToLower(question))
	sort.SliceStable(words, func(i, j int) bool {
		return len([]rune(words[i])) > len([]rune(words[j]))
	})
	seen := map[uint]int{}
	var out []SearchHit
	for _, w := range words {
		if len([]rune(w)) < 3 {
			continue
		}
		ws, err := s.meetings.SearchTranscripts(userID, orgID, role, w, 8)
		if err != nil {
			continue
		}
		for _, h := range ws {
			// Cho phép tới 2 ĐOẠN mỗi cuộc họp: một cuộc họp có thể chứa câu trả lời ở đoạn
			// khác với đoạn khớp từ khoá đầu tiên.
			if seen[h.MeetingID] >= 2 {
				continue
			}
			seen[h.MeetingID]++
			out = append(out, h)
			if len(out) >= 12 {
				return out
			}
		}
	}
	return out
}

func parseChatAnswer(content string, allowed map[uint]bool) *ChatAnswer {
	content = strings.TrimSpace(content)
	content = strings.TrimPrefix(content, "```json")
	content = strings.TrimPrefix(content, "```")
	content = strings.TrimSuffix(content, "```")
	content = strings.TrimSpace(content)

	ans := &ChatAnswer{}
	if err := json.Unmarshal([]byte(content), ans); err != nil {
		return &ChatAnswer{Answer: strings.TrimSpace(content)}
	}
	kept := make([]ChatCitation, 0, len(ans.Citations))
	for _, c := range ans.Citations {
		c.Quote = strings.TrimSpace(c.Quote)
		if c.Quote == "" || c.Timestamp < 0 {
			continue
		}
		if !allowed[c.MeetingID] {
			continue
		}
		kept = append(kept, c)
		if len(kept) >= 10 {
			break
		}
	}
	ans.Citations = kept
	ans.Answer = strings.TrimSpace(ans.Answer)
	return ans
}
