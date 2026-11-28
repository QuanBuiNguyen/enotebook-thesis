package services

import "testing"

func TestNewCorrectionRecordClassifiesCommonEdits(t *testing.T) {
	tests := []struct {
		name      string
		original  string
		corrected string
		want      string
	}{
		{name: "capitalization", original: "hôm nay họp", corrected: "Hôm nay họp", want: "capitalization"},
		{name: "punctuation", original: "Hôm nay họp", corrected: "Hôm nay họp.", want: "punctuation"},
		{name: "word count", original: "Hôm nay họp", corrected: "Hôm nay họp dự án", want: "word_count"},
		{name: "wording", original: "dự án mai", corrected: "dự án mới", want: "wording"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			record := NewCorrectionRecord(1, tt.original, tt.corrected, nil, "", nil, nil)
			if record.ErrorType != tt.want {
				t.Fatalf("ErrorType = %q, want %q", record.ErrorType, tt.want)
			}
		})
	}
}

func TestNewCorrectionRecordComputesWERAndCER(t *testing.T) {
	record := NewCorrectionRecord(1, "hôm nay họp dự án", "hôm nay họp kế hoạch", nil, "", nil, nil)

	if record.WER != 0.4 {
		t.Fatalf("WER = %.3f, want 0.400", record.WER)
	}
	if record.CER <= 0 {
		t.Fatalf("CER = %.3f, want positive character error rate", record.CER)
	}
}

func TestCorrectionErrorRatesIgnoreCaseAndPunctuation(t *testing.T) {
	wer, cer := correctionErrorRates("Hôm nay họp", "hôm nay họp.")

	if wer != 0 {
		t.Fatalf("WER = %.3f, want 0", wer)
	}
	if cer != 0 {
		t.Fatalf("CER = %.3f, want 0", cer)
	}
}
