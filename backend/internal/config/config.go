package config

import (
	"os"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

type Config struct {
	Port         int
	DatabasePath string
	UploadDir    string
	// AdminBootstrapPassword — mật khẩu cho tài khoản quản trị đầu tiên, lấy từ
	// kênh vận hành. Để trống thì hệ thống sinh mật khẩu ngẫu nhiên và ghi log
	// đúng một lần (W02).
	AdminBootstrapPassword string
	// SecretKey — vật liệu khoá để mã hoá bí mật at rest (ENOTE_SECRET_KEY hoặc
	// ENOTE_SECRET_KEY_FILE). Rỗng = giữ nguyên hành vi cũ (W05).
	SecretKey string
	// TrashRetentionDays — số ngày giữ cuộc họp trong thùng rác trước khi purge
	// theo lịch. 0 (mặc định) = TẮT: không tự xoá dữ liệu cũ khi đơn vị chưa chốt
	// chính sách (W12).
	TrashRetentionDays int
	MaxUploadMB        int
	UploadRateLimit    int
	// W05 (phần còn lại) — giới hạn tần suất và quan sát vận hành.
	// RateLimitEnabled=false (hoặc max<=0) là đường lùi: tắt chặn mà không bỏ
	// scope/auth. LogRequests=false chỉ tắt dòng log mỗi request.
	RateLimitEnabled        bool
	LogInRateLimit          int
	LoginIPRateLimit        int
	LoginRateWindowSeconds  int
	UploadRateWindowSeconds int
	AIRateLimit             int
	AIRateWindowSeconds     int
	LogRequests             bool
	// LogFormat/LogLevel — log có cấu trúc (log/slog): `text` (mặc định, dễ đọc)
	// hoặc `json` (đọc bằng máy); mức `debug|info|warn|error` (mặc định `info`).
	LogFormat string
	LogLevel  string
	// PprofAddr — địa chỉ NGHE RIÊNG cho hồ sơ hiệu năng (`net/http/pprof`).
	// Mặc định RỖNG = tắt. Bật bằng PPROF_ADDR=127.0.0.1:6060 và chỉ nên nghe
	// trong máy: cổng này KHÔNG đi qua nginx, không có xác thực nào.
	PprofAddr string
	// W05 (phần còn lại) — hàng đợi tác vụ nền có trần (xử lý audio/AI, dọn file).
	// JobQueueConcurrency: số việc CHẠY ĐỒNG THỜI. JobQueuePending: số việc được
	// phép CHỜ (0 = chỉ nhận khi có worker rảnh ngay). JobQueueMaxAttempts: tổng số
	// lần thử cho một việc. JobQueueJobTimeoutSeconds: trần thời gian MỘT lần thử.
	// JobQueueWaitMS: thời gian chờ tối đa khi gửi việc (0 = không chờ).
	JobQueueConcurrency        int
	JobQueuePending            int
	JobQueueMaxAttempts        int
	JobQueueRetryBaseMS        int
	JobQueueJobTimeoutSeconds  int
	JobQueueWaitMS             int
	JobQueueMaintenanceEnabled bool
	JobQueueMaintenanceHours   int
	// W09 — route UI (deep link/reload). Tắt = mọi URL UI quay về "/" như trước.
	UIRoutesEnabled         bool
	STTServiceURL           string
	STTWSURL                string
	STTUseSecure            bool
	ServerHost              string
	JWTSecret               string
	AllowedOrigins          string
	AIBaseURL               string
	AIAPIKey                string
	AIModel                 string
	ChromaURL               string
	ChromaCollection        string
	ChromaTenant            string
	ChromaDatabase          string
	ChromaToken             string
	TranslationServiceURL   string
	TranslationServiceToken string
	// PUBLIC STT — một đầu API cho hệ thống ngoài (crawl). LLM chỉ dùng để thêm dấu câu.
	PublicSTTLLMURL   string
	PublicSTTLLMKey   string
	PublicSTTLLMModel string
}

func LoadConfig() *Config {
	// Load .env files if they exist. The backend is often started from backend/,
	// while docker/windows launchers keep shared config at the repo root.
	// .env là tuỳ chọn (biến môi trường thật vẫn thắng): thiếu tệp không phải lỗi.
	_ = godotenv.Load(".env", "../.env")
	if aiEnvFile := firstEnv("AI_ENV_FILE", "OPENGATEWAY_ENV_FILE"); aiEnvFile != "" {
		_ = godotenv.Load(aiEnvFile)
	}

	port := 8080
	if p := os.Getenv("PORT"); p != "" {
		if parsed, err := strconv.Atoi(p); err == nil {
			port = parsed
		}
	}

	dbPath := getEnv("DATABASE_PATH", "enotebook.db")
	uploadDir := getEnv("UPLOAD_DIR", "./uploads")
	maxUploadMB := getEnvInt("MAX_UPLOAD_MB", 200)
	uploadRateLimit := getEnvInt("UPLOAD_RATE_LIMIT", 20)
	// W05: giới hạn đăng nhập, upload, tác vụ AI + công tắc tắt toàn bộ.
	rateLimitEnabled := getEnvBool("RATE_LIMIT_ENABLED", true)
	loginRateLimit := getEnvInt("LOGIN_RATE_LIMIT", 10)
	loginIPRateLimit := getEnvInt("LOGIN_IP_RATE_LIMIT", 30)
	loginRateWindow := getEnvInt("LOGIN_RATE_WINDOW_SECONDS", 300)
	uploadRateWindow := getEnvInt("UPLOAD_RATE_WINDOW_SECONDS", 60)
	aiRateLimit := getEnvInt("AI_RATE_LIMIT", 6)
	aiRateWindow := getEnvInt("AI_RATE_WINDOW_SECONDS", 60)
	logRequests := getEnvBool("LOG_REQUESTS", true)
	// W05 (phần còn lại) — trần cho hàng đợi tác vụ nền. Mặc định bảo thủ cho một
	// máy dùng chung GPU (ASR + LLM): 4 việc chạy song song, 64 việc chờ, 2 lần
	// thử/việc, mỗi lần thử tối đa 15 phút, gửi việc chờ tối đa 2 giây.
	jobQueueConcurrency := getEnvInt("JOB_QUEUE_CONCURRENCY", 4)
	jobQueuePending := getEnvInt("JOB_QUEUE_PENDING", 64)
	jobQueueMaxAttempts := getEnvInt("JOB_QUEUE_MAX_ATTEMPTS", 2)
	jobQueueRetryBaseMS := getEnvInt("JOB_QUEUE_RETRY_BASE_MS", 500)
	jobQueueJobTimeoutSeconds := getEnvInt("JOB_QUEUE_JOB_TIMEOUT_SECONDS", 900)
	jobQueueWaitMS := getEnvInt("JOB_QUEUE_WAIT_MS", 2000)
	jobQueueMaintenanceEnabled := getEnvBool("JOB_QUEUE_MAINTENANCE_ENABLED", true)
	jobQueueMaintenanceHours := getEnvInt("JOB_QUEUE_MAINTENANCE_HOURS", 24)
	uiRoutesEnabled := getEnvBool("UI_ROUTES_ENABLED", true)
	jwtSecret := getEnv("JWT_SECRET", "your-secret-key-change-in-production")
	allowedOrigins := getEnv("ALLOWED_ORIGINS", "*")
	aiBaseURL := firstEnvWithDefault("https://opengateway.gitlawb.com/v1/chat/completions", "AI_BASE_URL", "OPENGATEWAY_URL")
	aiAPIKey := firstEnv("AI_API_KEY", "OPENGATEWAY_KEY")
	aiModel := firstEnvWithDefault("mimo-v2.5-pro", "AI_MODEL", "OPENGATEWAY_MODEL")
	chromaURL := strings.TrimSuffix(getEnv("CHROMA_URL", ""), "/")
	chromaCollection := getEnv("SPEAKER_MEMORY_COLLECTION", "speaker_embeddings")
	chromaTenant := getEnv("CHROMA_TENANT", "default_tenant")
	chromaDatabase := getEnv("CHROMA_DATABASE", "default_database")
	chromaToken := getEnv("CHROMA_TOKEN", "")
	// Một đầu API cho hệ thống ngoài: LLM thêm dấu câu. Mặc định trỏ LLM nội bộ (Qwen 9B AWQ).
	publicSTTLLMURL := getEnv("PUBLIC_STT_LLM_URL", "http://enotebook-llm:8000/v1")
	publicSTTLLMKey := getEnv("PUBLIC_STT_LLM_KEY", aiAPIKey)
	publicSTTLLMModel := getEnv("PUBLIC_STT_LLM_MODEL", "enotebook-local")

	translationServiceURL := getEnv("TRANSLATION_SERVICE_URL", "")
	translationServiceToken := getEnv("TRANSLATION_SERVICE_TOKEN", "")

	sttURL := getEnv("STT_SERVICE_URL", "http://localhost:2001")
	sttURL = strings.TrimSuffix(sttURL, "/")
	sttUseSecure := strings.HasPrefix(sttURL, "https://")
	sttWSURL := buildWSURL(sttURL)

	serverHost := getEnv("SERVER_HOST", "0.0.0.0")

	return &Config{
		Port:                       port,
		DatabasePath:               dbPath,
		UploadDir:                  uploadDir,
		AdminBootstrapPassword:     getEnv("ADMIN_BOOTSTRAP_PASSWORD", ""),
		SecretKey:                  secretKeyValue(),
		TrashRetentionDays:         getEnvInt("TRASH_RETENTION_DAYS", 0),
		MaxUploadMB:                maxUploadMB,
		UploadRateLimit:            uploadRateLimit,
		RateLimitEnabled:           rateLimitEnabled,
		LogInRateLimit:             loginRateLimit,
		LoginIPRateLimit:           loginIPRateLimit,
		LoginRateWindowSeconds:     loginRateWindow,
		UploadRateWindowSeconds:    uploadRateWindow,
		AIRateLimit:                aiRateLimit,
		AIRateWindowSeconds:        aiRateWindow,
		LogRequests:                logRequests,
		LogFormat:                  getEnv("LOG_FORMAT", "text"),
		LogLevel:                   getEnv("LOG_LEVEL", "info"),
		PprofAddr:                  getEnv("PPROF_ADDR", ""),
		JobQueueConcurrency:        jobQueueConcurrency,
		JobQueuePending:            jobQueuePending,
		JobQueueMaxAttempts:        jobQueueMaxAttempts,
		JobQueueRetryBaseMS:        jobQueueRetryBaseMS,
		JobQueueJobTimeoutSeconds:  jobQueueJobTimeoutSeconds,
		JobQueueWaitMS:             jobQueueWaitMS,
		JobQueueMaintenanceEnabled: jobQueueMaintenanceEnabled,
		JobQueueMaintenanceHours:   jobQueueMaintenanceHours,
		UIRoutesEnabled:            uiRoutesEnabled,
		STTServiceURL:              sttURL,
		STTWSURL:                   sttWSURL,
		STTUseSecure:               sttUseSecure,
		ServerHost:                 serverHost,
		JWTSecret:                  jwtSecret,
		AllowedOrigins:             allowedOrigins,
		AIBaseURL:                  aiBaseURL,
		AIAPIKey:                   aiAPIKey,
		AIModel:                    aiModel,
		ChromaURL:                  chromaURL,
		ChromaCollection:           chromaCollection,
		ChromaTenant:               chromaTenant,
		ChromaDatabase:             chromaDatabase,
		ChromaToken:                chromaToken,
		TranslationServiceURL:      translationServiceURL,
		TranslationServiceToken:    translationServiceToken,
		PublicSTTLLMURL:            publicSTTLLMURL,
		PublicSTTLLMKey:            publicSTTLLMKey,
		PublicSTTLLMModel:          publicSTTLLMModel,
	}
}

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

// secretKeyValue đọc khoá bí mật: ưu tiên ENOTE_SECRET_KEY_FILE (khuyến nghị cho
// vận hành — file quyền 600 ngoài repo), sau đó tới ENOTE_SECRET_KEY.
func secretKeyValue() string {
	if path := strings.TrimSpace(os.Getenv("ENOTE_SECRET_KEY_FILE")); path != "" {
		if data, err := os.ReadFile(path); err == nil && strings.TrimSpace(string(data)) != "" {
			return "file:" + path
		}
	}
	return getEnv("ENOTE_SECRET_KEY", "")
}

func firstEnv(keys ...string) string {
	for _, key := range keys {
		if value := os.Getenv(key); value != "" {
			return value
		}
	}
	return ""
}

func firstEnvWithDefault(defaultValue string, keys ...string) string {
	if value := firstEnv(keys...); value != "" {
		return value
	}
	return defaultValue
}

func getEnvBool(key string, defaultValue bool) bool {
	raw, err := os.LookupEnv(key)
	if !err {
		return defaultValue
	}
	raw = strings.TrimSpace(strings.ToLower(raw))
	switch raw {
	case "1", "true", "yes", "on", "bật":
		return true
	case "0", "false", "no", "off", "tắt":
		return false
	default:
		return defaultValue
	}
}

func getEnvInt(key string, defaultValue int) int {
	if value := os.Getenv(key); value != "" {
		if parsed, err := strconv.Atoi(value); err == nil {
			return parsed
		}
	}
	return defaultValue
}

func buildWSURL(httpURL string) string {
	ws := httpURL
	ws = strings.Replace(ws, "https://", "wss://", 1)
	ws = strings.Replace(ws, "http://", "ws://", 1)
	return ws
}
