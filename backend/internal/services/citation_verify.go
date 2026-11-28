package services

import (
	"strings"
	"unicode"

	"cohere-stt-backend/internal/models"
)

// W08 — kiểm chứng trích dẫn (finding AI-02).
//
// Trước đây trích dẫn chỉ bị lọc theo chỉ số đoạn: chỉ cần `segment_index` nằm
// trong khoảng hợp lệ là được giữ, còn câu trích dẫn có thật trong transcript
// hay không thì không ai kiểm. Model chỉ cần bịa một câu và gán vào một chỉ số
// đúng là biên bản có "căn cứ" giả.
//
// Ở đây: câu trích dẫn phải khớp thật với nội dung đoạn được trỏ tới (sau khi
// chuẩn hoá), nếu không thì bị TỪ CHỐI — kể cả khi chỉ số hợp lệ. Trích dẫn khớp
// ở đoạn lân cận thì chỉ số được sửa lại cho đúng và mốc thời gian được gắn vào
// để UI nhảy tới đúng đoạn/audio.

const (
	// minQuoteWords / minQuoteChars — trích dẫn quá ngắn không đủ để kiểm chứng.
	minQuoteWords = 2
	minQuoteChars = 6
	// quoteWindow — số đoạn lân cận được phép dò khi trích dẫn vắt qua ranh giới.
	quoteWindow = 1
	// fuzzyMatchThreshold — ngưỡng tương đồng để GIỮ LẠI một trích dẫn nghi bị nhận dạng sai.
	// Vì sao cần lớp này: bản ghi do ASR tạo, model nghe "chị" thành "chỉ" là chuyện thường, và
	// trước đây câu trích như vậy bị TỪ CHỐI SẠCH — mất một căn cứ có thật chỉ vì một chữ.
	// Ngưỡng 0.8: câu từ 6 từ trở lên lệch một-hai từ vẫn qua; câu khác nghĩa thì không.
	fuzzyMatchThreshold = 0.8
	// fuzzyMinTokens/fuzzyMinMatched — chặn câu ngắn toàn từ đệm khớp nhờ may mắn.
	fuzzyMinTokens  = 4
	fuzzyMinMatched = 4
)

// NormalizeQuote — chuẩn hoá để so khớp: bỏ khác biệt hoa/thường, dấu câu và
// khoảng trắng. KHÔNG bỏ dấu tiếng Việt: "má" và "ma" là hai từ khác nghĩa, bỏ
// dấu sẽ khiến trích dẫn sai vẫn được chấp nhận.
func NormalizeQuote(value string) string {
	var sb strings.Builder
	lastSpace := true
	for _, r := range strings.ToLower(strings.TrimSpace(value)) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			sb.WriteRune(r)
			lastSpace = false
		case unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r):
			if !lastSpace {
				sb.WriteRune(' ')
				lastSpace = true
			}
		default:
			if !lastSpace {
				sb.WriteRune(' ')
				lastSpace = true
			}
		}
	}
	return strings.TrimSpace(sb.String())
}

func quoteWordCount(normalized string) int {
	if normalized == "" {
		return 0
	}
	return len(strings.Fields(normalized))
}

// CitationVerification — kết quả kiểm chứng.
type CitationVerification struct {
	Citations []SummaryCitation
	Rejected  int
	Corrected int
	// Fuzzy — số trích dẫn được GIỮ LẠI nhưng CHƯA đối chiếu được (nghi bị nhận dạng sai).
	// Đếm riêng để người vận hành thấy chất lượng bản ghi, không lẫn với "khớp chính xác".
	Fuzzy int
}

// VerifyCitations lọc danh sách trích dẫn theo nội dung transcript thật.
//
// Trả về các trích dẫn còn giữ (đã đặt Verified, Start/End, và sửa lại
// SegmentIndex nếu câu trích dẫn nằm ở đoạn lân cận), số bị từ chối và số phải
// sửa chỉ số.
func VerifyCitations(cites []SummaryCitation, segments []models.Segment) CitationVerification {
	result := CitationVerification{Citations: make([]SummaryCitation, 0, len(cites))}
	if len(cites) == 0 {
		return result
	}

	normalizedSegments := make([]string, len(segments))
	for i, segment := range segments {
		normalizedSegments[i] = NormalizeQuote(segment.Text)
	}

	for _, cite := range cites {
		cite.Claim = strings.TrimSpace(cite.Claim)
		cite.Quote = strings.TrimSpace(cite.Quote)
		if cite.Claim == "" || cite.Quote == "" {
			result.Rejected++
			continue
		}
		quote := NormalizeQuote(cite.Quote)
		if quoteWordCount(quote) < minQuoteWords || len(quote) < minQuoteChars {
			// Trích dẫn quá ngắn để kiểm chứng: không giữ lại làm "căn cứ".
			result.Rejected++
			continue
		}
		if len(segments) == 0 {
			// Không có transcript để đối chiếu (ví dụ bản ghi chỉ còn văn bản):
			// giữ lại nhưng KHÔNG đánh dấu đã kiểm chứng.
			cite.Verified = false
			result.Citations = append(result.Citations, cite)
			continue
		}

		index, ok := findQuote(quote, normalizedSegments, cite.SegmentIndex)
		if !ok {
			// Không khớp chính xác: thử lớp "gần khớp" (nghi nhận dạng sai). Không đạt ngưỡng thì
			// TỪ CHỐI — giữ một câu trích bịa còn tệ hơn bỏ sót.
			fuzzyIndex, score := closestQuote(quote, normalizedSegments, cite.SegmentIndex)
			if score < fuzzyMatchThreshold {
				result.Rejected++
				continue
			}
			cite.Verified = false
			cite.MatchScore = score
			if fuzzyIndex != cite.SegmentIndex {
				cite.Corrected = true
				result.Corrected++
			}
			cite.SegmentIndex = fuzzyIndex
			cite.Start = segments[fuzzyIndex].Start
			cite.End = segments[fuzzyIndex].End
			if cite.Speaker == "" {
				cite.Speaker = segments[fuzzyIndex].Speaker
			}
			result.Citations = append(result.Citations, cite)
			result.Fuzzy++
			if len(result.Citations) >= 30 {
				break
			}
			continue
		}
		if index != cite.SegmentIndex {
			cite.Corrected = true
			result.Corrected++
		}
		cite.SegmentIndex = index
		cite.Verified = true
		cite.Start = segments[index].Start
		cite.End = segments[index].End
		if cite.Speaker == "" {
			cite.Speaker = segments[index].Speaker
		}
		result.Citations = append(result.Citations, cite)
		if len(result.Citations) >= 30 {
			break
		}
	}
	return result
}

// findQuote tìm câu trích dẫn: ưu tiên đúng đoạn được trỏ tới, sau đó tới các
// đoạn lân cận (trích dẫn có thể vắt qua ranh giới phân đoạn). Trả về chỉ số
// đoạn thật chứa câu trích dẫn.
func findQuote(quote string, normalizedSegments []string, preferred int) (int, bool) {
	if preferred >= 0 && preferred < len(normalizedSegments) && strings.Contains(normalizedSegments[preferred], quote) {
		return preferred, true
	}
	for offset := 1; offset <= quoteWindow; offset++ {
		for _, candidate := range []int{preferred - offset, preferred + offset} {
			if candidate < 0 || candidate >= len(normalizedSegments) {
				continue
			}
			if strings.Contains(normalizedSegments[candidate], quote) {
				return candidate, true
			}
		}
	}
	// Trích dẫn vắt qua ranh giới hai đoạn liền nhau.
	for start := 0; start+1 < len(normalizedSegments); start++ {
		combined := normalizedSegments[start] + " " + normalizedSegments[start+1]
		if strings.Contains(combined, quote) {
			if absInt(start-preferred) <= quoteWindow || absInt(start+1-preferred) <= quoteWindow {
				return start, true
			}
		}
	}
	return 0, false
}

// closestQuote — tìm đoạn gần khớp nhất trong đoạn được trỏ tới và các đoạn lân cận, trả về chỉ số
// đoạn cùng tỉ lệ tương đồng (0..1). Chỉ dò trong cửa sổ hẹp: một câu hao hao ở đoạn cách xa vài phút
// không phải là căn cứ cho nhận định này.
//
// Điểm tính bằng dãy con chung dài nhất (LCS) trên từng khung có độ dài xấp xỉ câu trích, KHÔNG so
// khớp tập từ: "sếp giao việc cho tôi" và "tôi giao việc cho sếp" cùng tập từ nhưng khác nghĩa.
func closestQuote(quote string, normalizedSegments []string, preferred int) (int, float64) {
	quoteTokens := strings.Fields(quote)
	if len(quoteTokens) < fuzzyMinTokens {
		return 0, 0
	}
	bestIndex, bestScore := 0, 0.0
	for _, candidate := range candidateIndexes(len(normalizedSegments), preferred) {
		score := segmentSimilarity(quoteTokens, strings.Fields(normalizedSegments[candidate]))
		if score > bestScore {
			bestIndex, bestScore = candidate, score
		}
	}
	if bestScore > 0.99 {
		// Khớp tới mức này mà không qua được đường khớp chính xác là chuyện lạ; kẹp lại để một câu
		// "gần khớp" không bao giờ trông như đã đối chiếu xong.
		bestScore = 0.99
	}
	return bestIndex, float64(int(bestScore*100+0.5)) / 100
}

// candidateIndexes — đoạn được trỏ tới trước, rồi tới các đoạn lân cận trong cửa sổ cho phép.
func candidateIndexes(total, preferred int) []int {
	indexes := make([]int, 0, 1+2*quoteWindow)
	if preferred >= 0 && preferred < total {
		indexes = append(indexes, preferred)
	}
	for offset := 1; offset <= quoteWindow; offset++ {
		for _, candidate := range []int{preferred - offset, preferred + offset} {
			if candidate >= 0 && candidate < total {
				indexes = append(indexes, candidate)
			}
		}
	}
	return indexes
}

// segmentSimilarity — tỉ lệ token của câu trích xuất hiện ĐÚNG THỨ TỰ trong đoạn, lấy theo khung tốt
// nhất có độ dài xấp xỉ câu trích. Khung nào làm sai lệch token định lượng/thời gian thì bị loại.
func segmentSimilarity(quoteTokens, segmentTokens []string) float64 {
	if len(quoteTokens) < fuzzyMinTokens || len(segmentTokens) == 0 {
		return 0
	}
	best := 0.0
	for _, size := range []int{len(quoteTokens) - 1, len(quoteTokens), len(quoteTokens) + 1} {
		if size <= 0 || size > len(segmentTokens) {
			continue
		}
		for start := 0; start+size <= len(segmentTokens); start++ {
			window := segmentTokens[start : start+size]
			if !quantitiesMatch(quoteTokens, window) {
				continue
			}
			matched := longestCommonSubsequence(quoteTokens, window)
			if matched < fuzzyMinMatched {
				continue
			}
			score := float64(matched) / float64(len(quoteTokens))
			if score > best {
				best = score
			}
		}
	}
	return best
}

// protectedToken — token mang nghĩa định lượng hoặc thời gian: số, đơn vị đếm/tiền, tháng, ngày, quy.
//
// Vì sao phải bảo vệ riêng: lệch một chữ trong câu dài vẫn cho điểm rất cao (0.92), nên nếu chỉ dựa
// vào ngưỡng thì "tháng mười hai" đổi thành "tháng giêng" vẫn qua — một hạn chót bị đổi vẫn được giữ
// làm căn cứ. Lớp gần khớp sinh ra để tha lỗi NGHE LỆCH CHỮ của ASR, không phải để tha cho con số.
//
// Đánh đổi có ý thức: "30/12" và "ba mươi tháng mười hai" là cùng một ngày nhưng bị coi là KHÁC nhau
// (hệ thống không có bộ đọc ngày tiếng Việt) ⇒ trích dẫn kiểu đó bị từ chối. Thà từ chối còn hơn giữ
// một con số chưa được kiểm.
func protectedToken(token string) bool {
	if strings.ContainsAny(token, "0123456789") {
		return true
	}
	// Lưu ý: NormalizeQuote GIỮ dấu tiếng Việt, nên phải liệt kê cả dạng có dấu. Bản đầu tiên chỉ
	// liệt kê dạng không dấu nên luật này gần như không bao giờ chạy — test bắt được (đổi "tháng
	// giêng" vẫn lọt ở mức 0.92).
	switch token {
	case "không", "khong", "một", "mot", "hai", "ba", "bốn", "bon", "tư", "tu",
		"năm", "nam", "sáu", "sau", "bảy", "bay", "tám", "tam", "chín", "chin",
		"mười", "muoi", "mươi", "trăm", "tram", "nghìn", "nghin", "ngàn", "ngan",
		"triệu", "trieu", "tỷ", "ty", "tháng", "thang", "ngày", "ngay", "giờ", "gio",
		"phút", "phut", "giây", "giay", "tuần", "tuan", "quý", "quy", "phần", "phan",
		"đồng", "dong":
		return true
	}
	return false
}

// quantitiesMatch — mọi token định lượng/thời gian trong câu trích phải xuất hiện NGUYÊN VẸN và ĐÚNG
// THỨ TỰ trong khung được so.
func quantitiesMatch(quoteTokens, window []string) bool {
	wanted := protectedTokensOf(quoteTokens)
	if len(wanted) == 0 {
		return true
	}
	return longestCommonSubsequence(wanted, protectedTokensOf(window)) == len(wanted)
}

func protectedTokensOf(tokens []string) []string {
	protected := make([]string, 0, len(tokens))
	for i, token := range tokens {
		if !protectedToken(token) {
			continue
		}
		protected = append(protected, token)
		// "tháng" đi kèm tên tháng — tập tên tháng không liệt kê hết được (giêng, chạp, riêng…),
		// nên từ NGAY SAU "tháng" cũng được bảo vệ. Chỉ mở rộng cho "tháng": sau "triệu"/"nghìn"
		// là số đã được bảo vệ sẵn, còn mở rộng bừa sẽ chặn oan những câu lệch chữ bình thường.
		if (token == "tháng" || token == "thang") && i+1 < len(tokens) {
			protected = append(protected, tokens[i+1])
		}
	}
	return protected
}

// longestCommonSubsequence — số token khớp theo đúng thứ tự (không cần liền nhau).
func longestCommonSubsequence(left, right []string) int {
	previous := make([]int, len(right)+1)
	current := make([]int, len(right)+1)
	for _, l := range left {
		for j, r := range right {
			if l == r {
				current[j+1] = previous[j] + 1
				continue
			}
			if previous[j+1] > current[j] {
				current[j+1] = previous[j+1]
			} else {
				current[j+1] = current[j]
			}
		}
		previous, current = current, previous
		for i := range current {
			current[i] = 0
		}
	}
	best := 0
	for _, value := range previous {
		if value > best {
			best = value
		}
	}
	return best
}

func absInt(value int) int {
	if value < 0 {
		return -value
	}
	return value
}
