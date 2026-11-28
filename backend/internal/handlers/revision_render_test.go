package handlers

import (
	"strings"
	"testing"

	"cohere-stt-backend/internal/services"
)

// W08 — giao diện lịch sử/so sánh phiên bản.
//
// Gate: nội dung do mô hình sinh phải được escape (bản ghi là dữ liệu người dùng
// và model sinh ra, không phải HTML); thiếu ảnh chụp phải nói thẳng; cờ "thay cả
// khối" và "bị cắt" phải hiện cho người đọc.

func TestRenderRevisionListHTML_NoRevisionsSpeaksPlainly(t *testing.T) {
	out := renderRevisionListHTML(7, nil)
	if !strings.Contains(out, "Chưa có phiên bản bản ghi nào") {
		t.Fatalf("phải nói thẳng là chưa có phiên bản: %s", out)
	}
	if strings.Contains(out, "<table") {
		t.Fatal("chưa có phiên bản thì không được dựng bảng rỗng")
	}
}

func TestRenderRevisionListHTML_MarksCurrentAndMissingSnapshot(t *testing.T) {
	revisions := []services.RevisionInfo{
		{Revision: 3, Source: services.RevisionSourceCorrection, SegmentCount: 12, HasSnapshot: true, IsCurrent: true},
		{Revision: 2, Source: services.RevisionSourceASR, SegmentCount: 10, HasSnapshot: true},
		{Revision: 1, Source: services.RevisionSourceImport, SegmentCount: 9, HasSnapshot: false},
	}
	out := renderRevisionListHTML(42, revisions)

	if !strings.Contains(out, "hiện tại") {
		t.Fatal("phải đánh dấu phiên bản hiện tại")
	}
	if !strings.Contains(out, "không có (bản cũ)") {
		t.Fatal("phiên bản thiếu ảnh chụp phải được nói rõ là không có ảnh chụp")
	}
	for _, want := range []string{"sửa tay", "máy nhận dạng", "nhập vào"} {
		if !strings.Contains(out, want) {
			t.Fatalf("thiếu nhãn nguồn %q", want)
		}
	}
	if !strings.Contains(out, `hx-get="/api/meetings/42/revisions/diff"`) {
		t.Fatal("ô so sánh phải trỏ đúng tuyến so sánh của cuộc họp")
	}
	// Mặc định: từ phiên bản áp chót đến phiên bản mới nhất.
	if !strings.Contains(out, `<option value="2" selected>`) || !strings.Contains(out, `<option value="3" selected>`) {
		t.Fatalf("mặc định chọn sai cặp phiên bản: %s", out)
	}
}

func TestRenderRevisionDiffHTML_MissingSnapshotNeverDrawsDiff(t *testing.T) {
	diff := &services.RevisionDiff{From: 1, To: 2, MissingFrom: true,
		Lines: []services.DiffLine{{Type: "add", Text: "không được hiện"}}}
	out := renderRevisionDiffHTML(diff)
	if !strings.Contains(out, "Không so sánh được nội dung") || !strings.Contains(out, "#1") {
		t.Fatalf("phải nói rõ phiên bản nào thiếu ảnh chụp: %s", out)
	}
	if strings.Contains(out, "không được hiện") {
		t.Fatal("thiếu ảnh chụp thì tuyệt đối không được vẽ diff")
	}
	if strings.Contains(out, "revdiff-body") {
		t.Fatal("thiếu ảnh chụp thì không được dựng khung diff")
	}
}

func TestRenderRevisionDiffHTML_ShowsCountsAndFlags(t *testing.T) {
	diff := &services.RevisionDiff{From: 1, To: 2, FromSource: services.RevisionSourceASR,
		ToSource: services.RevisionSourceCorrection, AddedLines: 1, RemovedLines: 1,
		Truncated: true, LargeChange: true,
		Lines: []services.DiffLine{
			{Type: "del", Text: "câu cũ"},
			{Type: "add", Text: "câu mới", Words: []services.DiffWord{{Text: "câu", Type: "same"}, {Text: "mới", Type: "add"}}},
		}}
	out := renderRevisionDiffHTML(diff)
	if !strings.Contains(out, "thêm 1 dòng") || !strings.Contains(out, "bỏ 1 dòng") {
		t.Fatalf("thiếu số liệu thêm/bỏ: %s", out)
	}
	if !strings.Contains(out, "ảnh chụp bị cắt bớt") {
		t.Fatal("ảnh chụp bị cắt phải hiện cho người đọc")
	}
	if !strings.Contains(out, "thay cả khối") {
		t.Fatal("thay đổi quá lớn phải được nói rõ là thay cả khối")
	}
	if !strings.Contains(out, `<ins class="revdiff-w-add">mới</ins>`) {
		t.Fatalf("từ mới phải được tô sáng: %s", out)
	}
	if !strings.Contains(out, "revdiff-del") || !strings.Contains(out, "revdiff-add") {
		t.Fatal("phải phân biệt dòng xoá và dòng thêm")
	}
}

func TestRenderRevisionDiffHTML_EscapesModelContent(t *testing.T) {
	diff := &services.RevisionDiff{From: 1, To: 2, AddedLines: 2, RemovedLines: 1,
		Lines: []services.DiffLine{
			{Type: "add", Text: `<script>alert(1)</script>`},
			{Type: "del", Text: `an toàn`},
			{Type: "add", Text: "từ nguy hiểm", Words: []services.DiffWord{{Text: `<img src=x onerror=alert(1)>`, Type: "add"}}},
		}}
	out := renderRevisionDiffHTML(diff)
	if strings.Contains(out, "<script") {
		t.Fatalf("nội dung phải được escape, không được để thẻ script: %s", out)
	}
	if strings.Contains(out, "<img") {
		t.Fatalf("nội dung phải được escape, không được để thẻ img: %s", out)
	}
	if !strings.Contains(out, "&lt;script&gt;") {
		t.Fatal("nội dung escape phải hiện dạng văn bản cho người đọc")
	}
}

func TestRenderRevisionDiffHTML_SharedContentNote(t *testing.T) {
	diff := &services.RevisionDiff{From: 1, To: 2, Lines: []services.DiffLine{{Type: "same", Text: "giống"}}}
	out := renderRevisionDiffHTML(diff)
	if !strings.Contains(out, "giống hệt nhau") {
		t.Fatalf("không có khác biệt thì phải nói thẳng là giống hệt nhau: %s", out)
	}
}
