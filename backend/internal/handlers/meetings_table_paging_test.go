package handlers

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"cohere-stt-backend/internal/models"
	"cohere-stt-backend/internal/services"

	"github.com/gofiber/fiber/v2"
)

// W09 — kiểm bảng cuộc họp ở tầng HTTP: bộ lọc trạng thái chạy ở SQL, phân trang đúng,
// tham số rác bị kẹp, và vùng đếm/phân trang đi CÙNG mảnh với bảng.
//
// Đây là lớp chứng minh nối dây: nếu handler quên truyền bộ lọc xuống service, hoặc quên
// phát vùng đếm, thì dòng đếm "khớp bộ lọc" trên giao diện sẽ nói sai. Phần hình dạng phản
// hồi (trọn <table>, không hoán đổi ngoài băng) được chốt ở meetings_table_swap_test.go —
// sai hình dạng thì DOM mất <tr>/<td> và cả bảng dồn vào ô đầu tiên.

type tablePagingFixture struct {
	app   *fiber.App
	auth  *services.AuthService
	svc   *services.MeetingService
	owner models.User
}

func newTablePagingFixture(t *testing.T, statuses ...string) *tablePagingFixture {
	t.Helper()
	db := setupHandlerTestDB(t)
	svc := services.NewMeetingService(db)
	auth := services.NewAuthService("w09-table-local")

	f := &tablePagingFixture{svc: svc, auth: auth}
	suffix := strings.TrimPrefix(t.Name(), "Test")
	f.owner = models.User{Username: "w09-table-" + suffix, Role: "member", OrgID: 9591}
	if err := db.Create(&f.owner).Error; err != nil {
		t.Fatalf("tạo người dùng: %v", err)
	}

	for i, status := range statuses {
		title := "w09 bang " + suffix + " " + string(rune('a'+i))
		m, err := svc.CreateMeeting(title, "", time.Now(), time.Now(), f.owner.ID)
		if err != nil {
			t.Fatalf("tạo cuộc họp: %v", err)
		}
		if err := db.Model(&models.Meeting{}).Where("id = ?", m.ID).Update("status", status).Error; err != nil {
			t.Fatalf("đặt trạng thái: %v", err)
		}
	}

	h := NewMeetingHandler(svc, nil, nil, nil, nil, nil)
	f.app = fiber.New()
	f.app.Get("/meetings/table", AuthMiddleware(auth), h.GetMeetingsTable)
	return f
}

func (f *tablePagingFixture) get(t *testing.T, query string) (int, string) {
	t.Helper()
	token, err := f.auth.GenerateToken(f.owner.ID, f.owner.Username, f.owner.Role, f.owner.OrgID)
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	req, err := http.NewRequest("GET", "/meetings/table"+query, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("HX-Request", "true")
	resp, err := f.app.Test(req, -1)
	if err != nil {
		t.Fatalf("GET %s: %v", query, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw)
}

// Bộ lọc trạng thái: chỉ dòng khớp, và dòng đếm nói rõ đang lọc.
func TestMeetingsTable_StatusFilterAndCount(t *testing.T) {
	f := newTablePagingFixture(t, "completed", "completed", "failed")

	code, body := f.get(t, "?status=failed")
	if code != 200 {
		t.Fatalf("phải là 200, nhận %d", code)
	}
	if !strings.Contains(body, "1 cuộc họp khớp bộ lọc") {
		t.Fatalf("dòng đếm phải nói 1 kết quả khớp bộ lọc, nhận: %.200s", body)
	}
	if !strings.Contains(body, "(đang lọc)") {
		t.Fatal("dòng đếm phải nêu rõ đang lọc để không lẫn với số liệu tổng")
	}
	if strings.Contains(body, "hx-swap-oob") {
		t.Fatal("không được dùng hoán đổi ngoài băng: chèn <div> lên đầu phản hồi làm trình " +
			"duyệt bỏ các thẻ <tr>/<td>, cả bảng dồn vào ô đầu tiên")
	}
	if !strings.Contains(body, `<div id="meetings-count"`) || !strings.Contains(body, `<div id="meetings-pagination"`) {
		t.Fatal("phản hồi phải kèm cả vùng đếm kết quả và vùng phân trang")
	}
	// Bám vào THẺ bảng, không bám vào danh sách lớp: bảng cuộc họp nay mang thêm lớp
	// `meetings-table` (ngân sách cột), còn ý của phép thử là "phải có <table> trọn vẹn".
	if !strings.Contains(body, `<table class="tactical`) || !strings.Contains(body, `<tbody id="meetings-table-body">`) {
		t.Fatal("phản hồi phải chứa TRỌN bảng (<table> + <tbody>): thiếu thì trình duyệt bỏ thẻ dòng")
	}
	if i, j := strings.Index(body, "<table"), strings.Index(body, "<tr"); i < 0 || j < i {
		t.Fatal("mọi <tr> phải nằm SAU <table> — không có thẻ bảng nào đứng trần")
	}

	code, all := f.get(t, "")
	if code != 200 || !strings.Contains(all, "3 cuộc họp khớp bộ lọc") {
		t.Fatalf("không lọc phải đếm 3, nhận %d: %.160s", code, all)
	}
	if strings.Contains(all, "(đang lọc)") {
		t.Fatal("không lọc thì không được nói 'đang lọc'")
	}
}

// Phân trang: trang 2 tồn tại khi có nhiều hơn một trang; nút bị vô hiệu ở hai đầu.
func TestMeetingsTable_PaginationBoundsAndNoiseParams(t *testing.T) {
	f := newTablePagingFixture(t, "completed", "completed", "completed", "completed", "completed")

	// per=2 → 5 dòng ⇒ 3 trang.
	_, page1 := f.get(t, "?per=2")
	if !strings.Contains(page1, "Trang 1/3") {
		t.Fatalf("trang 1/3 phải xuất hiện, nhận: %.200s", page1)
	}
	if !strings.Contains(page1, `data-page="2"`) {
		t.Fatal("trang 1 phải có nút tới trang 2")
	}
	if strings.Contains(page1, `data-page="0"`) {
		t.Fatal("trang 1 không được có nút về trang 0")
	}

	_, page2 := f.get(t, "?per=2&page=2")
	if !strings.Contains(page2, "Trang 2/3") {
		t.Fatalf("trang 2/3 phải xuất hiện, nhận: %.200s", page2)
	}
	if !strings.Contains(page2, `data-page="1"`) || !strings.Contains(page2, `data-page="3"`) {
		t.Fatal("trang giữa phải có nút lùi và tiến")
	}

	// Trang vượt quá số trang: kẹp về trang cuối, không lỗi.
	_, far := f.get(t, "?per=2&page=99")
	if !strings.Contains(far, "Trang 3/3") {
		t.Fatalf("trang vượt biên phải kẹp về trang cuối, nhận: %.200s", far)
	}

	// Tham số rác: page=abc, per=9999 → không lỗi, per bị kẹp ≤ 100 (5 dòng ⇒ 1 trang).
	_, junk := f.get(t, "?page=abc&per=9999")
	if !strings.Contains(junk, "5 cuộc họp khớp bộ lọc") {
		t.Fatalf("tham số rác phải bị bỏ qua và vẫn trả đủ dòng, nhận: %.200s", junk)
	}
	if strings.Contains(junk, "Trang 1/") && !strings.Contains(junk, "Trang 1/1") {
		t.Fatalf("với 5 dòng và per bị kẹp, chỉ có một trang, nhận: %.200s", junk)
	}
}

// Bộ lọc trạng thái + phân trang cùng lúc: tổng số là tổng SAU lọc.
func TestMeetingsTable_StatusFilterThenPaging(t *testing.T) {
	f := newTablePagingFixture(t, "completed", "completed", "completed", "failed")

	_, body := f.get(t, "?status=completed&per=2")
	if !strings.Contains(body, "3 cuộc họp khớp bộ lọc") {
		t.Fatalf("tổng phải là 3 (sau lọc), nhận: %.220s", body)
	}
	if !strings.Contains(body, "Trang 1/2") {
		t.Fatalf("3 kết quả với per=2 phải thành 2 trang, nhận: %.220s", body)
	}
}
