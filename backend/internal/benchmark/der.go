package benchmark

import (
	"bufio"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// W13 — DER (Diarization Error Rate) ở mức tối thiểu nhưng ĐÚNG ĐỊNH NGHĨA.
//
// Định nghĩa dùng ở đây (theo quy ước NIST/`md-eval`):
//
//	DER = (MISS + FALSE ALARM + SPEAKER ERROR) / tổng thời lượng nói THAM CHIẾU
//
//   - MISS          — thời lượng tham chiếu CÓ người nói nhưng dự đoán không có ai.
//   - FALSE ALARM   — thời lượng dự đoán CÓ người nói nhưng tham chiếu không có ai.
//   - SPEAKER ERROR — hai bên đều có nói, nhưng nhãn dự đoán (sau khi ánh xạ) không
//     khớp nhãn tham chiếu.
//
// Hai quy ước bắt buộc phải nói rõ, nếu không con số DER sẽ vô nghĩa:
//
//  1. Ánh xạ nhãn người nói là ÁNH XẠ TỐI ƯU (thuật toán Kuhn–Munkres), không phải
//     ánh xạ tham lam: nhãn "SPEAKER_00" khớp với bất kỳ tên thật nào miễn là ánh
//     xạ 1-1 làm tổng thời gian khớp lớn nhất. Nếu không tối ưu, DER phạt cả việc
//     hệ thống tách đúng nhưng đặt tên khác.
//  2. COLLAR: các khung nằm sát biên của đoạn tham chiếu được MIỄN chấm (mặc định
//     là 0 ms, tức không miễn). Đây là quy ước để không phạt sai lệch nhỏ về mốc
//     thời gian; collar khác 0 phải được ghi vào báo cáo.
//
// Chấm theo LƯỚI THỜI GIAN (mặc định 10 ms) nên kết quả là mức xấp xỉ có kiểm soát;
// mọi con số thời lượng trong báo cáo là milli-giây và được làm tròn theo lưới.

// DefaultDERFrameMS — bước lưới mặc định khi chấm DER.
const DefaultDERFrameMS int64 = 10

// DefaultDERCollarMS — mặc định KHÔNG miễn vùng biên (0 ms).
const DefaultDERCollarMS int64 = 0

// SpeakerRegion — một vùng có người nói, đơn vị milli-giây. Khoảng là nửa mở [Start, End).
type SpeakerRegion struct {
	StartMS int64  `json:"start_ms"`
	EndMS   int64  `json:"end_ms"`
	Speaker string `json:"speaker"`
}

// DiarizationFile — kết quả tách người nói của MỘT tệp audio (định danh bằng ID).
type DiarizationFile struct {
	ID      string          `json:"id"`
	Regions []SpeakerRegion `json:"regions"`
}

// DEROptions — tham số chấm. Zero value là cấu hình mặc định (lưới 10 ms, collar 0,
// giữ cả khung có nhiều người nói tham chiếu).
type DEROptions struct {
	FrameMS  int64 `json:"frame_ms"`
	CollarMS int64 `json:"collar_ms"`
	// IgnoreOverlap — bỏ hẳn khỏi phép chấm những khung mà THAM CHIẾU có ≥2 người
	// nói cùng lúc. Mặc định false: khung đó vẫn tính là thời lượng tham chiếu và
	// được coi là ĐÚNG nếu nhãn dự đoán ánh xạ tới một trong các nhãn đang nói.
	IgnoreOverlap bool `json:"ignore_overlap"`
}

func (o DEROptions) withDefaults() DEROptions {
	if o.FrameMS <= 0 {
		o.FrameMS = DefaultDERFrameMS
	}
	if o.CollarMS < 0 {
		o.CollarMS = DefaultDERCollarMS
	}
	return o
}

// DERStats — các thành phần thời lượng (ms) của một phép chấm DER.
type DERStats struct {
	RefSpeechMS  int64 `json:"ref_speech_ms"`
	ScoredMS     int64 `json:"scored_ms"`
	IgnoredMS    int64 `json:"ignored_ms"`
	MissMS       int64 `json:"miss_ms"`
	FalseAlarmMS int64 `json:"false_alarm_ms"`
	SpeakerErrMS int64 `json:"speaker_error_ms"`
}

// TotalErrorMS — MISS + FALSE ALARM + SPEAKER ERROR (tử số của DER).
func (s DERStats) TotalErrorMS() int64 {
	return s.MissMS + s.FalseAlarmMS + s.SpeakerErrMS
}

// DER — tỉ lệ lỗi tách người nói. Không có thời lượng tham chiếu thì trả 0 và
// Result.Note nói rõ là không xác định được.
func (s DERStats) DER() float64 {
	if s.RefSpeechMS <= 0 {
		return 0
	}
	return round4(float64(s.TotalErrorMS()) / float64(s.RefSpeechMS))
}

// MissRate / FalseAlarmRate / SpeakerErrorRate — tỉ lệ từng thành phần trên cùng mẫu số.
func (s DERStats) MissRate() float64         { return s.partRate(s.MissMS) }
func (s DERStats) FalseAlarmRate() float64   { return s.partRate(s.FalseAlarmMS) }
func (s DERStats) SpeakerErrorRate() float64 { return s.partRate(s.SpeakerErrMS) }

func (s DERStats) partRate(part int64) float64 {
	if s.RefSpeechMS <= 0 {
		return 0
	}
	return round4(float64(part) / float64(s.RefSpeechMS))
}

// DERResult — kết quả chấm một tệp (hoặc một bộ tệp).
type DERResult struct {
	Files          int               `json:"files"`
	Frames         int64             `json:"frames"`
	ScoredFrames   int64             `json:"scored_frames"`
	Stats          DERStats          `json:"stats"`
	DER            float64           `json:"der"`
	MissRate       float64           `json:"miss_rate"`
	FalseAlarmRate float64           `json:"false_alarm_rate"`
	SpeakerErrRate float64           `json:"speaker_error_rate"`
	Options        DEROptions        `json:"options"`
	MappedSpeakers map[string]string `json:"mapped_speakers,omitempty"`
	RefSpeakers    []string          `json:"ref_speakers"`
	HypSpeakers    []string          `json:"hyp_speakers"`
	Note           string            `json:"note,omitempty"`
}

// DERFileResult — kết quả từng tệp trong một bộ.
type DERFileResult struct {
	ID             string            `json:"id"`
	DER            float64           `json:"der"`
	Stats          DERStats          `json:"stats"`
	MappedSpeakers map[string]string `json:"mapped_speakers,omitempty"`
	Note           string            `json:"note,omitempty"`
}

// DERRunResult — tổng hợp nhiều tệp (cộng thời lượng rồi mới chia, không lấy trung
// bình cộng của DER từng tệp — tệp dài phải có trọng số lớn hơn).
type DERRunResult struct {
	Files    int             `json:"files"`
	Stats    DERStats        `json:"stats"`
	DER      float64         `json:"der"`
	Options  DEROptions      `json:"options"`
	PerFile  []DERFileResult `json:"per_file"`
	Warnings []string        `json:"warnings,omitempty"`
}

// ScoreDiarization — chấm một cặp vùng tham chiếu/dự đoán theo định nghĩa DER ở trên.
func ScoreDiarization(ref, hyp []SpeakerRegion, opts DEROptions) DERResult {
	opts = opts.withDefaults()
	frame := opts.FrameMS

	var end int64
	for _, region := range ref {
		if region.EndMS > end {
			end = region.EndMS
		}
	}
	for _, region := range hyp {
		if region.EndMS > end {
			end = region.EndMS
		}
	}

	result := DERResult{
		Files:       1,
		Options:     opts,
		RefSpeakers: sortedSpeakers(ref),
		HypSpeakers: sortedSpeakers(hyp),
	}
	if end <= 0 {
		result.Note = "không có vùng thời gian nào để chấm"
		return result
	}

	frames := (end + frame - 1) / frame
	result.Frames = frames

	// Lượt 1: đếm cặp (tham chiếu, dự đoán) trên mọi khung có người nói — kể cả khung
	// nhiều người nói cùng lúc, mỗi cặp được cộng một lần (cách tính thời lượng chồng
	// lấn của md-eval). Đây là dữ liệu để tìm ánh xạ nhãn tối ưu.
	counts := map[speakerPair]int{}
	for i := int64(0); i < frames; i++ {
		start, stop := frameBounds(i, frame, end)
		refSpeakers := activeSpeakers(ref, start, stop)
		if len(refSpeakers) == 0 {
			continue
		}
		for _, hypSpeaker := range activeSpeakers(hyp, start, stop) {
			for _, refSpeaker := range refSpeakers {
				counts[speakerPair{refSpeaker, hypSpeaker}]++
			}
		}
	}
	// MappedSpeakers là ánh xạ THAM CHIẾU → DỰ ĐOÁN (đọc cho người: "Chủ trì = SPEAKER_00").
	result.MappedSpeakers = bestSpeakerMapping(counts)

	// Lượt 2: chấm từng khung.
	var stats DERStats
	for i := int64(0); i < frames; i++ {
		start, stop := frameBounds(i, frame, end)
		duration := stop - start
		if collarIgnored(ref, start, stop, opts.CollarMS) {
			stats.IgnoredMS += duration
			continue
		}
		refSpeakers := activeSpeakers(ref, start, stop)
		hypSpeakers := activeSpeakers(hyp, start, stop)
		if len(refSpeakers) == 0 {
			if len(hypSpeakers) > 0 {
				stats.FalseAlarmMS += duration
			}
			continue
		}
		if opts.IgnoreOverlap && len(refSpeakers) > 1 {
			stats.IgnoredMS += duration
			continue
		}
		stats.RefSpeechMS += duration
		stats.ScoredMS += duration
		result.ScoredFrames++
		switch {
		case len(hypSpeakers) == 0:
			stats.MissMS += duration
		case !speakerMatches(refSpeakers, hypSpeakers, result.MappedSpeakers):
			stats.SpeakerErrMS += duration
		}
	}

	result.Stats = stats
	result.DER = stats.DER()
	result.MissRate = stats.MissRate()
	result.FalseAlarmRate = stats.FalseAlarmRate()
	result.SpeakerErrRate = stats.SpeakerErrorRate()
	if stats.RefSpeechMS == 0 {
		result.Note = "tham chiếu không có thời lượng nói nào → DER không xác định, con số 0 ở đây KHÔNG phải là kết quả tốt"
	}
	return result
}

// ScoreDiarizationSet — chấm nhiều tệp rồi tổng hợp. Tệp không có vùng tham chiếu
// vẫn có thể có FALSE ALARM thuần; khi đó tổng mẫu số bằng 0 và kết quả được nêu
// cảnh báo thay vì báo "DER 0".
func ScoreDiarizationSet(pairs []DiarizationPair, opts DEROptions) DERRunResult {
	opts = opts.withDefaults()
	run := DERRunResult{Options: opts}
	for _, pair := range pairs {
		fileResult := ScoreDiarization(pair.Ref, pair.Hyp, opts)
		run.PerFile = append(run.PerFile, DERFileResult{
			ID:             pair.ID,
			DER:            fileResult.DER,
			Stats:          fileResult.Stats,
			MappedSpeakers: fileResult.MappedSpeakers,
			Note:           fileResult.Note,
		})
		run.Stats.RefSpeechMS += fileResult.Stats.RefSpeechMS
		run.Stats.ScoredMS += fileResult.Stats.ScoredMS
		run.Stats.IgnoredMS += fileResult.Stats.IgnoredMS
		run.Stats.MissMS += fileResult.Stats.MissMS
		run.Stats.FalseAlarmMS += fileResult.Stats.FalseAlarmMS
		run.Stats.SpeakerErrMS += fileResult.Stats.SpeakerErrMS
	}
	run.Files = len(pairs)
	run.DER = run.Stats.DER()
	if run.Stats.RefSpeechMS == 0 {
		run.Warnings = append(run.Warnings, "tổng thời lượng nói tham chiếu bằng 0 → DER không xác định")
	}
	return run
}

// DiarizationPair — một tệp audio với cả tham chiếu lẫn dự đoán.
type DiarizationPair struct {
	ID  string
	Ref []SpeakerRegion
	Hyp []SpeakerRegion
}

// ParseRTTM — đọc danh sách vùng từ nội dung RTTM (NIST) để người làm nhãn không
// phải chuyển tay. Bỏ qua dòng trống, dòng chú thích và mọi loại không phải SPEAKER.
//
// Cột theo chuẩn: <type> <file> <chnl> <start(s)> <dur(s)> <NA> <NA> <speaker> <NA> <NA>
func ParseRTTM(content string) ([]SpeakerRegion, error) {
	var regions []SpeakerRegion
	scanner := bufio.NewScanner(strings.NewReader(content))
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	lineNumber := 0
	for scanner.Scan() {
		lineNumber++
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, ";") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 8 {
			return nil, fmt.Errorf("RTTM dòng %d: cần ít nhất 8 cột, có %d", lineNumber, len(fields))
		}
		if !strings.EqualFold(fields[0], "SPEAKER") {
			continue
		}
		startSeconds, err := strconv.ParseFloat(fields[3], 64)
		if err != nil {
			return nil, fmt.Errorf("RTTM dòng %d: mốc bắt đầu không phải số: %q", lineNumber, fields[3])
		}
		durationSeconds, err := strconv.ParseFloat(fields[4], 64)
		if err != nil {
			return nil, fmt.Errorf("RTTM dòng %d: thời lượng không phải số: %q", lineNumber, fields[4])
		}
		if durationSeconds <= 0 {
			return nil, fmt.Errorf("RTTM dòng %d: thời lượng phải dương: %q", lineNumber, fields[4])
		}
		speaker := fields[7]
		if speaker == "" || strings.EqualFold(speaker, "<NA>") {
			return nil, fmt.Errorf("RTTM dòng %d: thiếu nhãn người nói", lineNumber)
		}
		regions = append(regions, SpeakerRegion{
			StartMS: int64(math.Round(startSeconds * 1000)),
			EndMS:   int64(math.Round((startSeconds + durationSeconds) * 1000)),
			Speaker: speaker,
		})
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	sort.SliceStable(regions, func(i, j int) bool { return regions[i].StartMS < regions[j].StartMS })
	return regions, nil
}

// --- chi tiết cài đặt ---

type speakerPair struct{ ref, hyp string }

func frameBounds(index, frame, end int64) (int64, int64) {
	start := index * frame
	stop := start + frame
	if stop > end {
		stop = end
	}
	return start, stop
}

func activeSpeakers(regions []SpeakerRegion, start, stop int64) []string {
	var speakers []string
	for _, region := range regions {
		if region.Speaker == "" {
			continue
		}
		if overlapMS(region.StartMS, region.EndMS, start, stop) <= 0 {
			continue
		}
		if !containsString(speakers, region.Speaker) {
			speakers = append(speakers, region.Speaker)
		}
	}
	sort.Strings(speakers)
	return speakers
}

func overlapMS(aStart, aEnd, bStart, bEnd int64) int64 {
	start := max(aStart, bStart)
	stop := min(aEnd, bEnd)
	if stop <= start {
		return 0
	}
	return stop - start
}

func collarIgnored(ref []SpeakerRegion, start, stop, collar int64) bool {
	if collar <= 0 {
		return false
	}
	for _, region := range ref {
		if overlapMS(start, stop, region.StartMS-collar, region.StartMS+collar) > 0 {
			return true
		}
		if overlapMS(start, stop, region.EndMS-collar, region.EndMS+collar) > 0 {
			return true
		}
	}
	return false
}

// speakerMatches — khung được coi là ĐÚNG người nói nếu tồn tại một nhãn tham chiếu
// đang nói ở khung đó mà nhãn dự đoán (theo ánh xạ tham chiếu → dự đoán) cũng đang nói.
// Nhãn tham chiếu không có trong ánh xạ thì phải khớp đúng tên.
func speakerMatches(refSpeakers, hypSpeakers []string, mapping map[string]string) bool {
	for _, refSpeaker := range refSpeakers {
		mapped, ok := mapping[refSpeaker]
		if !ok {
			mapped = refSpeaker
		}
		if containsString(hypSpeakers, mapped) {
			return true
		}
	}
	return false
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func sortedSpeakers(regions []SpeakerRegion) []string {
	seen := map[string]bool{}
	var speakers []string
	for _, region := range regions {
		if region.Speaker == "" || seen[region.Speaker] {
			continue
		}
		seen[region.Speaker] = true
		speakers = append(speakers, region.Speaker)
	}
	sort.Strings(speakers)
	return speakers
}

// bestSpeakerMapping — ánh xạ 1-1 giữa nhãn tham chiếu và nhãn dự đoán sao cho TỔNG
// số khung khớp là lớn nhất (bài toán gán tối ưu, không phải tham lam theo cặp lớn
// nhất). Chỉ giữ các cặp có bằng chứng (>0 khung).
func bestSpeakerMapping(counts map[speakerPair]int) map[string]string {
	if len(counts) == 0 {
		return nil
	}
	refSeen := map[string]bool{}
	hypSeen := map[string]bool{}
	for pair := range counts {
		refSeen[pair.ref] = true
		hypSeen[pair.hyp] = true
	}
	refSpeakers := sortedKeys(refSeen)
	hypSpeakers := sortedKeys(hypSeen)
	size := max(len(refSpeakers), len(hypSpeakers))
	weights := make([][]int, size)
	for i := range weights {
		weights[i] = make([]int, size)
	}
	for i, refSpeaker := range refSpeakers {
		for j, hypSpeaker := range hypSpeakers {
			weights[i][j] = counts[speakerPair{refSpeaker, hypSpeaker}]
		}
	}
	assignment := optimalAssignmentMax(weights)
	mapping := map[string]string{}
	for i, j := range assignment {
		if i >= len(refSpeakers) || j < 0 || j >= len(hypSpeakers) {
			continue
		}
		if weights[i][j] == 0 {
			continue
		}
		mapping[refSpeakers[i]] = hypSpeakers[j]
	}
	if len(mapping) == 0 {
		return nil
	}
	return mapping
}

func sortedKeys(values map[string]bool) []string {
	out := make([]string, 0, len(values))
	for value := range values {
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

// optimalAssignmentMax — gán tối ưu trên ma trận ĐIỂM (càng lớn càng tốt) bằng thuật
// toán Kuhn–Munkres (biến thể JV, O(n³)). Ma trận được đệm 0 cho cân vuông; trả về
// chỉ số cột đã gán cho từng hàng (-1 nếu không gán).
func optimalAssignmentMax(weights [][]int) []int {
	size := len(weights)
	assignment := make([]int, size)
	for i := range assignment {
		assignment[i] = -1
	}
	if size == 0 {
		return assignment
	}
	// Chuyển sang bài toán cực tiểu: cost = maxWeight - weight.
	maxWeight := 0
	for _, row := range weights {
		for _, weight := range row {
			if weight > maxWeight {
				maxWeight = weight
			}
		}
	}
	cost := make([][]int, size)
	for i, row := range weights {
		cost[i] = make([]int, size)
		for j, weight := range row {
			cost[i][j] = maxWeight - weight
		}
	}

	const infinity = math.MaxInt32
	u := make([]int, size+1)
	v := make([]int, size+1)
	p := make([]int, size+1)
	way := make([]int, size+1)
	for i := 1; i <= size; i++ {
		p[0] = i
		j0 := 0
		minv := make([]int, size+1)
		used := make([]bool, size+1)
		for j := range minv {
			minv[j] = infinity
		}
		for {
			used[j0] = true
			i0 := p[j0]
			delta := infinity
			j1 := 0
			for j := 1; j <= size; j++ {
				if used[j] {
					continue
				}
				current := cost[i0-1][j-1] - u[i0] - v[j]
				if current < minv[j] {
					minv[j] = current
					way[j] = j0
				}
				if minv[j] < delta {
					delta = minv[j]
					j1 = j
				}
			}
			for j := 0; j <= size; j++ {
				if used[j] {
					u[p[j]] += delta
					v[j] -= delta
				} else {
					minv[j] -= delta
				}
			}
			j0 = j1
			if p[j0] == 0 {
				break
			}
		}
		for j0 != 0 {
			j1 := way[j0]
			p[j0] = p[j1]
			j0 = j1
		}
	}
	for j := 1; j <= size; j++ {
		if p[j] != 0 {
			assignment[p[j]-1] = j - 1
		}
	}
	return assignment
}
