package handlers

import (
	"strings"
	"testing"
	"time"

	"cohere-stt-backend/internal/models"
)

// D5: giờ lưu UTC phải hiện và xuất theo giờ Việt Nam (+07).
func TestVNTimeDisplayAndExportName(t *testing.T) {
	utc := time.Date(2026, 11, 29, 16, 46, 0, 0, time.UTC)
	if got := vnTime(utc).Format("02/01/2006 15:04"); got != "29/11/2026 23:46" {
		t.Fatalf("vnTime = %q, want 29/11/2026 23:46", got)
	}
	late := time.Date(2026, 11, 29, 19, 30, 0, 0, time.UTC) // sang ngày hôm sau ở +07
	if got := vnTime(late).Format("02/01/2006 15:04"); got != "30/11/2026 02:30" {
		t.Fatalf("vnTime qua nửa đêm = %q, want 30/11/2026 02:30", got)
	}
	m := &models.Meeting{Title: "Demo", StartTime: late}
	if got := meetingDocxFilename(m); !strings.HasPrefix(got, "Bien_ban_20261130_0230_") {
		t.Fatalf("tên tệp xuất = %q, want tiền tố Bien_ban_20261130_0230_", got)
	}
}
