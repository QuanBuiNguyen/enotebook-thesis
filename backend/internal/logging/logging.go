// Package logging — cấu hình log có cấu trúc (log/slog) cho toàn tiến trình.
//
// Vì sao: trước đây mọi dòng log đi qua `log.Printf` của thư viện chuẩn — chỉ có
// mốc thời gian, không có mức, không đọc được bằng máy. Nay `slog` là đầu ra
// chính, và `log` của thư viện chuẩn được nối vào cùng đầu ra (kèm
// `source=stdlog`) nên KHÔNG phải sửa hàng trăm chỗ gọi cũ.
//
// Biến môi trường: `LOG_FORMAT` = `text` (mặc định, dễ đọc) hoặc `json` (cho máy);
// `LOG_LEVEL` = `debug|info|warn|error` (mặc định `info`).
package logging

import (
	"context"
	"io"
	"log"
	"log/slog"
	"os"
	"strings"
)

// ParseLevel — chuyển chuỗi cấu hình thành mức slog; giá trị lạ thì về `info`
// (không bao giờ làm chết tiến trình vì một biến môi trường gõ sai).
func ParseLevel(value string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// ParseFormat — `json` (không phân biệt hoa/thường) hay còn lại là `text`.
func ParseFormat(value string) string {
	if strings.EqualFold(strings.TrimSpace(value), "json") {
		return "json"
	}
	return "text"
}

// Setup — đặt đầu ra cho slog và nối `log` của thư viện chuẩn vào đó.
// Trả về logger đã dựng để chỗ gọi dùng lại (không cần lấy từ slog.Default).
func Setup(format, level string) *slog.Logger {
	return SetupWith(os.Stdout, format, level)
}

// SetupWith — như Setup nhưng chỉ định đầu ra (dùng cho test).
func SetupWith(out io.Writer, format, level string) *slog.Logger {
	opts := &slog.HandlerOptions{Level: ParseLevel(level)}
	var handler slog.Handler
	if ParseFormat(format) == "json" {
		handler = slog.NewJSONHandler(out, opts)
	} else {
		handler = slog.NewTextHandler(out, opts)
	}
	logger := slog.New(handler)
	slog.SetDefault(logger)

	// Nối thư viện chuẩn: bỏ mốc thời gian riêng của `log` (slog đã có) để không
	// lặp, và giữ NGUYÊN văn thông điệp tiếng Việt đang có.
	log.SetFlags(0)
	log.SetOutput(stdlogWriter{logger: logger})
	return logger
}

// stdlogWriter — cầu nối `log.Printf` cũ sang slog. Mức luôn là INFO: đoán mức từ
// chữ tiếng Việt ("lỗi", "thất bại") là phán đoán sai hay đúng nửa vời; chỗ nào
// cần mức thì gọi thẳng slog.
type stdlogWriter struct{ logger *slog.Logger }

func (w stdlogWriter) Write(p []byte) (int, error) {
	msg := strings.TrimRight(string(p), "\r\n")
	w.logger.Log(context.Background(), slog.LevelInfo, msg, slog.String("source", "stdlog"))
	return len(p), nil
}
