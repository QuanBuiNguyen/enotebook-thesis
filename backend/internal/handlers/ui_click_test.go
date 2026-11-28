package handlers

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cohere-stt-backend/internal/models"

	"github.com/gofiber/fiber/v2"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

// Bảng đếm lượt bấm là dụng cụ TẠM: nghiệm thu của nó là "ngày thứ 8 không còn ghi".
// Bài này kiểm đúng nhánh đó, trên CSDL thật (tệp tạm), không phải bằng cách đọc mã.
func TestUIClickStopsAfterWindow(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "click.db")), &gorm.Config{})
	if err != nil {
		t.Fatalf("mở sqlite: %v", err)
	}
	if err := db.AutoMigrate(&models.UIClickStat{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	// Windows: t.TempDir() dọn thư mục TRƯỚC khi kết thúc test, mà tệp sqlite còn mở thì
	// không xoá được — phải đóng kết nối trước (defer chạy trước cleanup của TempDir).
	if sqldb, err := db.DB(); err == nil {
		defer sqldb.Close()
	}
	h := &MeetingHandler{db: db}
	app := fiber.New()
	app.Post("/api/ui/click", h.RecordUIClick)

	post := func(key string) int {
		req := httptest.NewRequest("POST", "/api/ui/click", strings.NewReader(`{"key":"`+key+`"}`))
		req.Header.Set("Content-Type", "application/json")
		res, err := app.Test(req)
		if err != nil {
			t.Fatalf("gọi endpoint: %v", err)
		}
		return res.StatusCode
	}

	// Trong hạn: ghi được, và hai lần bấm cùng khoá cộng dồn vào MỘT hàng.
	saved := ClickLogUntil
	ClickLogUntil = time.Now().Add(time.Hour)
	if code := post("detail.view.chunks"); code != 204 {
		t.Fatalf("trong hạn phải trả 204, nhận %d", code)
	}
	post("detail.view.chunks")
	var row models.UIClickStat
	if err := db.First(&row, "button_key = ?", "detail.view.chunks").Error; err != nil {
		t.Fatalf("không có hàng đếm: %v", err)
	}
	if row.Count != 2 {
		t.Fatalf("đếm sai: %d (mong 2)", row.Count)
	}
	var n int64
	db.Model(&models.UIClickStat{}).Count(&n)
	if n != 1 {
		t.Fatalf("phải gộp vào 1 hàng, đang có %d", n)
	}

	// Ngày thứ 8: quá hạn thì KHÔNG ghi nữa và trả 410 để giao diện tự thôi gửi.
	ClickLogUntil = time.Now().Add(-time.Second)
	if code := post("detail.doc.bold"); code != 410 {
		t.Fatalf("quá hạn phải trả 410, nhận %d", code)
	}
	var after int64
	db.Model(&models.UIClickStat{}).Count(&after)
	if after != 1 {
		t.Fatalf("quá hạn mà vẫn ghi: %d hàng", after)
	}

	// Giao diện dựa vào đúng một dấu hiệu: 410 + disabled=true.
	app2 := fiber.New()
	app2.Post("/api/ui/click", h.RecordUIClick)
	req := httptest.NewRequest("POST", "/api/ui/click", strings.NewReader(`{"key":"x"}`))
	req.Header.Set("Content-Type", "application/json")
	res, _ := app2.Test(req)
	var body map[string]any
	_ = json.NewDecoder(res.Body).Decode(&body)
	if body["disabled"] != true {
		t.Fatalf("410 phải kèm disabled=true, nhận %v", body)
	}

	ClickLogUntil = saved
}
