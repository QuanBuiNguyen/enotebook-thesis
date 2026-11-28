// Command benchmark — chạy đo chất lượng ASR/biên bản theo đáp án (W13).
//
// Ba chế độ, chạy được độc lập:
//
//	go run ./cmd/benchmark -corpus scripts/bench/seed-asr-corpus.json
//	go run ./cmd/benchmark -summary scripts/bench/seed-summary-cases.json
//	go run ./cmd/benchmark -live-url https://host:8443 -live-meeting 213 -live-runs 5 -live-token-file /path/token
//
// Chế độ `-live` CHỈ đo độ trễ và trạng thái HTTP: HTTP 200 không phải bằng chứng
// nội dung đúng, nên muốn kết luận chất lượng thì phải chấm bằng đáp án
// (`-corpus` / `-summary`).
package main

import (
	"crypto/tls"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"cohere-stt-backend/internal/benchmark"
)

func main() {
	corpusPath := flag.String("corpus", "", "file JSON bộ dữ liệu ASR có đáp án")
	summaryPath := flag.String("summary", "", "file JSON bộ ca biên bản có đáp án")
	outPath := flag.String("out", "", "ghi báo cáo JSON ra file này")
	liveURL := flag.String("live-url", "", "đo độ trễ luồng thật (ví dụ https://192.168.200.35:8443)")
	liveMeeting := flag.Int("live-meeting", 0, "id cuộc họp để gọi sinh biên bản")
	liveRuns := flag.Int("live-runs", 3, "số lần gọi khi đo độ trễ")
	liveTokenFile := flag.String("live-token-file", "", "file chứa bearer token (không truyền token qua tham số dòng lệnh)")
	timeout := flag.Duration("timeout", 10*time.Minute, "thời gian chờ tối đa cho mỗi lời gọi")
	flag.Parse()

	report := map[string]any{"generated_at": time.Now().Format(time.RFC3339)}

	if *corpusPath != "" {
		file, err := loadCorpus(*corpusPath)
		if err != nil {
			fail(err)
		}
		assessment := benchmark.AssessCorpus(file)
		report["asr"] = assessment
		printCorpus(assessment)
	}

	if *summaryPath != "" {
		file, err := loadSummaries(*summaryPath)
		if err != nil {
			fail(err)
		}
		assessment := benchmark.AssessSummaries(file)
		report["summary"] = assessment
		printSummaries(assessment)
	}

	if *liveURL != "" {
		if *liveMeeting == 0 {
			fail(fmt.Errorf("-live-url cần kèm -live-meeting"))
		}
		token := ""
		if *liveTokenFile != "" {
			raw, err := os.ReadFile(*liveTokenFile)
			if err != nil {
				fail(fmt.Errorf("đọc file token: %w", err))
			}
			token = strings.TrimSpace(string(raw))
		}
		latency, err := measureLive(*liveURL, *liveMeeting, *liveRuns, token, *timeout)
		if err != nil {
			fail(err)
		}
		report["live_latency"] = latency
		printLatency(latency)
	}

	if *outPath == "" {
		return
	}
	raw, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		fail(err)
	}
	if err := os.WriteFile(*outPath, append(raw, '\n'), 0o644); err != nil {
		fail(err)
	}
	fmt.Printf("\nĐã ghi báo cáo: %s\n", *outPath)
}

func loadCorpus(path string) (benchmark.CorpusFile, error) {
	var file benchmark.CorpusFile
	return file, loadJSON(path, &file)
}

func loadSummaries(path string) (benchmark.SummaryFile, error) {
	var file benchmark.SummaryFile
	return file, loadJSON(path, &file)
}

func loadJSON(path string, target any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("đọc %s: %w", path, err)
	}
	if err := json.Unmarshal(raw, target); err != nil {
		return fmt.Errorf("đọc JSON %s: %w", path, err)
	}
	return nil
}

func printCorpus(a benchmark.CorpusAssessment) {
	fmt.Printf("== ASR: %s (%d đoạn)%s\n", a.Name, a.Segments, seedTag(a.Seed))
	fmt.Printf("   WER %.4f (%d thay thế / %d xoá / %d chèn trên %d từ)\n",
		a.WER.Rate, a.WER.Substitutions, a.WER.Deletions, a.WER.Insertions, a.WER.RefUnits)
	fmt.Printf("   CER %.4f | gán đúng người nói %.2f%%\n", a.CER.Rate, a.SpeakerAccuracy*100)
	if a.RTFSamples > 0 {
		fmt.Printf("   RTF %.4f (trên %d đoạn)\n", a.RTF, a.RTFSamples)
	}
	categories := make([]string, 0, len(a.WERByCategory))
	for category := range a.WERByCategory {
		categories = append(categories, category)
	}
	sortStrings(categories)
	for _, category := range categories {
		rate := a.WERByCategory[category]
		fmt.Printf("   - %-12s WER %.4f trên %d từ\n", category, rate.Rate, rate.RefUnits)
	}
	for _, warning := range a.Warnings {
		fmt.Printf("   CẢNH BÁO: %s\n", warning)
	}
	if a.Note != "" {
		fmt.Printf("   LƯU Ý: %s\n", a.Note)
	}
}

func printSummaries(a benchmark.SummaryAssessment) {
	fmt.Printf("== Biên bản: %d ca%s\n", a.Cases, seedTag(a.Seed))
	fmt.Printf("   đạt schema %.1f%% | nhớ quyết định %.1f%% | nhớ ý chính %.1f%% | trích dẫn có căn cứ %.1f%%\n",
		a.SchemaPassRate*100, a.MeanDecisionRecall*100, a.MeanKeyPointRecall*100, a.MeanCitationGround*100)
	if a.LatencyP50MS > 0 {
		fmt.Printf("   độ trễ p50/p95/p99: %d / %d / %d ms\n", a.LatencyP50MS, a.LatencyP95MS, a.LatencyP99MS)
	}
	if len(a.Failures) == 0 {
		fmt.Println("   không có lỗi nào được ghi nhận trên bộ này")
	} else {
		fmt.Printf("   %d lỗi:\n", len(a.Failures))
		for _, failure := range a.Failures {
			fmt.Printf("     - %s\n", failure)
		}
	}
	if a.Note != "" {
		fmt.Printf("   LƯU Ý: %s\n", a.Note)
	}
}

func printLatency(l benchmark.LatencyReport) {
	fmt.Printf("== Độ trễ luồng thật: %d lần, trạng thái %v\n", l.Runs, l.Statuses)
	fmt.Printf("   p50/p95/p99 %d / %d / %d ms (min %d, max %d)\n", l.P50MS, l.P95MS, l.P99MS, l.MinMS, l.MaxMS)
	fmt.Printf("   LƯU Ý: %s\n", l.Note)
}

func measureLive(baseURL string, meetingID, runs int, token string, timeout time.Duration) (benchmark.LatencyReport, error) {
	client := &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			// Máy chủ nội bộ dùng chứng chỉ tự ký; đây là công cụ đo, không phải
			// luồng sản phẩm.
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec
		},
	}
	url := fmt.Sprintf("%s/api/meetings/%d/summary", strings.TrimRight(baseURL, "/"), meetingID)
	statuses := make([]int, 0, runs)
	durations := make([]time.Duration, 0, runs)
	for i := 0; i < runs; i++ {
		request, err := http.NewRequest(http.MethodPost, url, strings.NewReader("{}"))
		if err != nil {
			return benchmark.LatencyReport{}, err
		}
		request.Header.Set("Content-Type", "application/json")
		if token != "" {
			request.Header.Set("Authorization", "Bearer "+token)
		}
		start := time.Now()
		response, err := client.Do(request)
		elapsed := time.Since(start)
		if err != nil {
			statuses = append(statuses, 0)
			durations = append(durations, elapsed)
			continue
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4<<20))
		response.Body.Close()
		statuses = append(statuses, response.StatusCode)
		durations = append(durations, elapsed)
	}
	return benchmark.NewLatencyReport(statuses, durations), nil
}

func seedTag(seed bool) string {
	if seed {
		return " [DỮ LIỆU MẪU]"
	}
	return ""
}

func sortStrings(values []string) {
	for i := 1; i < len(values); i++ {
		for j := i; j > 0 && values[j] < values[j-1]; j-- {
			values[j], values[j-1] = values[j-1], values[j]
		}
	}
}

func fail(err error) {
	fmt.Fprintf(os.Stderr, "LỖI: %v\n", err)
	os.Exit(1)
}
