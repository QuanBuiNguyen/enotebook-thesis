// Package benchmark — đo chất lượng ASR và biên bản AI (W13).
//
// Nguyên tắc của gói này:
//   - Không dùng HTTP 200 làm bằng chứng đúng: mọi kết luận đều dựa trên phép so
//     với ĐÁP ÁN (reference) và được báo kèm danh sách ca sai.
//   - Không có con số hứa hẹn nào được viết cứng trong code; harness chỉ đo.
//   - Dữ liệu mẫu (seed) phải tự khai báo `seed: true` để báo cáo không bị đọc
//     nhầm thành kết quả nghiệm thu sản phẩm.
package benchmark

import (
	"math"
	"sort"
	"strings"
	"time"
	"unicode"
)

// NormalizeForScoring — chuẩn hoá để chấm điểm: chữ thường, bỏ dấu câu, gộp
// khoảng trắng. GIỮ dấu tiếng Việt: bỏ dấu sẽ che mất lỗi ASR thật.
func NormalizeForScoring(text string) string {
	var sb strings.Builder
	pendingSpace := false
	for _, r := range strings.ToLower(strings.TrimSpace(text)) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			if pendingSpace && sb.Len() > 0 {
				sb.WriteRune(' ')
			}
			pendingSpace = false
			sb.WriteRune(r)
		default:
			pendingSpace = true
		}
	}
	return sb.String()
}

// FoldDiacritics — bỏ dấu tiếng Việt (dùng cho chỉ số phụ, không thay WER).
func FoldDiacritics(text string) string {
	var sb strings.Builder
	for _, r := range text {
		if folded, ok := vietnameseFold[r]; ok {
			sb.WriteRune(folded)
			continue
		}
		sb.WriteRune(r)
	}
	return sb.String()
}

var vietnameseFold = map[rune]rune{
	'à': 'a', 'á': 'a', 'ả': 'a', 'ã': 'a', 'ạ': 'a',
	'ă': 'a', 'ằ': 'a', 'ắ': 'a', 'ẳ': 'a', 'ẵ': 'a', 'ặ': 'a',
	'â': 'a', 'ầ': 'a', 'ấ': 'a', 'ẩ': 'a', 'ẫ': 'a', 'ậ': 'a',
	'đ': 'd',
	'è': 'e', 'é': 'e', 'ẻ': 'e', 'ẽ': 'e', 'ẹ': 'e',
	'ê': 'e', 'ề': 'e', 'ế': 'e', 'ể': 'e', 'ễ': 'e', 'ệ': 'e',
	'ì': 'i', 'í': 'i', 'ỉ': 'i', 'ĩ': 'i', 'ị': 'i',
	'ò': 'o', 'ó': 'o', 'ỏ': 'o', 'õ': 'o', 'ọ': 'o',
	'ô': 'o', 'ồ': 'o', 'ố': 'o', 'ổ': 'o', 'ỗ': 'o', 'ộ': 'o',
	'ơ': 'o', 'ờ': 'o', 'ớ': 'o', 'ở': 'o', 'ỡ': 'o', 'ợ': 'o',
	'ù': 'u', 'ú': 'u', 'ủ': 'u', 'ũ': 'u', 'ụ': 'u',
	'ư': 'u', 'ừ': 'u', 'ứ': 'u', 'ử': 'u', 'ữ': 'u', 'ự': 'u',
	'ỳ': 'y', 'ý': 'y', 'ỷ': 'y', 'ỹ': 'y', 'ỵ': 'y',
}

// ErrorRate — kết quả một phép đo lỗi (WER/CER): số đơn vị tham chiếu và các
// loại thao tác, kèm tỉ lệ. Giữ chi tiết để báo cáo giải thích được con số.
type ErrorRate struct {
	RefUnits      int     `json:"ref_units"`
	Substitutions int     `json:"substitutions"`
	Deletions     int     `json:"deletions"`
	Insertions    int     `json:"insertions"`
	Rate          float64 `json:"rate"`
}

// WordErrorRate — tỉ lệ lỗi theo TỪ (WER).
func WordErrorRate(ref, hyp string) ErrorRate {
	return errorRate(splitRunes(NormalizeForScoring(ref)), splitRunes(NormalizeForScoring(hyp)))
}

// CharErrorRate — tỉ lệ lỗi theo KÝ TỰ (CER).
func CharErrorRate(ref, hyp string) ErrorRate {
	return errorRate(charUnits(NormalizeForScoring(ref)), charUnits(NormalizeForScoring(hyp)))
}

func splitRunes(text string) []string {
	if text == "" {
		return nil
	}
	return strings.Split(text, " ")
}

func charUnits(text string) []string {
	out := make([]string, 0, len(text))
	for _, r := range text {
		if r == ' ' {
			continue
		}
		out = append(out, string(r))
	}
	return out
}

func errorRate(ref, hyp []string) ErrorRate {
	sub, del, ins := editCounts(ref, hyp)
	den := len(ref)
	if den == 0 {
		den = 1
	}
	return ErrorRate{
		RefUnits:      len(ref),
		Substitutions: sub,
		Deletions:     del,
		Insertions:    ins,
		Rate:          round4(float64(sub+del+ins) / float64(den)),
	}
}

// editCounts — Levenshtein có đếm riêng thay thế / xoá / chèn bằng truy vết.
func editCounts(ref, hyp []string) (sub, del, ins int) {
	n, m := len(ref), len(hyp)
	d := make([][]int, n+1)
	for i := range d {
		d[i] = make([]int, m+1)
		d[i][0] = i
	}
	for j := 0; j <= m; j++ {
		d[0][j] = j
	}
	for i := 1; i <= n; i++ {
		for j := 1; j <= m; j++ {
			cost := 1
			if ref[i-1] == hyp[j-1] {
				cost = 0
			}
			d[i][j] = min3(d[i-1][j]+1, d[i][j-1]+1, d[i-1][j-1]+cost)
		}
	}
	i, j := n, m
	for i > 0 || j > 0 {
		switch {
		case i > 0 && j > 0 && ref[i-1] == hyp[j-1] && d[i][j] == d[i-1][j-1]:
			i--
			j--
		case i > 0 && j > 0 && d[i][j] == d[i-1][j-1]+1:
			sub++
			i--
			j--
		case i > 0 && d[i][j] == d[i-1][j]+1:
			del++
			i--
		default:
			ins++
			j--
		}
	}
	return sub, del, ins
}

func min3(a, b, c int) int {
	if b < a {
		a = b
	}
	if c < a {
		a = c
	}
	return a
}

func round4(value float64) float64 { return math.Round(value*10000) / 10000 }

// SpeakerAssignmentAccuracy — tỉ lệ đoạn được gán ĐÚNG người nói, sau khi ánh xạ
// nhãn dự đoán sang nhãn tham chiếu theo cặp xuất hiện nhiều nhất.
//
// Đây là chỉ số gán người nói (attribution), KHÔNG phải DER đầy đủ: DER thật cần
// mốc thời gian (RTTM), collar, bỏ sót và báo động giả — xem phần "còn lại" của
// tài liệu W13.
func SpeakerAssignmentAccuracy(refLabels, hypLabels []string) float64 {
	if len(refLabels) == 0 || len(refLabels) != len(hypLabels) {
		return 0
	}
	type pair struct{ ref, hyp string }
	counts := map[pair]int{}
	for i := range refLabels {
		counts[pair{refLabels[i], hypLabels[i]}]++
	}
	usedRef := map[string]bool{}
	usedHyp := map[string]bool{}
	mapping := map[string]string{}
	type scored struct {
		pair  pair
		count int
	}
	all := make([]scored, 0, len(counts))
	for p, c := range counts {
		all = append(all, scored{p, c})
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].count != all[j].count {
			return all[i].count > all[j].count
		}
		if all[i].pair.ref != all[j].pair.ref {
			return all[i].pair.ref < all[j].pair.ref
		}
		return all[i].pair.hyp < all[j].pair.hyp
	})
	for _, item := range all {
		if usedRef[item.pair.ref] || usedHyp[item.pair.hyp] {
			continue
		}
		usedRef[item.pair.ref] = true
		usedHyp[item.pair.hyp] = true
		mapping[item.pair.ref] = item.pair.hyp
	}
	correct := 0
	for i := range refLabels {
		if mapping[refLabels[i]] == hypLabels[i] {
			correct++
		}
	}
	return round4(float64(correct) / float64(len(refLabels)))
}

// Percentiles — p50/p95/p99 theo phương pháp nearest-rank (mẫu nhỏ, không nội suy).
func Percentiles(durations []time.Duration) (p50, p95, p99 time.Duration) {
	if len(durations) == 0 {
		return 0, 0, 0
	}
	sorted := append([]time.Duration(nil), durations...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	at := func(percent float64) time.Duration {
		idx := int(math.Ceil(percent/100*float64(len(sorted)))) - 1
		if idx < 0 {
			idx = 0
		}
		if idx >= len(sorted) {
			idx = len(sorted) - 1
		}
		return sorted[idx]
	}
	return at(50), at(95), at(99)
}

// CorpusFile — bộ dữ liệu chấm ASR. `Seed: true` nghĩa là dữ liệu dựng tay để
// kiểm tra chính harness, KHÔNG phải kết quả nghiệm thu.
type CorpusFile struct {
	Name     string        `json:"name"`
	Seed     bool          `json:"seed"`
	Segments []SegmentCase `json:"segments"`
}

// SegmentCase — một đoạn có đáp án: câu đúng, câu ASR đã sinh, loại nội dung
// (tên riêng / số / ngày / nói chồng / ồn / xa mic) và nhãn người nói.
type SegmentCase struct {
	ID         string `json:"id"`
	Category   string `json:"category"`
	Reference  string `json:"reference"`
	Hypothesis string `json:"hypothesis"`
	SpeakerRef string `json:"speaker_ref"`
	SpeakerHyp string `json:"speaker_hyp"`
	// AudioSeconds / ProcessSeconds dùng để tính RTF (thời gian xử lý / thời
	// lượng audio). Thiếu một trong hai thì đoạn đó không vào mẫu RTF.
	AudioSeconds   float64 `json:"audio_seconds"`
	ProcessSeconds float64 `json:"process_seconds"`
}
