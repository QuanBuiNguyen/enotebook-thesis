package handlers

import "time"

// vnLoc — múi giờ hiển thị và xuất tệp (D5). CSDL vẫn lưu UTC; chỉ đổi lúc định dạng,
// vì giá trị đọc từ SQLite mang múi UTC nên đặt TZ cho container không đủ.
var vnLoc = func() *time.Location {
	if l, err := time.LoadLocation("Asia/Ho_Chi_Minh"); err == nil {
		return l
	}
	return time.FixedZone("ICT", 7*3600)
}()

func vnTime(t time.Time) time.Time { return t.In(vnLoc) }
