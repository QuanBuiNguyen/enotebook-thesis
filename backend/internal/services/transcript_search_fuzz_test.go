package services

import (
	"strings"
	"sync"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

// fuzzFTS mở MỘT cơ sở dữ liệu FTS5 trong bộ nhớ cho cả tiến trình fuzz. Mở lại
// mỗi lần lặp thì chậm hàng trăm lần mà không kiểm thêm được gì.
var fuzzFTS = sync.OnceValues(func() (*gorm.DB, error) {
	db, err := gorm.Open(sqlite.Open("file:fuzzfts?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		return nil, err
	}
	if err := db.Exec(`CREATE VIRTUAL TABLE transcripts_fts USING fts5(meeting_id, body, tokenize='unicode61')`).Error; err != nil {
		return nil, err
	}
	// Nội dung có cả chữ tiếng Việt và các từ khoá cú pháp FTS5 để nếu biểu thức bị
	// hiểu thành toán tử (thay vì phrase) thì kết quả sẽ khác đi.
	if err := db.Exec(`INSERT INTO transcripts_fts(meeting_id, body) VALUES (1, 'họp giao ban đầu tuần: OR AND NOT NEAR *')`).Error; err != nil {
		return nil, err
	}
	return db, nil
})

// FuzzFTSSearchQuery kiểm ba tính chất của chuỗi người dùng gõ trên TÌM KIẾM:
//  1. Biểu thức FTS5 sinh ra luôn đóng/mở đúng (số nháy kép chẵn) — nếu lẻ thì
//     FTS5 báo "unterminated string" và người dùng nhận 500.
//  2. FTS5 THẬT (cùng driver với production) chấp nhận biểu thức đó — bắt được
//     mọi trường hợp "syntax error" mà suy luận bằng mắt không thấy.
//  3. Ghép mốc thời gian không panic (trước đây là `strings.Fields(q)[0]`).
//
// Chạy nhanh trong `go test` (chỉ seed), đào sâu bằng:
//
//	go test ./internal/services -run '^$' -fuzz '^FuzzFTSSearchQuery$' -fuzztime 60s
func FuzzFTSSearchQuery(f *testing.F) {
	seeds := []string{
		"họp",
		"giao ban",
		`"`,
		`""`,
		`"""`,
		`a"b`,
		`"họp" OR "khác"`,
		`NEAR(a b, 5)`,
		`col:value`,
		`*`,
		`str*`,
		`-`,
		`AND`,
		`OR OR OR`,
		`()`,
		`^abc$`,
		`{a b}`,
		"họp\nban\tđầu",
		`họp\u0000ban`,
		`🙂🙂`,
		`\`,
		`'`,
		`%`,
		`100%`,
		strings.Repeat("từ ", 400),
		strings.Repeat(`"`, 40),
	}
	for _, s := range seeds {
		f.Add(s)
	}

	db, err := fuzzFTS()
	if err != nil {
		f.Fatalf("không mở được FTS5 trong bộ nhớ: %v", err)
	}

	f.Fuzz(func(t *testing.T, raw string) {
		query := strings.TrimSpace(raw)
		if query == "" {
			return // đường tìm kiếm thoát sớm ở chỗ này
		}
		match := ftsMatchExpression(query)

		// (1) Bất biến cú pháp.
		if n := strings.Count(match, `"`); n%2 != 0 {
			t.Fatalf("số nháy kép LẺ (%d) — chuỗi FTS5 bị hở với %q", n, query)
		}
		if !strings.HasPrefix(match, `"`) || !strings.HasSuffix(match, `"`) {
			t.Fatalf("biểu thức không được bọc nháy kép: %q từ %q", match, query)
		}

		// (2) FTS5 thật phải chấp nhận — đây là chỗ bắt lỗi cú pháp.
		var hit []ftsRow
		if err := db.Raw(`SELECT meeting_id FROM transcripts_fts WHERE transcripts_fts MATCH ? LIMIT 1`, match).
			Scan(&hit).Error; err != nil {
			t.Fatalf("FTS5 TỪ CHỐI biểu thức sinh ra từ %q (%q): %v", query, match, err)
		}

		// (3) Không panic khi ghép mốc thời gian.
		_ = timestampOfMatch(`[{"text":"họp giao ban","start":1.5}]`, query)
	})
}

// TestFTSSearch_NastyInputsNeverError giữ những đầu vào khó chịu chạy trong CI
// (không cần -fuzz), phòng khi ai đó đổi cách thoát nháy kép.
func TestFTSSearch_NastyInputsNeverError(t *testing.T) {
	db, err := fuzzFTS()
	if err != nil {
		t.Fatalf("không mở được FTS5 trong bộ nhớ: %v", err)
	}
	inputs := []string{
		`"`, `""`, `a"b`, `"a b"`, `AND`, `OR`, `NOT`, `NEAR(`, `*`, `abc*`, `-abc`,
		`col:val`, `()`, `^`, `{}`, `họp`, `100%`, `a\b`, `'`, `\`, "\x00", "\x00\x00", `""`, `""""`, `" "`, "🙂",
	}
	for _, in := range inputs {
		match := ftsMatchExpression(in)
		var hit []ftsRow
		if err := db.Raw(`SELECT meeting_id FROM transcripts_fts WHERE transcripts_fts MATCH ? LIMIT 1`, match).
			Scan(&hit).Error; err != nil {
			t.Errorf("%q → %q bị FTS5 từ chối: %v", in, match, err)
		}
	}
}
