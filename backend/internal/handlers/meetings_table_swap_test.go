package handlers

import (
	"os"
	"strings"
	"testing"
)

// Bảng cuộc họp từng "vỡ bố cục" trên trang chủ: mọi dòng dồn hết vào ô đầu tiên.
//
// Nguyên nhân nằm ở HÌNH DẠNG phản hồi, không nằm ở mã dựng dòng:
//
//   - HTMX phân tích mảnh phản hồi bằng DOMParser trong ngữ cảnh body.
//   - Ở ngữ cảnh đó, thẻ thuộc bảng đứng TRẦN (`<tr>`, `<td>`, `<tbody>`) là thẻ sai chỗ nên
//     trình duyệt BỎ ĐI và chỉ giữ nội dung — bảng mất cấu trúc dòng/cột.
//   - Trước đây phản hồi còn mở đầu bằng hai `<div hx-swap-oob>` (vùng đếm + phân trang) rồi
//     mới tới các `<tr>`, nên cả phản hồi chắc chắn rơi vào ngữ cảnh đó.
//
// Cách chữa: trả về MỘT mảnh hợp lệ — vùng đếm, vùng phân trang và cả `<table>` trọn vẹn —
// để vùng đích là một `<div>`. Test này chốt hợp đồng đó; đổi hình dạng phản hồi thì phải
// soi lại DOM thật (số `<tr>` trong `#meetings-table-body`), không chỉ nhìn mã Go.
func TestMeetingsTableRegionContract(t *testing.T) {
	const (
		regionID = "meetings-table-region"
		bodyID   = `id="meetings-table-body"`
	)

	region := meetingsTableRegion(
		meetingsTableChrome("", "", "", "", 1, 20, 10),
		`<tr><td class="td-cell">a</td></tr>`,
	)

	// Bảng phải trọn vẹn: có <table>, <thead>, <tbody> thì trình duyệt mới giữ được dòng.
	for _, want := range []string{"<table", "<thead", "<tbody " + bodyID, "</table>", "</tbody>"} {
		if !strings.Contains(region, want) {
			t.Errorf("mảnh vùng bảng thiếu %s — trình duyệt sẽ bỏ các thẻ dòng/cột", want)
		}
	}
	// Không còn hoán đổi ngoài băng: chèn <div> lên đầu phản hồi chính là thứ làm mất <tr>.
	if strings.Contains(region, "hx-swap-oob") {
		t.Error("mảnh vùng bảng không được dùng hx-swap-oob — đó là nguyên nhân làm mất <tr>")
	}
	// Thứ tự: mọi <tr> phải nằm SAU <table>, tức không có thẻ bảng nào đứng trần trước đó.
	if i, j := strings.Index(region, "<table"), strings.Index(region, "<tr"); i < 0 || j < 0 || j < i {
		t.Errorf("có thẻ <tr> đứng trước <table> (vị trí table=%d, tr=%d)", i, j)
	}
	// Vùng đếm và phân trang vẫn phải có mặt, và đứng trước bảng.
	for _, id := range []string{`id="meetings-count"`, `id="meetings-pagination"`} {
		if !strings.Contains(region, id) {
			t.Errorf("mảnh vùng bảng thiếu %s", id)
		} else if strings.Index(region, id) > strings.Index(region, "<table") {
			t.Errorf("%s phải đứng trước bảng", id)
		}
	}

	// Vùng bảng có ĐÚNG MỘT chủ: trang danh sách /meetings. Từ khi tách vai (Tổng quan chỉ
	// còn số liệu + biểu đồ), Tổng quan KHÔNG được sở hữu vùng này nữa — hai vỏ cùng khai một
	// id là hai đường hoán đổi tranh nhau. Test canh cả hai chiều, không chỉ chiều "có mặt".
	for _, f := range []string{"templates/meetings_page.html", "../../public/index.html"} {
		body := readFile(t, f)
		if !strings.Contains(body, `id="`+regionID+`"`) {
			t.Errorf("%s thiếu vùng đích #%s", f, regionID)
		}
	}
	if dash := readFile(t, "templates/dashboard.html"); strings.Contains(dash, `id="`+regionID+`"`) {
		t.Error("templates/dashboard.html vẫn còn #" + regionID +
			" — Tổng quan không được gánh danh sách (đo: bảng bắt đầu ở y=1047 trong trang 2.049 px)")
	}
	for _, f := range []string{"templates/meetings_page.html", "templates/dashboard.html", "../../public/index.html"} {
		if body := readFile(t, f); strings.Contains(body, `hx-target="#meetings-table-body"`) {
			t.Errorf("%s còn trỏ hoán đổi vào <tbody> — phải trỏ vào #%s", f, regionID)
		}
	}

	// Ghép nối phía trình duyệt: nạp bảng và phân trang đều phải nhắm vùng mới.
	js := readFile(t, "../../public/static/js/app.js")
	if !strings.Contains(js, "'#"+regionID+"'") {
		t.Errorf("app.js chưa nhắm #%s khi nạp lại bảng", regionID)
	}
	if !strings.Contains(js, "closest('#meetings-pagination [data-page]')") {
		t.Error("app.js: nút phân trang phải bắt sự kiện bằng uỷ quyền, không gắn trực tiếp " +
			"(vùng chứa bị thay mới ở mỗi lần nạp bảng)")
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("không đọc được %s: %v", path, err)
	}
	return string(b)
}
