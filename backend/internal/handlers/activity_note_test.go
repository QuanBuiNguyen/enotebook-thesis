package handlers

import "testing"

// Ba nhánh câu chữ, mỗi nhánh phải nói đúng thứ đang thiếu — không mượn câu của nhánh khác.
func TestActivityNoteText(t *testing.T) {
	cases := []struct {
		days int
		want string
	}{
		{0, "Không có cuộc họp nào trong 7 ngày gần nhất."},
		{1, "Mới có 1 ngày có cuộc họp trong 7 ngày gần nhất, cần 3 ngày để thấy xu hướng."},
		{2, "Mới có 2 ngày có cuộc họp trong 7 ngày gần nhất, cần 3 ngày để thấy xu hướng."},
		{3, ""},
		{7, ""},
	}
	for _, c := range cases {
		if got := activityNoteText(c.days); got != c.want {
			t.Fatalf("%d ngày: được %q, muốn %q", c.days, got, c.want)
		}
	}
}
