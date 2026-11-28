# 🚀 E-Notebook Backend (Go v3)

Backend hiệu năng cao, Docker-native, Ubuntu-native.

## 🛠️ Requirements

- Go 1.21 trở lên
- Không cần CGO/GCC (đã dùng Pure Go SQLite driver)

## 📥 Setup

```bash
# 1. Tải dependencies
go mod tidy

# 2. Cài đặt các thư viện quan trọng
go get github.com/gofiber/fiber/v2
go get github.com/gofiber/websocket/v2
go get github.com/gorilla/websocket
go get github.com/glebarez/sqlite
go get gorm.io/gorm
```

## 🏃 Run

```bash
# Chạy ở chế độ phát triển
go run cmd/main.go

# Build ra file binary duy nhất
go build -o server ./cmd/main.go
```

## 🐳 Docker
```bash
docker build -t enotebook-backend:v3.0.0 .
```

Chạy đầy đủ Go backend + Python ASR từ root repo:

```bash
copy ..\.env.example ..\.env
docker compose up --build
```

Backend container dùng các biến chính:

```env
PORT=8080
SERVER_HOST=0.0.0.0
DATABASE_PATH=/app/data/enotebook.db
UPLOAD_DIR=/app/uploads
STT_SERVICE_URL=http://cohere-asr:2001
JWT_SECRET=change-this-long-random-secret
MAX_UPLOAD_MB=200
UPLOAD_RATE_LIMIT=20
AI_BASE_URL=https://api.openai.com/v1
AI_API_KEY=your_api_key_here
AI_MODEL=gpt-4.1-mini
```

AI summary và việc cần làm dùng chuẩn OpenAI-compatible `/chat/completions`.
Có thể cấu hình trực tiếp trong UI tại **AI tóm tắt** bằng Base URL, API key và model.
Biến cũ `OPENGATEWAY_URL`, `OPENGATEWAY_KEY`, `OPENGATEWAY_MODEL` vẫn được đọc để tương thích ngược.
Khi muốn dùng tạm file cấu hình từ project khác, set thêm:

```env
AI_ENV_FILE=E:\Prj\Nghịch\01\.env
```
