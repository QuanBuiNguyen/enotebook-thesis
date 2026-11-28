package benchmark

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"cohere-stt-backend/internal/models"
)

// W13 — báo cáo so sánh và CỔNG CHẶN. Mọi con số dưới đây được tính tay từ fixture
// trong `scripts/bench/` (fixture tự khai seed:true nên KHÔNG phải nghiệm thu).

func TestCompareRuns_SeedFixtureFailsGateAndTabulatesEveryConfig(t *testing.T) {
	labels, raw := loadLabelsFixture(t, "seed-labels.json")
	runs := loadRunsFixture(t, "seed-runs.json")
	if !runs.Seed {
		t.Fatal("fixture kết quả mẫu phải tự khai seed:true")
	}

	report := CompareRuns(ComparisonInput{Labels: labels, LabelsRaw: raw, Runs: runs})
	if len(report.Rows) != 3 {
		t.Fatalf("phải chấm đủ 3 cấu hình: %d", len(report.Rows))
	}

	// Cấu hình 1 — sạch: khớp hoàn toàn, DER 0, gán người nói 4/5 (Kế toán xuất hiện
	// với hai nhãn SPEAKER_01 và SPEAKER_02 nên không ánh xạ 1-1 được cả hai).
	clean := report.Rows[0]
	if clean.WER.Rate != 0 || clean.CER.Rate != 0 || clean.SegmentsScored != 5 {
		t.Fatalf("cấu hình sạch phải WER/CER = 0 trên 5 đoạn: %+v", clean)
	}
	if clean.SpeakerAccuracy != 0.8 {
		t.Fatalf("gán người nói 4/5 = 0.8: %v", clean.SpeakerAccuracy)
	}
	if clean.RTF != 0.1522 {
		t.Fatalf("RTF = 5.1 s xử lý / 33.5 s audio = 0.1522: %v", clean.RTF)
	}
	if clean.DER == nil || clean.DER.DER != 0 || clean.DER.Stats.RefSpeechMS != 29500 {
		t.Fatalf("DER phải bằng 0 trên 29500 ms tham chiếu: %+v", clean.DER)
	}
	if clean.CriticalCount != 0 || clean.Verdict != VerdictInconclusive {
		t.Fatalf("cấu hình sạch không có lỗi nghiêm trọng, nhưng dữ liệu mẫu nên chưa kết luận: %+v", clean)
	}

	// Cấu hình 2 — mất tên riêng (data-loss) và sai người nói ở tệp D-02:
	//   1 thay thế trên 58 từ → WER 0.0172
	//   sai người nói 4600 ms / 29500 ms → DER 0.1559
	quant := report.Rows[1]
	if quant.WER.Substitutions != 1 || quant.WER.Rate != 0.0172 {
		t.Fatalf("WER 1/58 = 0.0172: %+v", quant.WER)
	}
	if quant.DER == nil || quant.DER.DER != 0.1559 || quant.DER.Stats.SpeakerErrMS != 4600 {
		t.Fatalf("DER = 4600/29500 = 0.1559: %+v", quant.DER)
	}
	if quant.CriticalCount != 1 || quant.MustIncludeMissed != 1 {
		t.Fatalf("phải phát hiện mất nội dung bắt buộc: %+v", quant)
	}
	if !containsSubstring(quant.CriticalFailures, "[data_loss") {
		t.Fatalf("lỗi phải được phân loại data_loss: %v", quant.CriticalFailures)
	}
	if quant.Verdict != VerdictFail {
		t.Fatalf("có lỗi nghiêm trọng thì dòng đó phải là KHÔNG ĐẠT: %s", quant.Verdict)
	}

	// Cấu hình 3 — vượt phạm vi + mất ngày + một lỗi do người chạy khai:
	//   WER: 1 xoá (mất "hai") + 10 chèn (câu lẫn vào) = 11/58 = 0.1897
	//   DER: sai người nói 500 ms ở D-01 / 29500 ms = 0.0169
	contaminated := report.Rows[2]
	if contaminated.WER.Deletions != 1 || contaminated.WER.Insertions != 10 || contaminated.WER.Rate != 0.1897 {
		t.Fatalf("WER 11/58 = 0.1897 (1 xoá, 10 chèn): %+v", contaminated.WER)
	}
	if contaminated.DER == nil || contaminated.DER.DER != 0.0169 {
		t.Fatalf("DER = 500/29500 = 0.0169: %+v", contaminated.DER)
	}
	if contaminated.ScopeLeaks != 1 || contaminated.CriticalCount != 3 {
		t.Fatalf("phải có 1 vượt phạm vi và 3 lỗi nghiêm trọng: %+v", contaminated)
	}
	if !containsSubstring(contaminated.CriticalFailures, "[scope_leak") {
		t.Fatalf("phải phân loại scope_leak: %v", contaminated.CriticalFailures)
	}
	if !containsSubstring(contaminated.CriticalFailures, "W03-DATA-01") {
		t.Fatalf("lỗi do người chạy khai phải vào cùng danh sách: %v", contaminated.CriticalFailures)
	}
	// Lỗi chất lượng (bịa quyết định, chỉ dẫn giả, trích dẫn không căn cứ) được
	// LIỆT KÊ nhưng không tự động chặn.
	if contaminated.QualityCount == 0 {
		t.Fatalf("ca S-02 phải sinh lỗi chất lượng: %+v", contaminated)
	}
	if contaminated.FabricatedDecisions != 1 || contaminated.FollowedFakeCommand != 1 {
		t.Fatalf("phải phát hiện bịa quyết định và làm theo chỉ dẫn giả: %+v", contaminated)
	}

	// Cổng chặn: 1 (data-loss) + 3 (lỗi nghiêm trọng) = 4 → KHÔNG ĐẠT.
	if report.Gate.CriticalFailures != 4 {
		t.Fatalf("tổng lỗi nghiêm trọng phải là 4: %d", report.Gate.CriticalFailures)
	}
	if report.Gate.Verdict != VerdictFail {
		t.Fatalf("cổng chặn phải nói KHÔNG ĐẠT: %s", report.Gate.Verdict)
	}
	gateText := strings.Join(FormatGate(report.Gate), "\n")
	if !strings.Contains(gateText, VerdictFail) {
		t.Fatalf("dòng cổng chặn phải chứa %q: %s", VerdictFail, gateText)
	}
	if !strings.Contains(gateText, "DỮ LIỆU MẪU") && !strings.Contains(gateText, "seed:true") {
		t.Fatalf("phải nói rõ đây là dữ liệu mẫu: %s", gateText)
	}
	table := strings.Join(FormatComparisonTable(report), "\n")
	if !strings.Contains(table, "enotebook-asr") || !strings.Contains(table, "whisper-large") {
		t.Fatalf("bảng so sánh phải có mọi cấu hình: %s", table)
	}
}

func TestCompareRuns_CleanSeedRunsStayInconclusive(t *testing.T) {
	labels, raw := loadLabelsFixture(t, "seed-labels.json")
	runs := loadRunsFixture(t, "seed-runs-clean.json")
	report := CompareRuns(ComparisonInput{Labels: labels, LabelsRaw: raw, Runs: runs})
	if len(report.Rows) != 2 {
		t.Fatalf("phải chấm 2 cấu hình: %d", len(report.Rows))
	}
	// Cấu hình đổi prompt: 2 thay thế trên 58 từ → WER 0.0345; D-01 sai người nói
	// 300 ms / 29500 ms → DER 0.0102; không có lỗi nghiêm trọng nào.
	second := report.Rows[1]
	if second.WER.Substitutions != 2 || second.WER.Rate != 0.0345 {
		t.Fatalf("WER 2/58 = 0.0345: %+v", second.WER)
	}
	if second.DER == nil || second.DER.DER != 0.0102 {
		t.Fatalf("DER = 300/29500 = 0.0102: %+v", second.DER)
	}
	if report.Gate.CriticalFailures != 0 || report.Gate.Verdict != VerdictInconclusive {
		t.Fatalf("0 lỗi nghiêm trọng nhưng dữ liệu mẫu → chưa kết luận: %+v", report.Gate)
	}
}

func TestCompareRuns_RejectsRunsFromAnotherLabelSet(t *testing.T) {
	labels, raw := loadLabelsFixture(t, "seed-labels.json")
	runs := loadRunsFixture(t, "seed-runs-clean.json")
	runs.Runs = runs.Runs[:1]
	runs.Runs[0].LabelSetSHA256 = "sha256:0000000000000000000000000000000000000000000000000000000000000000"

	report := CompareRuns(ComparisonInput{Labels: labels, LabelsRaw: raw, Runs: runs})
	if len(report.Rows) != 0 {
		t.Fatalf("run chấm trên bộ nhãn khác phải bị bỏ qua, không được trộn vào bảng: %+v", report.Rows)
	}
	if len(report.Notices) != 1 || !strings.Contains(report.Notices[0], "BỎ QUA") {
		t.Fatalf("phải nêu lý do bỏ qua: %v", report.Notices)
	}
	if report.LabelsDigest != LabelSetDigest(raw) {
		t.Fatalf("vân tay bộ nhãn phải nằm trong báo cáo: %s", report.LabelsDigest)
	}
}

// realLabelSet — bộ nhãn KHÔNG khai seed và đủ mốc 30 đoạn / 20 ca để kiểm tra
// nhánh ĐẠT của cổng chặn.
func realLabelSet() LabelSet {
	set := LabelSet{Name: "corpus-that", Seed: false, Version: 1}
	for i := 0; i < TargetCorpusSegments; i++ {
		category := requiredCategories[i%len(requiredCategories)]
		split := SplitTune
		if i%2 == 1 {
			split = SplitHoldout
		}
		set.Segments = append(set.Segments, LabelSegment{
			ID:           fmt.Sprintf("R-%02d", i),
			Category:     category,
			Split:        split,
			Reference:    "câu số " + fmt.Sprint(i) + " nghe rõ",
			SpeakerRef:   []string{"Chủ trì", "Kế toán"}[i%2],
			AudioSeconds: 5,
			AccentRegion: []string{"Bắc", "Nam"}[i%2],
		})
	}
	for i := 0; i < TargetSummaryCases; i++ {
		set.Summaries = append(set.Summaries, SummaryLabelCase{
			ID:       fmt.Sprintf("RC-%02d", i),
			Category: "co-cau-tra-loi-that",
			Split:    SplitHoldout,
			Segments: []models.Segment{{Text: "Cuộc họp bàn nội dung cụ thể.", Start: 0, End: 5, Speaker: "Chủ trì"}},
			Answer:   AnswerKey{KeyPoints: []string{"nội dung cụ thể"}, ExpectNoDecisions: true},
		})
	}
	return set
}

func TestCompareRuns_RealLabelSetPassesGateOnlyWithoutCriticalFailures(t *testing.T) {
	labels := realLabelSet()
	raw, err := json.Marshal(labels)
	if err != nil {
		t.Fatal(err)
	}
	if report := ValidateLabelSet(labels); !report.OK() {
		t.Fatalf("bộ nhãn dựng cho test phải hợp lệ: %v", report.Errors)
	}
	readiness := AssessLabelSetReadiness(labels)
	if !readiness.TargetsMet {
		t.Fatalf("bộ nhãn dựng cho test phải đạt mốc W13: %v", readiness.Gaps)
	}

	run := ModelRun{Model: "enotebook-asr", Variant: "v1", LabelSetName: labels.Name}
	for i := 0; i < TargetCorpusSegments; i++ {
		run.Segments = append(run.Segments, SegmentPrediction{
			ID:             fmt.Sprintf("R-%02d", i),
			Hypothesis:     "câu số " + fmt.Sprint(i) + " nghe rõ",
			SpeakerHyp:     []string{"SPEAKER_00", "SPEAKER_01"}[i%2],
			ProcessSeconds: 1,
		})
	}
	for i := 0; i < TargetSummaryCases; i++ {
		run.SummaryOutput = append(run.SummaryOutput, SummaryPrediction{
			ID:        fmt.Sprintf("RC-%02d", i),
			RawOutput: json.RawMessage(`{"overview":"Cuộc họp bàn nội dung cụ thể.","key_points":["Nội dung cụ thể."],"decisions":[],"action_items":[]}`),
		})
	}

	passing := CompareRuns(ComparisonInput{
		Labels: labels, LabelsRaw: raw,
		Runs: RunsFile{Name: "thật", Seed: false, Runs: []ModelRun{run}},
	})
	if passing.Gate.CriticalFailures != 0 || passing.Gate.Verdict != VerdictPass {
		t.Fatalf("không có lỗi nghiêm trọng + đủ mốc → ĐẠT: %+v", passing.Gate)
	}
	if passing.Rows[0].WER.Rate != 0 || passing.Rows[0].SpeakerAccuracy != 1 {
		t.Fatalf("dự đoán khớp hoàn toàn: %+v", passing.Rows[0])
	}

	// Thêm một lỗi nghiêm trọng do người chạy khai → cổng chặn phải nói KHÔNG ĐẠT,
	// dù mọi chỉ số chất lượng khác đều đẹp.
	withCritical := run
	withCritical.CriticalFailures = []CriticalFailure{{
		Class:  CriticalScopeLeak,
		CaseID: "SEC-01",
		Detail: "bulk-delete xóa cuộc họp ngoài phạm vi",
	}}
	failing := CompareRuns(ComparisonInput{
		Labels: labels, LabelsRaw: raw,
		Runs: RunsFile{Name: "thật", Seed: false, Runs: []ModelRun{withCritical}},
	})
	if failing.Gate.CriticalFailures != 1 || failing.Gate.Verdict != VerdictFail {
		t.Fatalf("1 lỗi nghiêm trọng → KHÔNG ĐẠT: %+v", failing.Gate)
	}
	if strings.Contains(strings.Join(FormatComparisonTable(failing), "\n"), "0.0000 | ĐẠT") {
		t.Fatal("bảng không được tự khoe ĐẠT khi cổng chặn đã trượt")
	}

	// Lớp lạ phải được coi là nghiêm trọng (fail-safe), không được lặng lẽ bỏ qua.
	unknownClass := run
	unknownClass.CriticalFailures = []CriticalFailure{{Class: "chua-phan-loai", Detail: "lỗi lạ"}}
	guarded := CompareRuns(ComparisonInput{
		Labels: labels, LabelsRaw: raw,
		Runs: RunsFile{Name: "thật", Seed: false, Runs: []ModelRun{unknownClass}},
	})
	if guarded.Gate.Verdict != VerdictFail {
		t.Fatalf("lớp lỗi chưa phân loại phải bị coi là nghiêm trọng: %+v", guarded.Gate)
	}
	if !strings.Contains(strings.Join(guarded.Rows[0].CriticalFailures, " "), "chưa phân loại") {
		t.Fatalf("phải ghi rõ là lớp chưa phân loại: %v", guarded.Rows[0].CriticalFailures)
	}
}
