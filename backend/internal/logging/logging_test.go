package logging

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"log/slog"
	"os"
	"strings"
	"testing"
)

// resetLog sau mỗi test: `log` và `slog` là biến toàn cục, để nguyên sẽ làm hỏng
// test của gói khác chạy sau.
func resetLog(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		log.SetOutput(os.Stderr)
		log.SetFlags(log.LstdFlags)
		slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	})
}

func TestSetupWith_JSONCarriesLevelAndStdlogSource(t *testing.T) {
	resetLog(t)
	var buf bytes.Buffer
	SetupWith(&buf, "json", "info")

	// Dòng cũ (thư viện chuẩn) phải đi vào CÙNG đầu ra, đọc được bằng máy.
	log.Printf("Tóm tắt thất bại: %v", "hết hạn")
	slog.Warn("ví dụ có mức", "k", "v")

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("muốn 2 dòng log, có %d: %q", len(lines), buf.String())
	}
	var record map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &record); err != nil {
		t.Fatalf("dòng log không phải JSON: %v (%q)", err, lines[0])
	}
	if record["level"] != "INFO" {
		t.Errorf("mức của log.Printf phải là INFO, có %v", record["level"])
	}
	if record["source"] != "stdlog" {
		t.Errorf("phải đánh dấu source=stdlog, có %v", record["source"])
	}
	if msg, _ := record["msg"].(string); msg != "Tóm tắt thất bại: hết hạn" {
		t.Errorf("thông điệp tiếng Việt phải giữ nguyên văn, có %q", msg)
	}
	if _, ok := record["time"]; !ok {
		t.Error("dòng log phải có mốc thời gian")
	}

	var second map[string]any
	if err := json.Unmarshal([]byte(lines[1]), &second); err != nil {
		t.Fatalf("dòng log thứ hai không phải JSON: %v", err)
	}
	if second["level"] != "WARN" {
		t.Errorf("mức WARN không được giữ, có %v", second["level"])
	}
	if second["k"] != "v" {
		t.Errorf("thuộc tính có cấu trúc bị mất: %v", second)
	}
}

func TestSetupWith_LevelFiltersLowerRecords(t *testing.T) {
	resetLog(t)
	var buf bytes.Buffer
	SetupWith(&buf, "json", "warn")

	slog.Info("không được ghi")
	slog.Error("phải ghi")

	out := buf.String()
	if strings.Contains(out, "không được ghi") {
		t.Errorf("mức warn không được ghi INFO: %q", out)
	}
	if !strings.Contains(out, "phải ghi") {
		t.Errorf("mức warn phải ghi ERROR: %q", out)
	}
}

func TestSetupWith_TextFormatIsDefaultAndStillStructured(t *testing.T) {
	resetLog(t)
	var buf bytes.Buffer
	SetupWith(&buf, "không-phải-json", "info")

	log.Printf("dòng chữ")

	out := buf.String()
	if strings.HasPrefix(strings.TrimSpace(out), "{") {
		t.Errorf("định dạng lạ phải rơi về text, không phải JSON: %q", out)
	}
	if !strings.Contains(out, "level=INFO") || !strings.Contains(out, "source=stdlog") {
		t.Errorf("định dạng text vẫn phải có mức và nguồn: %q", out)
	}
}

func TestParseLevelAndFormat(t *testing.T) {
	cases := []struct {
		in   string
		want slog.Level
	}{
		{"debug", slog.LevelDebug},
		{" WARN ", slog.LevelWarn},
		{"warning", slog.LevelWarn},
		{"error", slog.LevelError},
		{"info", slog.LevelInfo},
		{"gõ-sai", slog.LevelInfo},
		{"", slog.LevelInfo},
	}
	for _, c := range cases {
		if got := ParseLevel(c.in); got != c.want {
			t.Errorf("ParseLevel(%q) = %v, muốn %v", c.in, got, c.want)
		}
	}
	if ParseFormat("JSON") != "json" || ParseFormat("text") != "text" || ParseFormat("") != "text" {
		t.Error("ParseFormat phải nhận json/JSON và rơi về text")
	}
}
