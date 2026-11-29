package handlers

import (
	"testing"
)

func TestApplyVoiceprintAttribution_MatchesAndReplaces(t *testing.T) {
	lines := []lineLike{
		{Text: "xin chào", Speaker: "SPEAKER_1"},
		{Text: "chào bạn", Speaker: "SPEAKER_2"},
		{Text: "tiếp tục nhé", Speaker: "SPEAKER_1"},
	}
	speakers := []interface{}{
		map[string]interface{}{"speaker": "SPEAKER_1", "embedding": []interface{}{0.1, 0.2, 0.3}},
		map[string]interface{}{"speaker": "SPEAKER_2"},
	}

	resolved := map[string]string{"SPEAKER_1": "Nguyễn Văn A"}
	resolve := func(label string, vector []float64) string { return resolved[label] }

	changed := applyVoiceprintAttribution(lines, speakers, resolve)
	if !changed {
		t.Fatal("expected changed=true khi SPEAKER_1 match được profile")
	}
	if lines[0].Speaker != "Nguyễn Văn A" || lines[2].Speaker != "Nguyễn Văn A" {
		t.Errorf("SPEAKER_1 lines không được gán tên: %+v", lines)
	}
	if lines[1].Speaker != "SPEAKER_2" {
		t.Errorf("line không có embedding phải giữ nguyên label, got %q", lines[1].Speaker)
	}
}

func TestApplyVoiceprintAttribution_NoMatchKeepsLabels(t *testing.T) {
	lines := []lineLike{{Text: "abc", Speaker: "SPEAKER_9"}}
	speakers := []interface{}{
		map[string]interface{}{"speaker": "SPEAKER_9", "embedding": []interface{}{0.5}},
	}
	resolve := func(label string, vector []float64) string { return "" }

	if changed := applyVoiceprintAttribution(lines, speakers, resolve); changed {
		t.Fatal("expected changed=false khi resolve trả rỗng")
	}
	if lines[0].Speaker != "SPEAKER_9" {
		t.Errorf("label bị đổi oan: %q", lines[0].Speaker)
	}
}

func TestApplyVoiceprintAttribution_EmptyInputsNoop(t *testing.T) {
	if applyVoiceprintAttribution(nil, nil, func(string, []float64) string { return "x" }) {
		t.Fatal("empty lines phải noop")
	}
	lines := []lineLike{{Speaker: "S1"}}
	if applyVoiceprintAttribution(lines, nil, nil) {
		t.Fatal("nil resolve phải noop")
	}
}

func TestDetectAudioSignature(t *testing.T) {
	cases := []struct {
		name string
		head []byte
		want string
	}{
		{"wav", append(append([]byte("RIFF"), make([]byte, 4)...), []byte("WAVE")...), "wav"},
		{"ogg", []byte("OggS\x00\x02"), "ogg"},
		{"mp4", []byte("\x00\x00\x00\x18ftypmp42"), "mp42"},
		{"flac", []byte("fLaC\x00\x00"), "flac"},
		{"webm", []byte("\x1aE\xdf\xa3\x01\x00"), "webm/mkv"},
		{"mp3 frame", []byte("\xff\xfb\x90\x64\x00"), "mp3"},
		{"mp3 id3v2.4", []byte("ID3\x04\x00\x00\x00\x00\x01\x0aTIT2"), "mp3"},
		{"mp3 id3v2.3", []byte("ID3\x03\x00\x00\x00\x00\x00\x23TSSE"), "mp3"},
		{"id3 cut short", []byte("ID3\x04"), ""},
		{"garbage", []byte("hello world this is text"), ""},
		{"empty", nil, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := detectAudioSignature(tc.head); got != tc.want {
				t.Errorf("detectAudioSignature(%q) = %q, want %q", tc.head, got, tc.want)
			}
		})
	}
}

func TestBuildPseudoTurns(t *testing.T) {
	segs := []map[string]interface{}{
		{"speaker": "Nam", "text": "chào cả nhà ", "start": 0.0},
		{"speaker": "Nam", "text": "hôm nay bàn kế hoạch", "start": 2.5},
		{"speaker": "Lan", "text": "đồng ý ạ", "start": 6.0},
		{"speaker": "Lan", "text": "", "start": 7.0}, // rỗng: bỏ qua
		{"speaker": "Nam", "text": "cảm ơn", "start": 8.0},
	}
	turns := buildPseudoTurns(segs)
	if len(turns) != 3 {
		t.Fatalf("want 3 turns, got %d: %+v", len(turns), turns)
	}
	if turns[0].Speaker != "Nam" || turns[0].Text != "chào cả nhà hôm nay bàn kế hoạch" {
		t.Errorf("turn 0 gộp sai: %+v", turns[0])
	}
	if turns[1].Speaker != "Lan" || turns[1].Text != "đồng ý ạ" {
		t.Errorf("turn 1 sai: %+v", turns[1])
	}
	if turns[2].Speaker != "Nam" || turns[2].Started != 8.0 {
		t.Errorf("turn 2 sai: %+v", turns[2])
	}
	if got := buildPseudoTurns(nil); len(got) != 0 {
		t.Fatal("nil segments phải trả rỗng")
	}
}
