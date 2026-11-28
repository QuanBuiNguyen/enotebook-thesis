package benchmark

import (
	"fmt"
	"sort"
	"time"
)

// W13 — đánh giá bộ dữ liệu ASR: WER/CER toàn bộ, theo LOẠI NỘI DUNG (tên riêng,
// số, ngày, ồn, nói chồng, xa mic), độ chính xác gán người nói và RTF.

// CorpusAssessment — kết quả chấm một bộ dữ liệu.
type CorpusAssessment struct {
	Name            string               `json:"name"`
	Seed            bool                 `json:"seed"`
	Segments        int                  `json:"segments"`
	WER             ErrorRate            `json:"wer"`
	CER             ErrorRate            `json:"cer"`
	WERByCategory   map[string]ErrorRate `json:"wer_by_category"`
	SpeakerAccuracy float64              `json:"speaker_accuracy"`
	RTF             float64              `json:"rtf"`
	RTFSamples      int                  `json:"rtf_samples"`
	Warnings        []string             `json:"warnings"`
	Note            string               `json:"note"`
}

// AssessCorpus — chấm cả bộ. Không tự đặt ngưỡng đạt/không đạt: gate của W13 là
// "báo cáo failures", không phải một con số cam kết trước baseline.
func AssessCorpus(file CorpusFile) CorpusAssessment {
	assessment := CorpusAssessment{
		Name:          file.Name,
		Seed:          file.Seed,
		Segments:      len(file.Segments),
		WERByCategory: map[string]ErrorRate{},
	}
	if len(file.Segments) == 0 {
		assessment.Warnings = append(assessment.Warnings, "bộ dữ liệu rỗng")
		return assessment
	}

	var totalWER, totalCER ErrorRate
	refLabels := make([]string, 0, len(file.Segments))
	hypLabels := make([]string, 0, len(file.Segments))
	audioSeconds, processSeconds := 0.0, 0.0
	missingAudio := 0

	categoryTotals := map[string]ErrorRate{}
	for _, segment := range file.Segments {
		wer := WordErrorRate(segment.Reference, segment.Hypothesis)
		cer := CharErrorRate(segment.Reference, segment.Hypothesis)
		totalWER = addErrorRates(totalWER, wer)
		totalCER = addErrorRates(totalCER, cer)
		categoryTotals[segment.Category] = addErrorRates(categoryTotals[segment.Category], wer)

		if segment.SpeakerRef != "" && segment.SpeakerHyp != "" {
			refLabels = append(refLabels, segment.SpeakerRef)
			hypLabels = append(hypLabels, segment.SpeakerHyp)
		}
		if segment.AudioSeconds > 0 && segment.ProcessSeconds > 0 {
			audioSeconds += segment.AudioSeconds
			processSeconds += segment.ProcessSeconds
		} else {
			missingAudio++
		}
	}

	assessment.WER = finalizeErrorRate(totalWER)
	assessment.CER = finalizeErrorRate(totalCER)
	for category, rate := range categoryTotals {
		assessment.WERByCategory[category] = finalizeErrorRate(rate)
	}
	assessment.SpeakerAccuracy = SpeakerAssignmentAccuracy(refLabels, hypLabels)
	if audioSeconds > 0 {
		assessment.RTF = round4(processSeconds / audioSeconds)
		assessment.RTFSamples = len(file.Segments) - missingAudio
	}
	if missingAudio > 0 {
		assessment.Warnings = append(assessment.Warnings, fmt.Sprintf(
			"%d/%d đoạn thiếu audio_seconds hoặc process_seconds nên không tính được RTF", missingAudio, len(file.Segments)))
	}
	if file.Seed {
		assessment.Note = "DỮ LIỆU MẪU: chỉ dùng để kiểm tra chính harness, KHÔNG phải kết quả nghiệm thu sản phẩm"
	}
	return assessment
}

func addErrorRates(a, b ErrorRate) ErrorRate {
	return ErrorRate{
		RefUnits:      a.RefUnits + b.RefUnits,
		Substitutions: a.Substitutions + b.Substitutions,
		Deletions:     a.Deletions + b.Deletions,
		Insertions:    a.Insertions + b.Insertions,
	}
}

func finalizeErrorRate(rate ErrorRate) ErrorRate {
	den := rate.RefUnits
	if den == 0 {
		den = 1
	}
	rate.Rate = round4(float64(rate.Substitutions+rate.Deletions+rate.Insertions) / float64(den))
	return rate
}

// LatencyReport — đo độ trễ của luồng thật. Chỉ số này KHÔNG nói lên chất lượng
// nội dung; phần "đúng/sai" phải chấm bằng đáp án (xem AssessSummaries).
type LatencyReport struct {
	Runs     int    `json:"runs"`
	Statuses []int  `json:"statuses"`
	P50MS    int64  `json:"p50_ms"`
	P95MS    int64  `json:"p95_ms"`
	P99MS    int64  `json:"p99_ms"`
	MinMS    int64  `json:"min_ms"`
	MaxMS    int64  `json:"max_ms"`
	Note     string `json:"note"`
}

// NewLatencyReport — tổng hợp độ trễ và trạng thái HTTP; cố ý không kết luận đúng.
func NewLatencyReport(statuses []int, durations []time.Duration) LatencyReport {
	report := LatencyReport{Runs: len(durations), Statuses: statuses}
	if len(durations) == 0 {
		report.Note = "chưa đo lần nào"
		return report
	}
	p50, p95, p99 := Percentiles(durations)
	min, max := durations[0], durations[0]
	for _, d := range durations {
		if d < min {
			min = d
		}
		if d > max {
			max = d
		}
	}
	report.P50MS, report.P95MS, report.P99MS = p50.Milliseconds(), p95.Milliseconds(), p99.Milliseconds()
	report.MinMS, report.MaxMS = min.Milliseconds(), max.Milliseconds()
	sort.Ints(report.Statuses)
	report.Note = "chỉ là độ trễ/trạng thái HTTP — KHÔNG dùng để kết luận nội dung đúng hay sai"
	return report
}
