package handlers

import "testing"

// Hai biểu đồ không cùng điều kiện: cột trạng thái sống từ cuộc họp đầu tiên,
// đường hoạt động cần ≥5 NGÀY có cuộc họp (đơn vị là ngày, không phải cuộc họp).
func TestDashboardChartVisibility(t *testing.T) {
	cases := []struct {
		name                       string
		total, activeDays          int
		wantGrid, wantEmpty        string
		wantActivity, wantNote     string
	}{
		{"chưa có gì", 0, 0, "hidden", "", "hidden", "hidden"},
		{"1 cuộc họp, 1 ngày", 1, 1, "", "hidden", "hidden", ""},
		{"19 cuộc họp, 3 ngày", 19, 3, "", "hidden", "", "hidden"},
		{"19 cuộc họp, 2 ngày", 19, 2, "", "hidden", "hidden", ""},
		{"113 cuộc họp, 7 ngày", 113, 7, "", "hidden", "", "hidden"},
	}
	for _, c := range cases {
		grid, empty, activity, note := dashboardChartVisibility(c.total, c.activeDays)
		if grid != c.wantGrid || empty != c.wantEmpty || activity != c.wantActivity || note != c.wantNote {
			t.Fatalf("%s: được (%q,%q,%q,%q)", c.name, grid, empty, activity, note)
		}
	}
}
