package handlers

import (
	"archive/zip"
	"bytes"
	"io"
	"strings"
	"testing"
	"time"

	"cohere-stt-backend/internal/models"
	"cohere-stt-backend/internal/services"
)

// W08 — tài liệu xuất ra (.docx) phải nói thật về xuất xứ của biên bản.
//
// Lý do: bản in là thứ được gửi đi xa nhất và bị tách khỏi ngữ cảnh giao diện. Một biên bản do AI
// tạo, chưa ai đối chiếu, nếu không ghi rõ trên giấy thì người đọc mặc nhiên coi là đã được kiểm
// chứng — đó là kiểu nói dối tệ nhất vì không còn cách nào nhận ra.

func docxDocumentXML(t *testing.T, data []byte) string {
	t.Helper()
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("docx không phải tệp zip hợp lệ: %v", err)
	}
	for _, file := range reader.File {
		if file.Name != "word/document.xml" {
			continue
		}
		fh, err := file.Open()
		if err != nil {
			t.Fatalf("mở word/document.xml: %v", err)
		}
		defer fh.Close()
		content, err := io.ReadAll(fh)
		if err != nil {
			t.Fatalf("đọc word/document.xml: %v", err)
		}
		return string(content)
	}
	t.Fatal("không tìm thấy word/document.xml trong docx")
	return ""
}

func buildDocxForStatus(t *testing.T, status *services.AISummaryStatus) string {
	t.Helper()
	meeting := &models.Meeting{Title: "Họp kiểm chứng", StartTime: time.Date(2026, 9, 28, 9, 0, 0, 0, time.UTC), Status: "completed"}
	transcript := models.Transcript{MeetingID: 7, Text: "Noi dung bien ban"}
	summary := &services.MeetingAISummary{Overview: "Tong quan", KeyPoints: []string{"y 1"}}
	data, err := buildMeetingDocx(meeting, transcript, summary, status)
	if err != nil {
		t.Fatalf("buildMeetingDocx: %v", err)
	}
	if len(data) < 4 || string(data[:2]) != "PK" {
		t.Fatal("đầu ra không phải zip/docx")
	}
	return docxDocumentXML(t, data)
}

func TestExportDocx_BienBanChuaKiemPhaiNoiRo(t *testing.T) {
	xml := buildDocxForStatus(t, &services.AISummaryStatus{
		SummaryRevision: 1, CurrentRevision: 1, ReviewStatus: services.ReviewStatusUnverified,
	})
	if !strings.Contains(xml, "CHƯA kiểm chứng") {
		t.Fatalf("biên bản chưa kiểm ⇒ tài liệu phải nói rõ:\n%s", xml)
	}
	if strings.Contains(xml, "Trạng thái kiểm: đã kiểm.") {
		t.Fatal("biên bản chưa kiểm KHÔNG được ghi là đã kiểm")
	}
	if !strings.Contains(xml, "Biên bản đọc bản ghi phiên bản #1") {
		t.Fatalf("thiếu dòng phiên bản bản ghi:\n%s", xml)
	}
	if !strings.Contains(xml, "bản ghi hiện tại #1") {
		t.Fatalf("thiếu phiên bản bản ghi hiện tại:\n%s", xml)
	}
}

func TestExportDocx_BienBanDaKiem(t *testing.T) {
	xml := buildDocxForStatus(t, &services.AISummaryStatus{
		SummaryRevision: 2, CurrentRevision: 2, ReviewStatus: services.ReviewStatusVerified,
	})
	if !strings.Contains(xml, "Trạng thái kiểm: đã kiểm.") {
		t.Fatalf("biên bản đã kiểm phải ghi rõ:\n%s", xml)
	}
	if strings.Contains(xml, "CHƯA kiểm chứng") {
		t.Fatal("biên bản đã kiểm không được mang cảnh báo chưa kiểm")
	}
}

// Dữ liệu cũ (trước khi có kiểm chứng) không có trạng thái: phải coi là CHƯA kiểm, không suy đoán
// theo hướng có lợi.
func TestExportDocx_ThieuTrangThaiCoiNhuChuaKiem(t *testing.T) {
	xml := buildDocxForStatus(t, nil)
	if !strings.Contains(xml, "CHƯA kiểm chứng") {
		t.Fatalf("thiếu trạng thái ⇒ phải coi là chưa kiểm:\n%s", xml)
	}
	if strings.Contains(xml, "Biên bản đọc bản ghi phiên bản") {
		t.Fatal("không có số phiên bản thì không được bịa ra dòng phiên bản")
	}
}

func TestExportDocx_BanGhiDaDoiVaTrichDanBiLoai(t *testing.T) {
	xml := buildDocxForStatus(t, &services.AISummaryStatus{
		SummaryRevision: 1, CurrentRevision: 3, Stale: true,
		ReviewStatus: services.ReviewStatusUnverified, RejectedCitations: 2,
	})
	if !strings.Contains(xml, "Bản ghi đã thay đổi sau khi biên bản được tạo") {
		t.Fatalf("biên bản cũ hơn bản ghi ⇒ tài liệu phải cảnh báo:\n%s", xml)
	}
	if !strings.Contains(xml, "2 trích dẫn không tìm thấy trong bản ghi") {
		t.Fatalf("thiếu số trích dẫn bị loại:\n%s", xml)
	}
}

// Xuất xứ phải đứng TRƯỚC nội dung tóm tắt: người đọc cần biết mình đang cầm bản gì trước khi đọc.
func TestExportDocx_XuatXuDungTruocTomTat(t *testing.T) {
	xml := buildDocxForStatus(t, &services.AISummaryStatus{SummaryRevision: 1, CurrentRevision: 1})
	provenance := strings.Index(xml, "CHƯA kiểm chứng")
	summaryHeading := strings.Index(xml, "Tóm tắt")
	if provenance < 0 || summaryHeading < 0 {
		t.Fatalf("thiếu khối xuất xứ hoặc mục tóm tắt:\n%s", xml)
	}
	if provenance > summaryHeading {
		t.Fatal("khối xuất xứ đang nằm SAU mục tóm tắt — người đọc sẽ đọc nội dung trước khi biết nó chưa kiểm")
	}
}
