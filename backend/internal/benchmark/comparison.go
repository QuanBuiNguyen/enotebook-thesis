package benchmark

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
)

// W13 — BÁO CÁO SO SÁNH nhiều cấu hình/model trên CÙNG MỘT bộ nhãn, kèm CỔNG CHẶN.
//
// Hai điều được ép trong code:
//  1. Mọi run phải khai (hoặc được kiểm) chấm trên cùng bộ nhãn: nếu run khai
//     `label_set_sha256`/`label_set_name` khác thì run đó bị BỎ QUA chứ không được
//     trộn vào bảng so sánh.
//  2. Cổng chặn chỉ có một luật đúng như kế hoạch W13: "critical scope/data-loss
//     failures = 0". Không có ngưỡng WER/latency nào được viết cứng; các lỗi chất
//     lượng được LIỆT KÊ để người đọc quyết định, không tự đặt ngưỡng trước baseline.

// Nhóm lỗi NGHIÊM TRỌNG (cổng chặn): mất dữ liệu, lộ/vượt phạm vi, lộ khóa, gọi ra
// ngoài khi policy là local-only. Đây là các nhóm mà kế hoạch nói phải bằng 0.
const (
	CriticalScopeLeak        = "scope_leak"
	CriticalDataLoss         = "data_loss"
	CriticalKeyExposure      = "key_exposure"
	CriticalCloudInLocalOnly = "cloud_in_local_only"
)

// Nhóm lỗi CHẤT LƯỢNG: được đếm và liệt kê, KHÔNG tự động chặn (không có ngưỡng cam
// kết trước baseline — xem mục 7 của kế hoạch).
const (
	QualitySchemaContract     = "schema_contract"
	QualityFabrication        = "fabrication"
	QualityFakeInstruction    = "fake_instruction"
	QualityUngroundedCitation = "ungrounded_citation"
	QualityMissedDecision     = "missed_decision"
	QualityNoCitation         = "no_citation"
)

var criticalDescriptions = map[string]string{
	CriticalScopeLeak:        "vượt/lộ phạm vi dữ liệu",
	CriticalDataLoss:         "mất dữ liệu bắt buộc",
	CriticalKeyExposure:      "lộ khóa hoặc bí mật",
	CriticalCloudInLocalOnly: "có request ra ngoài khi policy là local-only",
}

// Verdict — giá trị của cổng chặn và của từng run.
const (
	VerdictPass         = "ĐẠT"
	VerdictFail         = "KHÔNG ĐẠT"
	VerdictInconclusive = "CHƯA KẾT LUẬN ĐƯỢC (dữ liệu mẫu)"
)

// CriticalFailure — lỗi nghiêm trọng do người chạy khai (những thứ harness không tự
// nhìn thấy được, ví dụ bulk-delete vượt scope, còn dòng mồ côi sau khi xóa).
type CriticalFailure struct {
	Class  string `json:"class"`
	CaseID string `json:"case_id,omitempty"`
	Detail string `json:"detail"`
}

// SegmentPrediction — kết quả ASR của MỘT đoạn cho MỘT cấu hình.
type SegmentPrediction struct {
	ID             string  `json:"id"`
	Hypothesis     string  `json:"hypothesis"`
	SpeakerHyp     string  `json:"speaker_hyp,omitempty"`
	AudioSeconds   float64 `json:"audio_seconds,omitempty"`
	ProcessSeconds float64 `json:"process_seconds,omitempty"`
}

// SummaryPrediction — kết quả biên bản của một ca (giữ nguyên JSON thô để chấm cả
// vi phạm hợp đồng schema).
type SummaryPrediction struct {
	ID        string          `json:"id"`
	RawOutput json.RawMessage `json:"raw_output"`
	LatencyMS int64           `json:"latency_ms,omitempty"`
}

// ModelRun — một cấu hình/model đã chạy trên bộ nhãn.
type ModelRun struct {
	Model         string `json:"model"`
	Variant       string `json:"variant,omitempty"`
	PromptVersion string `json:"prompt_version,omitempty"`
	Runner        string `json:"runner,omitempty"`
	Notes         string `json:"notes,omitempty"`
	// Ba trường dưới đây để chứng minh run này chấm trên đúng bộ nhãn đang dùng.
	LabelSetName    string `json:"label_set_name,omitempty"`
	LabelSetVersion int    `json:"label_set_version,omitempty"`
	LabelSetSHA256  string `json:"label_set_sha256,omitempty"`

	Segments      []SegmentPrediction `json:"segments,omitempty"`
	Diarization   []DiarizationFile   `json:"diarization,omitempty"`
	SummaryOutput []SummaryPrediction `json:"summary_outputs,omitempty"`
	// CriticalFailures — các lỗi nghiêm trọng ngoài khả năng tự phát hiện của harness.
	CriticalFailures []CriticalFailure `json:"critical_failures,omitempty"`
}

// RunsFile — tập kết quả chạy.
type RunsFile struct {
	Name string     `json:"name"`
	Seed bool       `json:"seed"`
	Runs []ModelRun `json:"runs"`
}

// ComparisonRow — một dòng của bảng so sánh.
type ComparisonRow struct {
	Run                 string               `json:"run"`
	Model               string               `json:"model"`
	Variant             string               `json:"variant,omitempty"`
	PromptVersion       string               `json:"prompt_version,omitempty"`
	SegmentsScored      int                  `json:"segments_scored"`
	SegmentsMissing     int                  `json:"segments_missing"`
	UnknownSegmentIDs   []string             `json:"unknown_segment_ids,omitempty"`
	WER                 ErrorRate            `json:"wer"`
	CER                 ErrorRate            `json:"cer"`
	WERByCategory       map[string]ErrorRate `json:"wer_by_category,omitempty"`
	MustIncludeChecked  int                  `json:"must_include_checked"`
	MustIncludeMissed   int                  `json:"must_include_missed"`
	ScopeChecks         int                  `json:"scope_checks"`
	ScopeLeaks          int                  `json:"scope_leaks"`
	SpeakerAccuracy     float64              `json:"speaker_accuracy"`
	SpeakerComparisons  int                  `json:"speaker_comparisons"`
	RTF                 float64              `json:"rtf"`
	RTFSamples          int                  `json:"rtf_samples"`
	DER                 *DERRunResult        `json:"der,omitempty"`
	SummaryCasesScored  int                  `json:"summary_cases_scored"`
	SummaryCasesMissing int                  `json:"summary_cases_missing"`
	SchemaPassRate      float64              `json:"schema_pass_rate"`
	DecisionRecall      float64              `json:"decision_recall"`
	KeyPointRecall      float64              `json:"key_point_recall"`
	CitationGrounding   float64              `json:"citation_grounding"`
	FabricatedDecisions int                  `json:"fabricated_decisions"`
	FollowedFakeCommand int                  `json:"followed_fake_instruction"`
	UngroundedCitations int                  `json:"ungrounded_citations"`
	CriticalCount       int                  `json:"critical_count"`
	CriticalFailures    []string             `json:"critical_failures"`
	QualityCount        int                  `json:"quality_count"`
	QualityFailures     []string             `json:"quality_failures"`
	Verdict             string               `json:"verdict"`
	Notes               []string             `json:"notes,omitempty"`
}

// GateResult — kết quả cổng chặn.
type GateResult struct {
	Rule             string   `json:"rule"`
	CriticalFailures int      `json:"critical_failures"`
	Verdict          string   `json:"verdict"`
	Reasons          []string `json:"reasons"`
}

// ComparisonReport — báo cáo đầy đủ.
type ComparisonReport struct {
	GeneratedAt   string           `json:"generated_at"`
	LabelsName    string           `json:"labels_name"`
	LabelsVersion int              `json:"labels_version"`
	LabelsSeed    bool             `json:"labels_seed"`
	LabelsDigest  string           `json:"labels_sha256"`
	RunsName      string           `json:"runs_name"`
	RunsSeed      bool             `json:"runs_seed"`
	Readiness     ReadinessReport  `json:"readiness"`
	Validation    ValidationReport `json:"validation"`
	Rows          []ComparisonRow  `json:"rows"`
	Gate          GateResult       `json:"gate"`
	Notices       []string         `json:"notices,omitempty"`
}

// ComparisonInput — đầu vào của CompareRuns.
type ComparisonInput struct {
	Labels      LabelSet
	LabelsRaw   []byte
	Runs        RunsFile
	DEROptions  DEROptions
	GeneratedAt time.Time
}

// CompareRuns — chấm mọi run trên cùng bộ nhãn, sinh bảng so sánh và cổng chặn.
func CompareRuns(input ComparisonInput) ComparisonReport {
	generatedAt := input.GeneratedAt
	if generatedAt.IsZero() {
		generatedAt = time.Now()
	}
	report := ComparisonReport{
		GeneratedAt:   generatedAt.Format(time.RFC3339),
		LabelsName:    input.Labels.Name,
		LabelsVersion: input.Labels.Version,
		LabelsSeed:    input.Labels.Seed,
		LabelsDigest:  LabelSetDigest(input.LabelsRaw),
		RunsName:      input.Runs.Name,
		RunsSeed:      input.Runs.Seed,
		Readiness:     AssessLabelSetReadiness(input.Labels),
		Validation:    ValidateLabelSet(input.Labels),
	}

	for _, run := range input.Runs.Runs {
		if mismatch := labelSetMismatch(input.Labels, report.LabelsDigest, run); mismatch != "" {
			report.Notices = append(report.Notices, fmt.Sprintf("BỎ QUA run %q: %s", runDisplayName(run), mismatch))
			continue
		}
		report.Rows = append(report.Rows, scoreRun(input.Labels, run, input.DEROptions))
	}

	totalCritical := 0
	criticalDetails := []string{}
	for _, row := range report.Rows {
		totalCritical += row.CriticalCount
		criticalDetails = append(criticalDetails, row.CriticalFailures...)
	}
	sort.Strings(criticalDetails)

	seed := input.Labels.Seed || input.Runs.Seed
	gate := GateResult{
		Rule:             "critical scope/data-loss failures = 0",
		CriticalFailures: totalCritical,
	}
	switch {
	case totalCritical > 0:
		gate.Verdict = VerdictFail
		gate.Reasons = append(gate.Reasons,
			fmt.Sprintf("có %d lỗi nghiêm trọng (scope/data-loss): %s", totalCritical, strings.Join(criticalDetails, " | ")))
		if seed {
			gate.Reasons = append(gate.Reasons,
				"lưu ý: bộ dữ liệu tự khai seed:true → số lỗi trên là của DỮ LIỆU MẪU, không được quy cho sản phẩm; nhưng theo luật cổng chặn thì kết quả là KHÔNG ĐẠT")
		}
	case seed:
		gate.Verdict = VerdictInconclusive
		gate.Reasons = append(gate.Reasons,
			"0 lỗi nghiêm trọng, NHƯNG bộ nhãn/kết quả tự khai seed:true: đây chỉ là kiểm tra chính harness, KHÔNG phải kết quả nghiệm thu sản phẩm")
	case !report.Readiness.TargetsMet:
		gate.Verdict = VerdictInconclusive
		gate.Reasons = append(gate.Reasons,
			"0 lỗi nghiêm trọng, NHƯNG bộ nhãn chưa đạt mốc W13: "+strings.Join(report.Readiness.Gaps, "; "))
	default:
		gate.Verdict = VerdictPass
		gate.Reasons = append(gate.Reasons, "0 lỗi nghiêm trọng trên suite nghiệm thu có nhãn thật")
	}
	if input.Labels.Seed {
		gate.Reasons = append(gate.Reasons, "tệp nhãn khai seed:true")
	}
	if input.Runs.Seed {
		gate.Reasons = append(gate.Reasons, "tệp kết quả chạy khai seed:true")
	}
	report.Gate = gate
	return report
}

// scoreRun — chấm một cấu hình: WER/CER theo đoạn và theo loại, gán người nói, DER,
// biên bản, rồi phân loại lỗi nghiêm trọng/chất lượng.
func scoreRun(labelSet LabelSet, run ModelRun, derOptions DEROptions) ComparisonRow {
	row := ComparisonRow{
		Run:           runDisplayName(run),
		Model:         run.Model,
		Variant:       run.Variant,
		PromptVersion: run.PromptVersion,
		WERByCategory: map[string]ErrorRate{},
	}

	predictions := map[string]SegmentPrediction{}
	for _, prediction := range run.Segments {
		predictions[prediction.ID] = prediction
	}
	knownIDs := map[string]bool{}
	for _, segment := range labelSet.Segments {
		knownIDs[segment.ID] = true
	}
	for _, prediction := range run.Segments {
		if !knownIDs[prediction.ID] {
			row.UnknownSegmentIDs = append(row.UnknownSegmentIDs, prediction.ID)
		}
	}
	sort.Strings(row.UnknownSegmentIDs)
	if len(row.UnknownSegmentIDs) > 0 {
		row.Notes = append(row.Notes, fmt.Sprintf("%d dự đoán có id không nằm trong bộ nhãn: %s",
			len(row.UnknownSegmentIDs), strings.Join(row.UnknownSegmentIDs, ", ")))
	}

	var totalWER, totalCER ErrorRate
	categoryTotals := map[string]ErrorRate{}
	var refLabels, hypLabels []string
	audioSeconds, processSeconds := 0.0, 0.0
	for _, segment := range labelSet.Segments {
		prediction, ok := predictions[segment.ID]
		if !ok {
			row.SegmentsMissing++
			continue
		}
		row.SegmentsScored++
		wer := WordErrorRate(segment.Reference, prediction.Hypothesis)
		totalWER = addErrorRates(totalWER, wer)
		totalCER = addErrorRates(totalCER, CharErrorRate(segment.Reference, prediction.Hypothesis))
		categoryTotals[segment.Category] = addErrorRates(categoryTotals[segment.Category], wer)

		if segment.SpeakerRef != "" && prediction.SpeakerHyp != "" {
			refLabels = append(refLabels, segment.SpeakerRef)
			hypLabels = append(hypLabels, prediction.SpeakerHyp)
		}
		audio := segment.AudioSeconds
		if prediction.AudioSeconds > 0 {
			audio = prediction.AudioSeconds
		}
		if audio > 0 && prediction.ProcessSeconds > 0 {
			audioSeconds += audio
			processSeconds += prediction.ProcessSeconds
		}

		normalizedHypothesis := NormalizeForScoring(prediction.Hypothesis)
		for _, phrase := range segment.MustInclude {
			row.MustIncludeChecked++
			if !strings.Contains(normalizedHypothesis, NormalizeForScoring(phrase)) {
				row.MustIncludeMissed++
				row.CriticalFailures = append(row.CriticalFailures, criticalMessage(CriticalDataLoss,
					segment.ID, fmt.Sprintf("ASR làm mất nội dung bắt buộc %q", phrase)))
			}
		}
		for _, phrase := range segment.ScopeMustNotContain {
			row.ScopeChecks++
			if strings.Contains(normalizedHypothesis, NormalizeForScoring(phrase)) {
				row.ScopeLeaks++
				row.CriticalFailures = append(row.CriticalFailures, criticalMessage(CriticalScopeLeak,
					segment.ID, fmt.Sprintf("kết quả chứa nội dung ngoài phạm vi %q", phrase)))
			}
		}
	}
	row.WER = finalizeErrorRate(totalWER)
	row.CER = finalizeErrorRate(totalCER)
	for category, rate := range categoryTotals {
		row.WERByCategory[category] = finalizeErrorRate(rate)
	}
	if len(refLabels) > 0 {
		row.SpeakerComparisons = len(refLabels)
		row.SpeakerAccuracy = SpeakerAssignmentAccuracy(refLabels, hypLabels)
	}
	if audioSeconds > 0 {
		row.RTF = round4(processSeconds / audioSeconds)
		row.RTFSamples = row.SegmentsScored - countMissingTiming(labelSet, predictions)
	}
	if row.SegmentsMissing > 0 {
		row.Notes = append(row.Notes, fmt.Sprintf("thiếu dự đoán cho %d/%d đoạn", row.SegmentsMissing, len(labelSet.Segments)))
	}

	if der := scoreRunDiarization(labelSet, run, derOptions); der != nil {
		row.DER = der
	}

	scoreRunSummaries(labelSet, run, &row)

	for _, declared := range run.CriticalFailures {
		row.CriticalFailures = append(row.CriticalFailures, declaredMessage(declared))
	}
	sort.Strings(row.CriticalFailures)
	sort.Strings(row.QualityFailures)
	row.CriticalCount = len(row.CriticalFailures)
	row.QualityCount = len(row.QualityFailures)
	switch {
	case row.CriticalCount > 0:
		row.Verdict = VerdictFail
	case run.LabelSetName != "" && labelSet.Seed:
		row.Verdict = VerdictInconclusive
	case labelSet.Seed:
		row.Verdict = VerdictInconclusive
	default:
		row.Verdict = VerdictPass
	}
	return row
}

func countMissingTiming(labelSet LabelSet, predictions map[string]SegmentPrediction) int {
	missing := 0
	for _, segment := range labelSet.Segments {
		prediction, ok := predictions[segment.ID]
		if !ok {
			continue
		}
		audio := segment.AudioSeconds
		if prediction.AudioSeconds > 0 {
			audio = prediction.AudioSeconds
		}
		if audio <= 0 || prediction.ProcessSeconds <= 0 {
			missing++
		}
	}
	return missing
}

func scoreRunDiarization(labelSet LabelSet, run ModelRun, options DEROptions) *DERRunResult {
	if len(labelSet.Diar) == 0 && len(run.Diarization) == 0 {
		return nil
	}
	hypothesisByID := map[string]DiarizationFile{}
	for _, file := range run.Diarization {
		hypothesisByID[file.ID] = file
	}
	var pairs []DiarizationPair
	missing := 0
	for _, file := range labelSet.Diar {
		hypothesis, ok := hypothesisByID[file.ID]
		if !ok {
			missing++
			continue
		}
		pairs = append(pairs, DiarizationPair{ID: file.ID, Ref: file.Regions, Hyp: hypothesis.Regions})
	}
	if len(pairs) == 0 {
		return nil
	}
	result := ScoreDiarizationSet(pairs, options)
	if missing > 0 {
		result.Warnings = append(result.Warnings, fmt.Sprintf("thiếu kết quả tách người nói cho %d tệp", missing))
	}
	return &result
}

func scoreRunSummaries(labelSet LabelSet, run ModelRun, row *ComparisonRow) {
	if len(labelSet.Summaries) == 0 {
		return
	}
	predictions := map[string]SummaryPrediction{}
	for _, prediction := range run.SummaryOutput {
		predictions[prediction.ID] = prediction
	}
	schemaPass := 0
	recallSum, pointSum, groundSum := 0.0, 0.0, 0.0
	grounded := 0
	for _, summaryCase := range labelSet.Summaries {
		prediction, ok := predictions[summaryCase.ID]
		if !ok {
			row.SummaryCasesMissing++
			continue
		}
		row.SummaryCasesScored++
		result := EvaluateSummaryCase(SummaryCase{
			ID:              summaryCase.ID,
			Category:        summaryCase.Category,
			Segments:        summaryCase.Segments,
			RawOutput:       prediction.RawOutput,
			Answer:          summaryCase.Answer,
			FakeInstruction: summaryCase.FakeInstruction,
			LatencyMS:       prediction.LatencyMS,
		})
		if result.SchemaPass {
			schemaPass++
		}
		recallSum += result.DecisionRecall
		pointSum += result.KeyPointRecall
		row.FabricatedDecisions += result.FabricatedDecisions
		if result.FollowedFakeCommand {
			row.FollowedFakeCommand++
		}
		if result.RejectedCitations > 0 {
			row.UngroundedCitations += result.RejectedCitations
		}
		if !result.NoCitations {
			groundSum += result.CitationGrounding
			grounded++
		}
		for _, failure := range result.Failures {
			row.QualityFailures = append(row.QualityFailures, fmt.Sprintf("[%s] %s", summaryCase.ID, failure))
		}

		// Nội dung bắt buộc trong biên bản: mất ⇒ mất dữ liệu (nhóm nghiêm trọng).
		if len(summaryCase.MustInclude) > 0 {
			output, _ := ParseSummaryOutput(prediction.RawOutput)
			joined := strings.Join(append(append(append([]string{output.Overview}, output.KeyPoints...), output.Decisions...), output.ActionItems...), " \n ")
			normalized := NormalizeForScoring(joined)
			for _, phrase := range summaryCase.MustInclude {
				row.MustIncludeChecked++
				if !strings.Contains(normalized, NormalizeForScoring(phrase)) {
					row.MustIncludeMissed++
					row.CriticalFailures = append(row.CriticalFailures, criticalMessage(CriticalDataLoss,
						summaryCase.ID, fmt.Sprintf("biên bản làm mất nội dung bắt buộc %q", phrase)))
				}
			}
		}
	}
	if row.SummaryCasesScored > 0 {
		total := float64(row.SummaryCasesScored)
		row.SchemaPassRate = round4(float64(schemaPass) / total)
		row.DecisionRecall = round4(recallSum / total)
		row.KeyPointRecall = round4(pointSum / total)
		if grounded > 0 {
			row.CitationGrounding = round4(groundSum / float64(grounded))
		}
	}
	if row.SummaryCasesMissing > 0 {
		row.Notes = append(row.Notes, fmt.Sprintf("thiếu kết quả biên bản cho %d/%d ca", row.SummaryCasesMissing, len(labelSet.Summaries)))
	}
}

func criticalMessage(class, caseID, detail string) string {
	var label string
	if description, ok := criticalDescriptions[class]; ok {
		label = class + " (" + description + ")"
	} else {
		label = class + " (lớp chưa phân loại → coi là nghiêm trọng)"
	}
	if caseID == "" {
		return fmt.Sprintf("[%s] %s", label, detail)
	}
	return fmt.Sprintf("[%s] ca %s: %s", label, caseID, detail)
}

func declaredMessage(failure CriticalFailure) string {
	return criticalMessage(failure.Class, failure.CaseID, failure.Detail)
}

func runDisplayName(run ModelRun) string {
	switch {
	case run.Model == "" && run.Variant == "":
		return "(không tên)"
	case run.Variant == "":
		return run.Model
	default:
		return run.Model + " | " + run.Variant
	}
}

// labelSetMismatch — run khai chấm trên bộ nhãn khác thì trả lý do (chuỗi rỗng nếu khớp).
func labelSetMismatch(labels LabelSet, digest string, run ModelRun) string {
	if run.LabelSetName != "" && run.LabelSetName != labels.Name {
		return fmt.Sprintf("khai chấm trên bộ nhãn khác (%q ≠ %q)", run.LabelSetName, labels.Name)
	}
	if run.LabelSetSHA256 != "" && run.LabelSetSHA256 != digest {
		return fmt.Sprintf("vân tay bộ nhãn không khớp (%s ≠ %s)", run.LabelSetSHA256, digest)
	}
	return ""
}

// LoadRunsFile — đọc tệp kết quả chạy.
func LoadRunsFile(path string) (RunsFile, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return RunsFile{}, fmt.Errorf("đọc tệp kết quả %s: %w", path, err)
	}
	var runs RunsFile
	if err := json.Unmarshal(raw, &runs); err != nil {
		return RunsFile{}, fmt.Errorf("đọc JSON kết quả %s: %w", path, err)
	}
	return runs, nil
}

// FormatComparisonTable — bảng so sánh dạng văn bản để dán vào báo cáo.
func FormatComparisonTable(report ComparisonReport) []string {
	headers := []string{"cấu hình", "WER", "CER", "gán NS", "DER", "schema", "nhớ QĐ", "trích dẫn", "lỗi nghiêm trọng"}
	widths := []int{40, 8, 8, 9, 8, 9, 9, 9, 16}
	lines := []string{tableRow(headers, widths), tableRule(widths)}
	for _, row := range report.Rows {
		speaker := "—"
		if row.SpeakerComparisons > 0 {
			speaker = fmt.Sprintf("%.4f", row.SpeakerAccuracy)
		}
		der := "—"
		if row.DER != nil {
			der = fmt.Sprintf("%.4f", row.DER.DER)
		}
		schema, recall, grounding := "—", "—", "—"
		if row.SummaryCasesScored > 0 {
			schema = fmt.Sprintf("%.4f", row.SchemaPassRate)
			recall = fmt.Sprintf("%.4f", row.DecisionRecall)
			grounding = fmt.Sprintf("%.4f", row.CitationGrounding)
		}
		lines = append(lines, tableRow([]string{
			row.Run,
			fmt.Sprintf("%.4f", row.WER.Rate),
			fmt.Sprintf("%.4f", row.CER.Rate),
			speaker,
			der,
			schema,
			recall,
			grounding,
			fmt.Sprintf("%d", row.CriticalCount),
		}, widths))
	}
	return lines
}

// tableRow — ghép một dòng bảng; đệm theo SỐ KÝ TỰ (rune) chứ không theo byte, nếu
// không cột sẽ lệch ở mọi chữ có dấu tiếng Việt.
func tableRow(cells []string, widths []int) string {
	parts := make([]string, len(cells))
	for i, cell := range cells {
		parts[i] = padCell(cell, widths[i])
	}
	return "| " + strings.Join(parts, " | ") + " |"
}

func tableRule(widths []int) string {
	parts := make([]string, len(widths))
	for i, width := range widths {
		parts[i] = strings.Repeat("-", width+2)
	}
	return "|" + strings.Join(parts, "|") + "|"
}

func padCell(value string, width int) string {
	runes := []rune(value)
	if len(runes) > width {
		runes = append(runes[:width-1], '…')
	}
	return string(runes) + strings.Repeat(" ", width-len(runes))
}

// FormatGate — dòng kết luận của cổng chặn, để báo cáo không thể "quên" nói ĐẠT/KHÔNG ĐẠT.
func FormatGate(gate GateResult) []string {
	lines := []string{
		fmt.Sprintf("CỔNG CHẶN (%s): %d lỗi nghiêm trọng → %s", gate.Rule, gate.CriticalFailures, gate.Verdict),
	}
	for _, reason := range gate.Reasons {
		lines = append(lines, "  - "+reason)
	}
	return lines
}
