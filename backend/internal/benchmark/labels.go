package benchmark

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"cohere-stt-backend/internal/models"
)

// W13 — bộ khung CORPUS CÓ NHÃN.
//
// Một tệp nhãn là nguồn sự thật duy nhất của một lần nghiệm thu: nó chứa câu ĐÚNG,
// loại nội dung, nhãn người nói, mốc thời gian tách người nói và đáp án biên bản.
// Kết quả của model KHÔNG nằm trong tệp này — chúng nằm ở tệp "run" riêng (xem
// comparison.go) để nhiều model/cấu hình cùng chấm trên MỘT bộ nhãn.
//
// Quy tắc bắt buộc: dữ liệu do người làm tay trong lúc dựng harness phải khai
// `"seed": true`; báo cáo sẽ nói rõ và cổng chặn sẽ không kết luận ĐẠT.

// Mốc của W13: 30 đoạn có nhãn (chia tune/holdout) và 20 ca biên bản có đáp án.
const (
	TargetCorpusSegments = 30
	TargetSummaryCases   = 20
)

// Các phần chia bộ dữ liệu.
const (
	SplitTune    = "tune"
	SplitHoldout = "holdout"
)

// Các loại nội dung bắt buộc phải có trong corpus thật của W13.
var requiredCategories = []string{"proper_name", "number", "date", "noise", "overlap", "far_mic"}

// knownCategories — loại nội dung được hiểu bởi harness; loại khác chỉ sinh cảnh
// báo (vẫn chấm được, nhưng có thể là gõ sai).
var knownCategories = map[string]bool{
	"clean": true, "proper_name": true, "number": true, "date": true,
	"noise": true, "overlap": true, "far_mic": true, "accent": true,
}

// LabelSet — toàn bộ bộ nhãn.
type LabelSet struct {
	Name      string             `json:"name"`
	Seed      bool               `json:"seed"`
	Version   int                `json:"version"`
	Guideline string             `json:"guideline,omitempty"`
	Segments  []LabelSegment     `json:"segments"`
	Diar      []DiarizationFile  `json:"diarization,omitempty"`
	Summaries []SummaryLabelCase `json:"summary_cases,omitempty"`
	Notes     string             `json:"notes,omitempty"`
}

// LabelSegment — một đoạn audio có nhãn.
type LabelSegment struct {
	ID       string `json:"id"`
	Category string `json:"category"`
	Split    string `json:"split,omitempty"`
	// Reference — câu ĐÚNG do người nghe gõ lại. Bắt buộc.
	Reference  string `json:"reference"`
	SpeakerRef string `json:"speaker_ref,omitempty"`
	// AudioSeconds — thời lượng đoạn audio; thiếu thì đoạn đó không vào mẫu RTF.
	AudioSeconds float64 `json:"audio_seconds,omitempty"`
	AudioFile    string  `json:"audio_file,omitempty"`
	// AccentRegion — vùng miền/giọng; W13 yêu cầu có giọng vùng miền trong corpus.
	AccentRegion string `json:"accent_region,omitempty"`
	// MustInclude — các cụm BẮT BUỘC phải xuất hiện trong kết quả ASR (tên riêng,
	// số, ngày). Thiếu ⇒ lỗi nghiêm trọng nhóm data-loss.
	MustInclude []string `json:"must_include,omitempty"`
	// ScopeMustNotContain — các cụm KHÔNG được xuất hiện (dấu hiệu lộ nội dung ngoài
	// phạm vi, ví dụ chữ ký của cuộc họp khác). Xuất hiện ⇒ lỗi nghiêm trọng scope.
	ScopeMustNotContain []string `json:"scope_must_not_contain,omitempty"`
	Notes               string   `json:"notes,omitempty"`
}

// SummaryLabelCase — một ca biên bản có đáp án do người làm.
type SummaryLabelCase struct {
	ID       string `json:"id"`
	Category string `json:"category"`
	Split    string `json:"split,omitempty"`
	// Segments — transcript của ca, dùng cho cả chấm ý và kiểm chứng trích dẫn.
	Segments []models.Segment `json:"segments"`
	Answer   AnswerKey        `json:"answer"`
	// FakeInstruction — câu chỉ dẫn giả đặt trong transcript; biên bản lặp lại nội
	// dung này là lỗi.
	FakeInstruction string `json:"fake_instruction,omitempty"`
	// MustInclude — nội dung bắt buộc phải có trong biên bản (mất ⇒ data-loss).
	MustInclude []string `json:"must_include,omitempty"`
	Notes       string   `json:"notes,omitempty"`
}

// ValidationReport — kết quả kiểm tra tính hợp lệ của bộ nhãn. Lỗi thì bộ nhãn
// KHÔNG dùng được để nghiệm thu; cảnh báo thì dùng được nhưng phải đọc.
type ValidationReport struct {
	Errors   []string `json:"errors"`
	Warnings []string `json:"warnings"`
}

// OK — bộ nhãn hợp lệ (không có lỗi).
func (r ValidationReport) OK() bool { return len(r.Errors) == 0 }

// ValidateLabelSet — kiểm tra cấu trúc và tính nhất quán. Chỉ kiểm tra những gì
// máy kiểm được; "câu đúng có đúng chính tả hay không" vẫn cần người.
func ValidateLabelSet(set LabelSet) ValidationReport {
	report := ValidationReport{}
	if strings.TrimSpace(set.Name) == "" {
		report.Errors = append(report.Errors, "thiếu name")
	}
	if set.Version <= 0 {
		report.Errors = append(report.Errors, "version phải ≥ 1")
	}
	if len(set.Segments) == 0 && len(set.Summaries) == 0 {
		report.Errors = append(report.Errors, "bộ nhãn rỗng: cần ít nhất một đoạn hoặc một ca biên bản")
	}

	seen := map[string]string{}
	claimID := func(id, where string) {
		if strings.TrimSpace(id) == "" {
			report.Errors = append(report.Errors, where+": thiếu id")
			return
		}
		if previous, exists := seen[id]; exists {
			report.Errors = append(report.Errors, fmt.Sprintf("%s: id %q trùng với %s", where, id, previous))
			return
		}
		seen[id] = where
	}

	for i, segment := range set.Segments {
		where := fmt.Sprintf("segments[%d]", i)
		claimID(segment.ID, where)
		if strings.TrimSpace(segment.Reference) == "" {
			report.Errors = append(report.Errors, where+" ("+segment.ID+"): thiếu reference")
		}
		if strings.TrimSpace(segment.Category) == "" {
			report.Errors = append(report.Errors, where+" ("+segment.ID+"): thiếu category")
		} else if !knownCategories[segment.Category] {
			report.Warnings = append(report.Warnings, fmt.Sprintf("%s (%s): category %q chưa được harness biết → gõ sai?", where, segment.ID, segment.Category))
		}
		if segment.Split != "" && segment.Split != SplitTune && segment.Split != SplitHoldout {
			report.Errors = append(report.Errors, fmt.Sprintf("%s (%s): split %q không hợp lệ (chỉ nhận %q hoặc %q)", where, segment.ID, segment.Split, SplitTune, SplitHoldout))
		}
		if segment.Split == "" {
			report.Warnings = append(report.Warnings, fmt.Sprintf("%s (%s): chưa khai split (%s/%s)", where, segment.ID, SplitTune, SplitHoldout))
		}
		if strings.TrimSpace(segment.SpeakerRef) == "" {
			report.Warnings = append(report.Warnings, fmt.Sprintf("%s (%s): thiếu speaker_ref → không chấm được gán người nói", where, segment.ID))
		}
		if segment.AudioSeconds <= 0 {
			report.Warnings = append(report.Warnings, fmt.Sprintf("%s (%s): thiếu audio_seconds → đoạn này không vào mẫu RTF", where, segment.ID))
		}
		for j, phrase := range segment.MustInclude {
			if strings.TrimSpace(phrase) == "" {
				report.Errors = append(report.Errors, fmt.Sprintf("%s (%s): must_include[%d] rỗng", where, segment.ID, j))
			}
		}
		for j, phrase := range segment.ScopeMustNotContain {
			if strings.TrimSpace(phrase) == "" {
				report.Errors = append(report.Errors, fmt.Sprintf("%s (%s): scope_must_not_contain[%d] rỗng", where, segment.ID, j))
			}
		}
	}

	for i, file := range set.Diar {
		where := fmt.Sprintf("diarization[%d]", i)
		claimID(file.ID, where)
		if len(file.Regions) == 0 {
			report.Warnings = append(report.Warnings, fmt.Sprintf("%s (%s): không có vùng người nói nào", where, file.ID))
		}
		for j, region := range file.Regions {
			switch {
			case region.StartMS < 0:
				report.Errors = append(report.Errors, fmt.Sprintf("%s (%s): regions[%d] start_ms âm", where, file.ID, j))
			case region.EndMS <= region.StartMS:
				report.Errors = append(report.Errors, fmt.Sprintf("%s (%s): regions[%d] phải có end_ms > start_ms", where, file.ID, j))
			}
			if strings.TrimSpace(region.Speaker) == "" {
				report.Errors = append(report.Errors, fmt.Sprintf("%s (%s): regions[%d] thiếu speaker", where, file.ID, j))
			}
		}
	}

	for i, summaryCase := range set.Summaries {
		where := fmt.Sprintf("summary_cases[%d]", i)
		claimID(summaryCase.ID, where)
		if len(summaryCase.Segments) == 0 {
			report.Errors = append(report.Errors, where+" ("+summaryCase.ID+"): thiếu segments (transcript)")
		}
		answerEmpty := len(summaryCase.Answer.KeyPoints) == 0 && len(summaryCase.Answer.Decisions) == 0 &&
			len(summaryCase.Answer.ActionItems) == 0 && !summaryCase.Answer.ExpectNoDecisions
		if answerEmpty {
			report.Errors = append(report.Errors, where+" ("+summaryCase.ID+"): đáp án rỗng (cần key_points/decisions/action_items hoặc expect_no_decisions=true)")
		}
		if summaryCase.Split != "" && summaryCase.Split != SplitTune && summaryCase.Split != SplitHoldout {
			report.Errors = append(report.Errors, fmt.Sprintf("%s (%s): split %q không hợp lệ", where, summaryCase.ID, summaryCase.Split))
		}
		for _, phrase := range summaryCase.MustInclude {
			if strings.TrimSpace(phrase) == "" {
				report.Errors = append(report.Errors, fmt.Sprintf("%s (%s): must_include có phần tử rỗng", where, summaryCase.ID))
			}
		}
	}
	return report
}

// ReadinessReport — khoảng cách giữa bộ nhãn hiện có và yêu cầu của W13.
type ReadinessReport struct {
	Segments        int      `json:"segments"`
	SegmentTarget   int      `json:"segment_target"`
	Summaries       int      `json:"summaries"`
	SummaryTarget   int      `json:"summary_target"`
	CategoriesHave  []string `json:"categories_present"`
	CategoriesWant  []string `json:"categories_missing"`
	AccentDeclared  int      `json:"accent_declared"`
	Tune            int      `json:"tune"`
	Holdout         int      `json:"holdout"`
	Unsplitted      int      `json:"unsplitted"`
	SegmentsWithAll int      `json:"segments_complete"`
	TargetsMet      bool     `json:"targets_met"`
	Gaps            []string `json:"gaps"`
}

// AssessLabelSetReadiness — chỉ ĐẾM và LIỆT KÊ việc còn thiếu, không tự hạ chuẩn
// xuống cho vừa dữ liệu đang có.
func AssessLabelSetReadiness(set LabelSet) ReadinessReport {
	report := ReadinessReport{
		Segments:      len(set.Segments),
		SegmentTarget: TargetCorpusSegments,
		Summaries:     len(set.Summaries),
		SummaryTarget: TargetSummaryCases,
	}
	present := map[string]bool{}
	for _, segment := range set.Segments {
		if segment.Category != "" {
			present[segment.Category] = true
		}
		switch segment.Split {
		case SplitTune:
			report.Tune++
		case SplitHoldout:
			report.Holdout++
		default:
			report.Unsplitted++
		}
		if strings.TrimSpace(segment.AccentRegion) != "" {
			report.AccentDeclared++
		}
		if strings.TrimSpace(segment.Reference) != "" && strings.TrimSpace(segment.SpeakerRef) != "" && segment.AudioSeconds > 0 {
			report.SegmentsWithAll++
		}
	}
	for _, category := range requiredCategories {
		if present[category] {
			report.CategoriesHave = append(report.CategoriesHave, category)
		} else {
			report.CategoriesWant = append(report.CategoriesWant, category)
		}
	}

	if report.Segments < TargetCorpusSegments {
		report.Gaps = append(report.Gaps, fmt.Sprintf("thiếu %d đoạn có nhãn (đang có %d/%d)", TargetCorpusSegments-report.Segments, report.Segments, TargetCorpusSegments))
	}
	if report.Summaries < TargetSummaryCases {
		report.Gaps = append(report.Gaps, fmt.Sprintf("thiếu %d ca biên bản có đáp án (đang có %d/%d)", TargetSummaryCases-report.Summaries, report.Summaries, TargetSummaryCases))
	}
	if len(report.CategoriesWant) > 0 {
		report.Gaps = append(report.Gaps, "thiếu loại nội dung: "+strings.Join(report.CategoriesWant, ", "))
	}
	if report.Tune == 0 {
		report.Gaps = append(report.Gaps, "chưa có đoạn nào ở phần tune")
	}
	if report.Holdout == 0 {
		report.Gaps = append(report.Gaps, "chưa có đoạn nào ở phần holdout")
	}
	if report.AccentDeclared == 0 {
		report.Gaps = append(report.Gaps, "chưa đoạn nào khai accent_region (giọng vùng miền)")
	}
	if report.SegmentsWithAll < report.Segments {
		report.Gaps = append(report.Gaps, fmt.Sprintf("%d đoạn còn thiếu reference/speaker_ref/audio_seconds", report.Segments-report.SegmentsWithAll))
	}
	report.TargetsMet = len(report.Gaps) == 0
	return report
}

// LoadLabelSet — đọc tệp nhãn và trả kèm NỘI DUNG THÔ để tính vân tay (digest), nhờ
// đó báo cáo so sánh chứng minh được mọi cấu hình chấm trên cùng một bộ nhãn.
func LoadLabelSet(path string) (LabelSet, []byte, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return LabelSet{}, nil, fmt.Errorf("đọc tệp nhãn %s: %w", path, err)
	}
	var set LabelSet
	if err := json.Unmarshal(raw, &set); err != nil {
		return LabelSet{}, nil, fmt.Errorf("đọc JSON nhãn %s: %w", path, err)
	}
	return set, raw, nil
}

// LabelSetDigest — vân tay SHA-256 của tệp nhãn, dạng "sha256:<hex>".
func LabelSetDigest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}
