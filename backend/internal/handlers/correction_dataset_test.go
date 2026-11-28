package handlers

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"testing"
)

func TestCorrectionDatasetSplitIsStable(t *testing.T) {
	tests := map[uint]string{
		1:  "train",
		7:  "train",
		8:  "dev",
		9:  "test",
		10: "train",
	}

	for id, want := range tests {
		if got := correctionDatasetSplit(id); got != want {
			t.Fatalf("correctionDatasetSplit(%d) = %q, want %q", id, got, want)
		}
	}
}

func TestBuildCorrectionDatasetZip(t *testing.T) {
	payload, err := buildCorrectionDatasetZip([]correctionDatasetRow{
		{CorrectionID: 1, OriginalText: "hom nay hop", CorrectedText: "hôm nay họp"},
		{CorrectionID: 8, OriginalText: "du an", CorrectedText: "dự án"},
		{CorrectionID: 9, OriginalText: "ke hoach", CorrectedText: "kế hoạch"},
	})
	if err != nil {
		t.Fatalf("buildCorrectionDatasetZip returned error: %v", err)
	}

	reader, err := zip.NewReader(bytes.NewReader(payload), int64(len(payload)))
	if err != nil {
		t.Fatalf("zip.NewReader returned error: %v", err)
	}

	files := map[string]string{}
	for _, file := range reader.File {
		rc, err := file.Open()
		if err != nil {
			t.Fatalf("open %s: %v", file.Name, err)
		}
		body, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatalf("read %s: %v", file.Name, err)
		}
		files[file.Name] = string(body)
	}

	for _, name := range []string{"manifest.json", "train.jsonl", "dev.jsonl", "test.jsonl"} {
		if _, ok := files[name]; !ok {
			t.Fatalf("missing %s in dataset zip", name)
		}
	}

	var manifest map[string]interface{}
	if err := json.Unmarshal([]byte(files["manifest.json"]), &manifest); err != nil {
		t.Fatalf("manifest is invalid JSON: %v", err)
	}
	if manifest["total"].(float64) != 3 {
		t.Fatalf("manifest total = %v, want 3", manifest["total"])
	}
	if files["train.jsonl"] == "" || files["dev.jsonl"] == "" || files["test.jsonl"] == "" {
		t.Fatalf("expected all split files to contain one row")
	}
}
