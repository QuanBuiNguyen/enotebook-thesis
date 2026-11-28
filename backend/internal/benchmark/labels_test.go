package benchmark

import (
	"path/filepath"
	"testing"
)

// W13 — bộ khung nhãn: tệp nhãn là nguồn sự thật; nó phải bị kiểm tra trước khi
// dùng, và khoảng cách tới mốc W13 phải được nói ra chứ không tự hạ chuẩn.

const fixturesDir = "scripts/bench"

func fixturePath(name string) string {
	return filepath.Join("..", "..", "..", fixturesDir, name)
}

func loadLabelsFixture(t *testing.T, name string) (LabelSet, []byte) {
	t.Helper()
	set, raw, err := LoadLabelSet(fixturePath(name))
	if err != nil {
		t.Fatalf("đọc fixture nhãn %s: %v", name, err)
	}
	return set, raw
}

func loadRunsFixture(t *testing.T, name string) RunsFile {
	t.Helper()
	runs, err := LoadRunsFile(fixturePath(name))
	if err != nil {
		t.Fatalf("đọc fixture kết quả %s: %v", name, err)
	}
	return runs
}

func TestValidateLabelSet_SeedFixtureIsClean(t *testing.T) {
	set, _ := loadLabelsFixture(t, "seed-labels.json")
	if !set.Seed {
		t.Fatal("bộ mẫu phải tự khai seed:true")
	}
	report := ValidateLabelSet(set)
	if !report.OK() {
		t.Fatalf("bộ mẫu phải hợp lệ, lỗi nhận được: %v", report.Errors)
	}
	if len(report.Warnings) != 0 {
		t.Fatalf("bộ mẫu đã khai đủ split/speaker/audio nên không được có cảnh báo: %v", report.Warnings)
	}
}

func TestValidateLabelSet_CatchesBrokenFixtures(t *testing.T) {
	broken := LabelSet{
		Name:    "",
		Version: 0,
		Segments: []LabelSegment{
			{ID: "X", Category: "clean", Split: SplitTune, SpeakerRef: "A"},
			{ID: "X", Category: "clean", Split: SplitTune, Reference: "câu", SpeakerRef: "A"},
			{Category: "clean", Split: SplitTune, Reference: "câu", SpeakerRef: "A"},
			{ID: "Y", Category: "khong-co-loai-nay", Split: "dev", Reference: "câu",
				SpeakerRef: "A", MustInclude: []string{"  "}, ScopeMustNotContain: []string{""}},
		},
		Diar: []DiarizationFile{{ID: "D", Regions: []SpeakerRegion{
			{StartMS: 0, EndMS: 0, Speaker: "A"},
			{StartMS: -5, EndMS: 100, Speaker: "B"},
			{StartMS: 0, EndMS: 100, Speaker: ""},
		}}},
		Summaries: []SummaryLabelCase{{ID: "S"}},
	}
	report := ValidateLabelSet(broken)
	if report.OK() {
		t.Fatal("bộ nhãn hỏng phải bị báo lỗi")
	}
	// Đếm tay: thiếu name, version, thiếu reference, trùng id, thiếu id, split sai,
	// must_include rỗng, scope rỗng, end<=start, start âm, thiếu speaker, thiếu
	// segments của ca, đáp án rỗng → 13 lỗi.
	if len(report.Errors) != 13 {
		t.Fatalf("phải có đúng 13 lỗi, nhận %d: %v", len(report.Errors), report.Errors)
	}
	for _, needle := range []string{"thiếu name", "version phải ≥ 1", "id \"X\" trùng", "thiếu id", "split \"dev\" không hợp lệ", "must_include[0] rỗng", "scope_must_not_contain[0] rỗng", "end_ms > start_ms", "start_ms âm", "thiếu speaker", "thiếu segments", "đáp án rỗng"} {
		if !containsSubstring(report.Errors, needle) {
			t.Fatalf("thiếu lỗi %q trong: %v", needle, report.Errors)
		}
	}
	if !containsSubstring(report.Warnings, "category \"khong-co-loai-nay\"") {
		t.Fatalf("loại nội dung lạ phải sinh cảnh báo: %v", report.Warnings)
	}
}

func TestAssessLabelSetReadiness_CountsGapsAgainstW13Targets(t *testing.T) {
	set, _ := loadLabelsFixture(t, "seed-labels.json")
	report := AssessLabelSetReadiness(set)
	if report.Segments != 5 || report.SegmentTarget != 30 || report.Summaries != 2 || report.SummaryTarget != 20 {
		t.Fatalf("đếm sai số đoạn/ca: %+v", report)
	}
	if report.Tune != 2 || report.Holdout != 3 || report.Unsplitted != 0 {
		t.Fatalf("phân chia tune/holdout: %+v", report)
	}
	if report.AccentDeclared != 5 || report.SegmentsWithAll != 5 {
		t.Fatalf("đoạn khai đủ thông tin: %+v", report)
	}
	if len(report.CategoriesWant) != 1 || report.CategoriesWant[0] != "noise" {
		t.Fatalf("bộ mẫu còn thiếu đúng loại 'noise': %v", report.CategoriesWant)
	}
	if report.TargetsMet {
		t.Fatal("bộ 5 đoạn/2 ca KHÔNG được coi là đạt mốc 30/20")
	}
	// thiếu đoạn, thiếu ca, thiếu loại nội dung = 3 khoảng trống.
	if len(report.Gaps) != 3 {
		t.Fatalf("phải có 3 khoảng trống, nhận %d: %v", len(report.Gaps), report.Gaps)
	}
}

func TestLabelSetDigest(t *testing.T) {
	// sha256("abc") — kiểm tay bằng giá trị chuẩn.
	if got := LabelSetDigest([]byte("abc")); got != "sha256:ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Fatalf("vân tay SHA-256 sai: %s", got)
	}
}

func containsSubstring(values []string, needle string) bool {
	for _, value := range values {
		if len(value) >= len(needle) {
			for i := 0; i+len(needle) <= len(value); i++ {
				if value[i:i+len(needle)] == needle {
					return true
				}
			}
		}
	}
	return false
}
