package benchmark

import (
	"strings"
	"testing"
)

// W13 — DER phải đúng theo ĐỊNH NGHĨA, không chỉ "chạy được": mọi con số dưới đây
// được tính tay trước khi viết test.

func region(start, end int64, speaker string) SpeakerRegion {
	return SpeakerRegion{StartMS: start, EndMS: end, Speaker: speaker}
}

func TestScoreDiarization_HandComputedRemainderSplit(t *testing.T) {
	// Câu đúng hoàn toàn: 2 người nói, 1000 ms mỗi người, nhãn dự đoán khác tên
	// nhưng ánh xạ 1-1 đúng → DER 0.
	perfect := ScoreDiarization(
		[]SpeakerRegion{region(0, 1000, "A"), region(1000, 2000, "B")},
		[]SpeakerRegion{region(0, 1000, "X"), region(1000, 2000, "Y")},
		DEROptions{},
	)
	if perfect.DER != 0 || perfect.Stats.RefSpeechMS != 2000 {
		t.Fatalf("khớp hoàn hảo phải là DER 0 trên 2000 ms: %+v", perfect)
	}
	if perfect.MappedSpeakers["A"] != "X" || perfect.MappedSpeakers["B"] != "Y" {
		t.Fatalf("ánh xạ nhãn sai: %v", perfect.MappedSpeakers)
	}

	// MISS thuần: thiếu hẳn người nói thứ hai (1000 ms) trên 2000 ms tham chiếu.
	miss := ScoreDiarization(
		[]SpeakerRegion{region(0, 1000, "A"), region(1000, 2000, "B")},
		[]SpeakerRegion{region(0, 1000, "X")},
		DEROptions{},
	)
	if miss.Stats.MissMS != 1000 || miss.Stats.FalseAlarmMS != 0 || miss.DER != 0.5 {
		t.Fatalf("miss 1000/2000 = 0.5: %+v", miss)
	}

	// FALSE ALARM thuần: dự đoán kéo dài thêm 300 ms sau khi tham chiếu đã hết.
	falseAlarm := ScoreDiarization(
		[]SpeakerRegion{region(0, 1000, "A")},
		[]SpeakerRegion{region(0, 1300, "X")},
		DEROptions{},
	)
	if falseAlarm.Stats.FalseAlarmMS != 300 || falseAlarm.Stats.MissMS != 0 || falseAlarm.DER != 0.3 {
		t.Fatalf("báo động giả 300/1000 = 0.3: %+v", falseAlarm)
	}

	// SPEAKER ERROR thuần: một người nói bị gán cho người khác (500 ms lấn sang).
	speakerError := ScoreDiarization(
		[]SpeakerRegion{region(0, 1500, "A"), region(1500, 2000, "B")},
		[]SpeakerRegion{region(0, 2000, "X")},
		DEROptions{},
	)
	if speakerError.Stats.SpeakerErrMS != 500 || speakerError.Stats.MissMS != 0 || speakerError.Stats.FalseAlarmMS != 0 {
		t.Fatalf("sai người nói 500 ms: %+v", speakerError)
	}
	if speakerError.DER != 0.25 || speakerError.Stats.RefSpeechMS != 2000 {
		t.Fatalf("DER 500/2000 = 0.25: %+v", speakerError)
	}
}

func TestScoreDiarization_HandComputedMixedCase(t *testing.T) {
	// Tham chiếu 3000 ms nói: A[0,1000) B[1000,2000) A[2000,3000).
	// Dự đoán: A'[200,1000) B'[1000,1500) A'[2000,3000) B'[3000,3200).
	//   MISS  = 200 (đầu) + 500 (B bị cắt)   = 700
	//   FA    = 200 (đuôi thừa)
	//   SPKERR= 0
	//   DER   = (700+200)/3000 = 0.3
	result := ScoreDiarization(
		[]SpeakerRegion{region(0, 1000, "A"), region(1000, 2000, "B"), region(2000, 3000, "A")},
		[]SpeakerRegion{region(200, 1000, "A'"), region(1000, 1500, "B'"), region(2000, 3000, "A'"), region(3000, 3200, "B'")},
		DEROptions{},
	)
	stats := result.Stats
	if stats.MissMS != 700 || stats.FalseAlarmMS != 200 || stats.SpeakerErrMS != 0 {
		t.Fatalf("miss/FA/speaker-error tính tay: 700/200/0 — nhận %+v", stats)
	}
	if stats.RefSpeechMS != 3000 || result.DER != 0.3 {
		t.Fatalf("DER = (700+200)/3000 = 0.3: %+v", result)
	}
	if result.MissRate != 0.2333 || result.FalseAlarmRate != 0.0667 {
		t.Fatalf("tỉ lệ từng thành phần: miss 0.2333, FA 0.0667 — nhận %v / %v", result.MissRate, result.FalseAlarmRate)
	}
	if result.Stats.TotalErrorMS() != 900 {
		t.Fatalf("tổng lỗi 900 ms: %d", result.Stats.TotalErrorMS())
	}
}

func TestScoreDiarization_CollarRemovesFramesAroundReferenceBoundaries(t *testing.T) {
	// Tham chiếu A[0,1000), dự đoán X[0,1200): không collar thì FA = 200 ms.
	plain := ScoreDiarization(
		[]SpeakerRegion{region(0, 1000, "A")},
		[]SpeakerRegion{region(0, 1200, "X")},
		DEROptions{},
	)
	if plain.Stats.FalseAlarmMS != 200 || plain.Stats.IgnoredMS != 0 || plain.DER != 0.2 {
		t.Fatalf("không collar: FA 200/1000 = 0.2: %+v", plain)
	}

	// Collar 100 ms quanh biên tham chiếu (0 và 1000) → bỏ khung 0–100 và 900–1100.
	// Còn lại: 800 ms khớp + 100 ms thừa (1100–1200) → FA 100 trên 800 ms tham chiếu.
	// Quy ước ở đây: khung bị collar bỏ khỏi MỌI phép đếm, kể cả mẫu số.
	collared := ScoreDiarization(
		[]SpeakerRegion{region(0, 1000, "A")},
		[]SpeakerRegion{region(0, 1200, "X")},
		DEROptions{CollarMS: 100},
	)
	if collared.Stats.IgnoredMS != 300 {
		t.Fatalf("collar 100 ms phải bỏ 300 ms khung: %d", collared.Stats.IgnoredMS)
	}
	if collared.Stats.RefSpeechMS != 800 || collared.Stats.FalseAlarmMS != 100 {
		t.Fatalf("sau collar: tham chiếu 800 ms, FA 100 ms: %+v", collared.Stats)
	}
	if collared.DER != 0.125 {
		t.Fatalf("DER sau collar = 100/800 = 0.125: %v", collared.DER)
	}
}

func TestScoreDiarization_OverlapHandlingIsExplicit(t *testing.T) {
	ref := []SpeakerRegion{region(0, 1000, "A"), region(0, 1000, "B")}
	hyp := []SpeakerRegion{region(0, 1000, "X")}

	// Mặc định: khung chồng lấn vẫn được chấm và coi là ĐÚNG nếu nhãn dự đoán ánh
	// xạ tới một trong các nhãn đang nói.
	kept := ScoreDiarization(ref, hyp, DEROptions{})
	if kept.Stats.RefSpeechMS != 1000 || kept.DER != 0 {
		t.Fatalf("chồng lấn mặc định vẫn chấm: %+v", kept)
	}

	// Bật IgnoreOverlap: khung đó bị bỏ khỏi phép chấm và phải được ghi lại, không
	// được lặng lẽ thành "DER 0 nghĩa là tốt".
	ignored := ScoreDiarization(ref, hyp, DEROptions{IgnoreOverlap: true})
	if ignored.Stats.RefSpeechMS != 0 || ignored.Stats.IgnoredMS != 1000 {
		t.Fatalf("bỏ khung chồng lấn: %+v", ignored.Stats)
	}
	if ignored.Note == "" {
		t.Fatal("không có thời lượng tham chiếu thì phải có ghi chú nói rõ không kết luận được")
	}
	if !strings.Contains(ignored.Note, "KHÔNG phải là kết quả tốt") {
		t.Fatalf("ghi chú phải cảnh báo DER 0 ở đây vô nghĩa: %q", ignored.Note)
	}
}

func TestOptimalAssignmentBeatsGreedyMatching(t *testing.T) {
	// Tham lam theo cặp lớn nhất sẽ chọn A–X (10) rồi B–Y (0) = 10.
	// Gán tối ưu: A–Y (9) + B–X (9) = 18.
	counts := map[speakerPair]int{
		{"A", "X"}: 10,
		{"A", "Y"}: 9,
		{"B", "X"}: 9,
		{"B", "Y"}: 0,
	}
	mapping := bestSpeakerMapping(counts)
	if mapping["A"] != "Y" || mapping["B"] != "X" {
		t.Fatalf("phải là ánh xạ tối ưu A→Y, B→X: %v", mapping)
	}
	if len(mapping) != 2 {
		t.Fatalf("ánh xạ phải 1-1 và bỏ cặp không có bằng chứng: %v", mapping)
	}
	if got := bestSpeakerMapping(nil); got != nil {
		t.Fatalf("không có dữ liệu thì không có ánh xạ: %v", got)
	}
}

func TestScoreDiarizationSet_AggregatesByDuration(t *testing.T) {
	// Tệp 1: mất 1000 ms trên 2000 ms; tệp 2: hoàn hảo trên 1000 ms.
	// Tổng: 1000/3000 = 0.3333 (tệp dài có trọng số lớn hơn, không lấy trung bình cộng).
	run := ScoreDiarizationSet([]DiarizationPair{
		{ID: "F1", Ref: []SpeakerRegion{region(0, 1000, "A"), region(1000, 2000, "B")}, Hyp: []SpeakerRegion{region(0, 1000, "X")}},
		{ID: "F2", Ref: []SpeakerRegion{region(0, 1000, "A")}, Hyp: []SpeakerRegion{region(0, 1000, "Y")}},
	}, DEROptions{})
	if run.Files != 2 || len(run.PerFile) != 2 {
		t.Fatalf("phải giữ kết quả từng tệp: %+v", run)
	}
	if run.Stats.RefSpeechMS != 3000 || run.Stats.MissMS != 1000 || run.DER != 0.3333 {
		t.Fatalf("tổng hợp theo thời lượng: %+v", run)
	}
	if run.PerFile[1].DER != 0 {
		t.Fatalf("tệp 2 phải hoàn hảo: %+v", run.PerFile[1])
	}
}

func TestParseRTTM(t *testing.T) {
	content := "; chú thích\n" +
		"SPEAKER hop-01 1 0.000 6.500 <NA> <NA> SPEAKER_00 <NA> <NA>\n" +
		"SPEAKER hop-01 1 6.500 6.700 <NA> <NA> SPEAKER_01 <NA> <NA>\n" +
		"LEXEME hop-01 1 6.5 1.0 xin chào <NA> <NA>\n"
	regions, err := ParseRTTM(content)
	if err != nil {
		t.Fatalf("phải đọc được RTTM hợp lệ: %v", err)
	}
	if len(regions) != 2 {
		t.Fatalf("chỉ lấy dòng SPEAKER: %+v", regions)
	}
	if regions[0].StartMS != 0 || regions[0].EndMS != 6500 || regions[0].Speaker != "SPEAKER_00" {
		t.Fatalf("đổi giây sang ms: %+v", regions[0])
	}
	if regions[1].StartMS != 6500 || regions[1].EndMS != 13200 {
		t.Fatalf("vùng thứ hai: %+v", regions[1])
	}

	if _, err := ParseRTTM("SPEAKER a 1 0.0 -1.0 <NA> <NA> SPEAKER_00 <NA> <NA>\n"); err == nil {
		t.Fatal("thời lượng âm phải là lỗi")
	}
	if _, err := ParseRTTM("SPEAKER a 1 0.0 1.0 <NA> <NA> <NA> <NA> <NA>\n"); err == nil {
		t.Fatal("thiếu nhãn người nói phải là lỗi")
	}
	if _, err := ParseRTTM("SPEAKER a 1 0.0\n"); err == nil {
		t.Fatal("thiếu cột phải là lỗi")
	}
}
