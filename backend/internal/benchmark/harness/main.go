// Command w13harness — chạy bộ khung corpus có nhãn của W13: kiểm tra tính hợp lệ
// của bộ nhãn, đo mức sẵn sàng (30 đoạn / 20 ca) và sinh bảng so sánh nhiều cấu hình
// kèm CỔNG CHẶN "critical scope/data-loss failures = 0".
//
// Lệnh chạy (từ thư mục backend):
//
//	go run ./internal/benchmark/harness -labels ../scripts/bench/seed-labels.json -runs ../scripts/bench/seed-runs.json
//	go run ./internal/benchmark/harness -labels <tệp nhãn thật> -validate-only
//	go run ./internal/benchmark/harness -labels <thật> -runs <thật> -out ../artifacts/w13-report.json -require-real
//
// Vì sao nằm trong `internal/benchmark/harness` mà không phải `backend/cmd/benchmark`:
// lượt này chỉ được phép sửa `backend/internal/benchmark/**`, `scripts/**`, `docs/**`;
// `backend/cmd/**` không thuộc phạm vi. Nối thêm vào CLI sẵn có (`cmd/benchmark`) là
// việc của người giữ phạm vi đó, không tự ý sửa.
//
// Mã thoát:
//
//	0 — chạy xong, không xét cổng chặn
//	1 — lỗi đọc/parse đầu vào
//	2 — cổng chặn KHÔNG ĐẠT (có lỗi nghiêm trọng) và bộ dữ liệu KHÔNG phải seed
//	3 — dùng -require-real nhưng đầu vào còn khai seed:true
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"cohere-stt-backend/internal/benchmark"
)

func main() {
	labelsPath := flag.String("labels", "", "tệp JSON bộ nhãn (bắt buộc)")
	runsPath := flag.String("runs", "", "tệp JSON kết quả nhiều cấu hình (bắt buộc trừ khi -validate-only)")
	outPath := flag.String("out", "", "ghi báo cáo JSON ra tệp này")
	validateOnly := flag.Bool("validate-only", false, "chỉ kiểm tra tính hợp lệ của tệp nhãn rồi thoát (không cần -runs)")
	requireReal := flag.Bool("require-real", false, "thoát mã 3 nếu bộ nhãn hoặc kết quả còn khai seed:true (dùng cho nghiệm thu thật)")
	derFrame := flag.Int64("der-frame-ms", benchmark.DefaultDERFrameMS, "bước lưới khi chấm DER (ms)")
	derCollar := flag.Int64("der-collar-ms", benchmark.DefaultDERCollarMS, "vùng biên được miễn khi chấm DER (ms)")
	derIgnoreOverlap := flag.Bool("der-ignore-overlap", false, "bỏ khỏi phép chấm các khung có nhiều người nói tham chiếu")
	flag.Parse()

	if *labelsPath == "" {
		fail(1, fmt.Errorf("-labels là bắt buộc"))
	}

	labelSet, raw, err := benchmark.LoadLabelSet(*labelsPath)
	if err != nil {
		fail(1, err)
	}
	digest := benchmark.LabelSetDigest(raw)

	fmt.Printf("== Bộ nhãn: %s (version %d)%s\n", labelSet.Name, labelSet.Version, seedTag(labelSet.Seed))
	fmt.Printf("   tệp: %s\n", *labelsPath)
	fmt.Printf("   vân tay: %s\n", digest)
	if strings.TrimSpace(labelSet.Guideline) != "" {
		fmt.Printf("   hướng dẫn kèm theo: %s\n", labelSet.Guideline)
	}

	validation := benchmark.ValidateLabelSet(labelSet)
	fmt.Printf("== Kiểm tra hợp lệ: %d lỗi, %d cảnh báo\n", len(validation.Errors), len(validation.Warnings))
	for _, problem := range validation.Errors {
		fmt.Printf("   LỖI: %s\n", problem)
	}
	for _, warning := range validation.Warnings {
		fmt.Printf("   cảnh báo: %s\n", warning)
	}
	if !validation.OK() {
		fmt.Println("\nKẾT LUẬN: bộ nhãn CHƯA dùng được để nghiệm thu (còn lỗi ở trên).")
		os.Exit(1)
	}

	readiness := benchmark.AssessLabelSetReadiness(labelSet)
	fmt.Printf("== Mức sẵn sàng (mốc W13: %d đoạn, %d ca biên bản)\n",
		readiness.SegmentTarget, readiness.SummaryTarget)
	fmt.Printf("   đoạn có nhãn: %d/%d | ca biên bản: %d/%d\n",
		readiness.Segments, readiness.SegmentTarget, readiness.Summaries, readiness.SummaryTarget)
	fmt.Printf("   phân chia: tune %d | holdout %d | chưa khai %d\n", readiness.Tune, readiness.Holdout, readiness.Unsplitted)
	fmt.Printf("   loại nội dung đã có: %s\n", strings.Join(readiness.CategoriesHave, ", "))
	if len(readiness.CategoriesWant) > 0 {
		fmt.Printf("   loại nội dung còn thiếu: %s\n", strings.Join(readiness.CategoriesWant, ", "))
	}
	fmt.Printf("   đoạn khai giọng vùng miền: %d\n", readiness.AccentDeclared)
	if len(readiness.Gaps) > 0 {
		fmt.Printf("   CÒN THIẾU (việc của người làm nhãn):\n")
		for _, gap := range readiness.Gaps {
			fmt.Printf("     - %s\n", gap)
		}
	}

	if *validateOnly {
		fmt.Println("\nKẾT LUẬN: bộ nhãn hợp lệ; chưa chấm điểm vì không yêu cầu -runs.")
		return
	}
	if *runsPath == "" {
		fail(1, fmt.Errorf("-runs là bắt buộc (trừ khi dùng -validate-only)"))
	}

	runs, err := benchmark.LoadRunsFile(*runsPath)
	if err != nil {
		fail(1, err)
	}
	report := benchmark.CompareRuns(benchmark.ComparisonInput{
		Labels:    labelSet,
		LabelsRaw: raw,
		Runs:      runs,
		DEROptions: benchmark.DEROptions{
			FrameMS:       *derFrame,
			CollarMS:      *derCollar,
			IgnoreOverlap: *derIgnoreOverlap,
		},
	})

	fmt.Printf("== So sánh %d cấu hình trên cùng bộ nhãn (%s)%s\n",
		len(report.Rows), report.LabelsDigest, seedTag(labelSet.Seed || runs.Seed))
	for _, line := range benchmark.FormatComparisonTable(report) {
		fmt.Println(line)
	}
	for _, notice := range report.Notices {
		fmt.Printf("   LƯU Ý: %s\n", notice)
	}

	fmt.Println("== Chi tiết từng cấu hình")
	for _, row := range report.Rows {
		fmt.Printf("   - %s → %s\n", row.Run, row.Verdict)
		fmt.Printf("     đoạn đã chấm %d (thiếu %d) | WER %.4f | CER %.4f", row.SegmentsScored, row.SegmentsMissing, row.WER.Rate, row.CER.Rate)
		if row.SpeakerComparisons > 0 {
			fmt.Printf(" | gán người nói %.4f", row.SpeakerAccuracy)
		}
		if row.RTFSamples > 0 {
			fmt.Printf(" | RTF %.4f", row.RTF)
		}
		fmt.Println()
		if row.DER != nil {
			fmt.Printf("     DER %.4f = (miss %d ms + báo động giả %d ms + sai người nói %d ms) / %d ms nói tham chiếu\n",
				row.DER.DER, row.DER.Stats.MissMS, row.DER.Stats.FalseAlarmMS, row.DER.Stats.SpeakerErrMS, row.DER.Stats.RefSpeechMS)
		}
		if row.SummaryCasesScored > 0 {
			fmt.Printf("     biên bản: schema %.4f | nhớ quyết định %.4f | nhớ ý chính %.4f | trích dẫn có căn cứ %.4f\n",
				row.SchemaPassRate, row.DecisionRecall, row.KeyPointRecall, row.CitationGrounding)
		}
		for _, failure := range row.CriticalFailures {
			fmt.Printf("     LỖI NGHIÊM TRỌNG: %s\n", failure)
		}
		for _, failure := range row.QualityFailures {
			fmt.Printf("     lỗi chất lượng: %s\n", failure)
		}
		for _, note := range row.Notes {
			fmt.Printf("     ghi chú: %s\n", note)
		}
	}

	fmt.Println()
	for _, line := range benchmark.FormatGate(report.Gate) {
		fmt.Println(line)
	}
	if report.Gate.Verdict == benchmark.VerdictFail {
		fmt.Println("KẾT LUẬN: KHÔNG ĐẠT — còn lỗi nghiêm trọng (scope/data-loss); không được công bố đạt.")
	} else if report.Gate.Verdict == benchmark.VerdictInconclusive {
		fmt.Println("KẾT LUẬN: chưa thể khẳng định cổng chặn (dữ liệu mẫu hoặc bộ nhãn chưa đủ mốc) — không được đọc là nghiệm thu.")
	} else {
		fmt.Println("KẾT LUẬN: 0 lỗi nghiêm trọng trên suite có nhãn thật; các chỉ số chất lượng vẫn phải đọc kèm.")
	}

	if *outPath != "" {
		raw, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			fail(1, err)
		}
		if err := os.WriteFile(*outPath, append(raw, '\n'), 0o644); err != nil {
			fail(1, err)
		}
		fmt.Printf("\nĐã ghi báo cáo JSON: %s\n", *outPath)
	}

	if *requireReal && (labelSet.Seed || runs.Seed) {
		fail(3, fmt.Errorf("đầu vào còn khai seed:true → không dùng cho nghiệm thu thật"))
	}
	if report.Gate.Verdict == benchmark.VerdictFail && !labelSet.Seed && !runs.Seed {
		os.Exit(2)
	}
}

func seedTag(seed bool) string {
	if seed {
		return " [DỮ LIỆU MẪU]"
	}
	return ""
}

func fail(code int, err error) {
	fmt.Fprintf(os.Stderr, "LỖI: %v\n", err)
	os.Exit(code)
}
