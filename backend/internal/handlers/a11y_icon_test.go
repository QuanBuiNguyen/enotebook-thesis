package handlers

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// W10 — chốt bằng test: KHÔNG được có phần tử bấm được mà chỉ có biểu tượng và không có tên đọc được.
//
// Vì sao là test chứ không phải việc làm một lần: đây là loại lỗi quay lại rất nhanh — mỗi lần thêm
// một nút biểu tượng mới là một lần có thể quên tên. Test quét chính mã nguồn nên nút mới thêm vào
// sẽ bị chặn ngay, kèm số dòng để sửa.
//
// Không kiểm bằng cách chạy trình duyệt: quét mã nguồn là đủ và chạy được trong `go test ./...`.

var (
	interactiveRE = regexp.MustCompile(`(?s)<(button|a)\b([^>]*)>(.*?)</(?:button|a)>`)
	tagInnerRE    = regexp.MustCompile(`<[^>]+>`)
	iconTagRE     = regexp.MustCompile(`<i\b[^>]*>`)
)

// a11ySources — mọi nơi sinh ra HTML cho người dùng: template, mã handler, vỏ tĩnh và JS.
func a11ySources(t *testing.T) []string {
	t.Helper()
	var paths []string
	goFiles, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("quét mã handler: %v", err)
	}
	for _, path := range goFiles {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		paths = append(paths, path)
	}
	for _, pattern := range []string{"templates/*.html", "../../public/index.html", "../../public/static/js/app.js"} {
		matches, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatalf("quét %s: %v", pattern, err)
		}
		paths = append(paths, matches...)
	}
	if len(paths) < 8 {
		t.Fatalf("quét được quá ít tệp (%d) — đường dẫn tương đối có thể đã sai", len(paths))
	}
	return paths
}

func TestIconOnlyControlsHaveAccessibleNames(t *testing.T) {
	checked := 0
	var offenders []string

	for _, path := range a11ySources(t) {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("đọc %s: %v", path, err)
		}
		content := string(raw)
		for _, match := range interactiveRE.FindAllStringSubmatchIndex(content, -1) {
			attrs := content[match[4]:match[5]]
			inner := content[match[6]:match[7]]
			if strings.TrimSpace(tagInnerRE.ReplaceAllString(inner, "")) != "" {
				continue // có chữ nên đã có tên
			}
			if !iconTagRE.MatchString(inner) {
				continue // không phải nút biểu tượng
			}
			checked++
			if strings.Contains(attrs, "aria-label") || strings.Contains(attrs, "title=") {
				continue
			}
			line := strings.Count(content[:match[0]], "\n") + 1
			icon := iconTagRE.FindString(inner)
			offenders = append(offenders, filepath.Base(path)+":"+strconv.Itoa(line)+"  "+icon)
		}
	}

	if checked == 0 {
		t.Fatal("không tìm thấy nút chỉ có biểu tượng nào — test có thể đã quét sai tệp")
	}
	if len(offenders) > 0 {
		t.Fatalf("nút chỉ có biểu tượng mà KHÔNG có tên đọc được (aria-label/title):\n%s\n"+
			"người dùng trình đọc màn hình chỉ nghe thấy \"button\" trống nghĩa",
			strings.Join(offenders, "\n"))
	}
	t.Logf("đã kiểm %d nút chỉ có biểu tượng, tất cả đều có tên đọc được", checked)
}

func TestDecorativeIconsAreHiddenFromScreenReaders(t *testing.T) {
	// Biểu tượng trang trí (không mang thông tin) phải ẩn khỏi trình đọc màn hình, trừ khi nó là
	// nguồn thông tin duy nhất — trường hợp đó phải có aria-label/title trên phần tử chứa nó.
	missing := 0
	for _, path := range a11ySources(t) {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("đọc %s: %v", path, err)
		}
		content := string(raw)
		for _, icon := range iconTagRE.FindAllString(content, -1) {
			if !strings.Contains(icon, "aria-hidden") {
				missing++
			}
		}
	}
	if missing > 0 {
		t.Fatalf("còn %d biểu tượng <i> thiếu aria-hidden=\"true\"", missing)
	}
}
