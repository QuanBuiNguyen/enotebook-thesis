# E-Notebook: ghi biên bản họp có phiên âm tiếng Việt

E-Notebook là hệ thống ghi chép cuộc họp. Hệ thống phiên âm tiếng Việt theo thời gian thực, tách người nói và lưu biên bản để tra cứu. Có thêm các tính năng phụ trợ bằng LLM: tóm tắt, việc cần làm, hỏi đáp trên biên bản. Đây là mã nguồn dùng cho luận văn thạc sĩ. Tag `thesis-20261130` đánh dấu bản dùng để chạy thực nghiệm.

## Kiến trúc

```
Trình duyệt (HTMX + Alpine.js, AudioWorklet thu PCM 16 kHz)
   │  HTTPS / WSS
   ▼
nginx (enotebook-https, :8443) ── TLS
   │
   ▼
Backend Go (enotebook-backend, Fiber, :8080)
   │  xác thực JWT, phân quyền, quản lý cuộc họp, tệp, tìm kiếm FTS5
   │  ├── SQLite (GORM, volume backend-data)  ── cuộc họp, biên bản, người dùng
   │  ├── Thư mục tải lên (volume backend-uploads)  ── bản ghi âm
   │  ├── Dịch vụ dịch (enotebook-translation, NLLB-200, :2002)
   │  └── LLM tương thích OpenAI (vLLM cục bộ hoặc API ngoài) ── tóm tắt, hỏi đáp
   │  WebSocket /asr  +  HTTP /transcribe_file_async
   ▼
Dịch vụ ASR Python (cohere-asr-v2, FastAPI, :2001, GPU)
   │  VAD (Silero) → cắt đoạn → mô hình ASR → khử trùng lặp → hậu xử lý văn bản
   │  tách người nói (pyannote) + bộ nhớ giọng nói (ChromaDB)
   ├── Mô hình: Cohere Transcribe (chính), Nemotron streaming (tùy chọn), Gipformer (CPU)
   └── ChromaDB (enotebook-chroma) ── vector giọng nói
```

## Ba đường xử lý

1. **Thời gian thực.** Trình duyệt gửi PCM qua `GET /api/ws/transcribe` của backend Go (`backend/cmd/main.go`). Backend chuyển tiếp sang WebSocket `/asr` của dịch vụ ASR (`backend/internal/stt/stt_client.go`). Dịch vụ ASR cắt đoạn theo VAD và trả văn bản tạm, văn bản đã chốt và nhãn người nói (`server/ws_handler.py`, `server/realtime_adapter.py`, `cohere_asr/realtime_transcriber.py`). Biến `ENOTEBOOK_ASR_ENGINE` chọn mô hình cho đường này: `cohere` (mặc định) hoặc `nemotron` (`server/nemotron_adapter.py`).
2. **Phiên âm lại sau phiên.** `POST /api/meetings/:id/retranscribe` (`MeetingHandler.RetranscribeMeeting`) lấy bản ghi âm đã lưu của phiên họp. Bản ghi được gửi tới `/transcribe_file_async` với cấu hình theo lô, đoạn dài và đủ ngữ cảnh. Kết quả thay thế biên bản realtime.
3. **Phiên âm từ tệp.** `POST /api/files/upload` nhận tệp âm thanh và chuyển tới `/transcribe_file_async`. Backend theo dõi tác vụ qua `/transcription_tasks/{id}` (`backend/internal/handlers/asr_tasks.go`, `server/task_store.py`).

Ngoài ra còn một API công khai cho hệ thống ngoài: `GET /api/v1/ws/transcribe` (`backend/internal/handlers/public_realtime_handler.go`).

## Cấu trúc thư mục

| Thư mục | Nội dung |
|---|---|
| `backend/cmd/` | Điểm vào của backend Go, định tuyến; công cụ benchmark |
| `backend/internal/` | `handlers/` (HTTP, WebSocket), `services/` (nghiệp vụ, LLM, tìm kiếm), `models/` (GORM), `database/` (SQLite, migration, FTS), `stt/` (client ASR), `config/`, `logging/` |
| `backend/public/` | Giao diện web: HTML, `static/js/app.js`, CSS, phông chữ, logo |
| `cohere_asr/` | Lõi ASR: VAD, cắt đoạn, khử trùng lặp, chốt token, tách người nói, hậu xử lý tiếng Việt, các backend mô hình |
| `server/` | Máy chủ FastAPI của ASR (`cohere_server.py`), WebSocket, quản lý phiên, hàng đợi tác vụ, dịch vụ dịch |
| `tests/` | Kiểm thử Python (pytest). Kiểm thử Go nằm cạnh mã trong `backend/internal/**/*_test.go` |
| `scripts/` | Đánh giá WER/CER, benchmark, triển khai, gói cài đặt offline (`airgap/`) |
| `deploy/`, `k8s/`, `monitoring/` | Cấu hình nginx, systemd, Kubernetes, Grafana |
| `docs/` | Tài liệu kiến trúc, nghiên cứu, kiểm định, bản Markdown của luận văn (`docs/thesis/`) |
| `web/` | Trang thử phiên âm trực tiếp độc lập |

## Chạy bằng Docker Compose

Yêu cầu: Docker Compose v2, GPU NVIDIA và NVIDIA Container Toolkit. Cần token HuggingFace có quyền tải các mô hình gated (Cohere Transcribe, pyannote).

```bash
cp .env.example .env
# Điền HF_TOKEN, JWT_SECRET, ADMIN_TOKEN (chuỗi ngẫu nhiên dài) và AI_* nếu dùng LLM.
mkdir -p certs && scripts/generate_self_signed_cert.sh   # hoặc đặt chứng chỉ thật vào certs/
python scripts/download_gipformer.py --dir models/gipformer-65m   # chỉ cần cho chế độ hai mô hình
docker compose up -d --build
docker compose ps        # chờ các dịch vụ ở trạng thái healthy
curl http://localhost:8080/health
```

- Giao diện: `https://<máy chủ>:8443`. Lần chạy đầu, backend tạo tài khoản admin. Mật khẩu in ra log `enotebook-backend` và phải đổi ở lần đăng nhập đầu (`backend/internal/services/bootstrap_admin.go`).
- Mô hình HuggingFace tải về `.hf-cache/` (đặt lại bằng `HF_CACHE_DIR`). Bộ đầy đủ khoảng 12 GB.
- LLM cục bộ (vLLM) chạy riêng: `docker compose -f docker-compose.llm.yml up -d`.
- Không có GPU: `docker compose -f docker-compose.cpu.yml up -d --build` (chậm hơn nhiều).
- Kiểm thử: `pytest tests/` (Python) và `cd backend && go test ./...` (Go).

Không đưa lên kho: `.env`, chứng chỉ và khóa, cơ sở dữ liệu, bản ghi âm, trọng số mô hình, log. Danh sách đầy đủ nằm trong `.gitignore`.

## Mô hình

Giấy phép ghi "đã kiểm" được đọc từ model card trong `.hf-cache` trên máy chủ ngày 28/11/2026. Các dòng còn lại chưa kiểm; đọc model card trước khi phân phối lại.

| Mô hình | Vai trò | Giấy phép |
|---|---|---|
| `CohereLabs/cohere-transcribe-03-2026` | ASR chính | Chưa kiểm (model gated, cần đồng ý điều khoản trên HuggingFace) |
| Nemotron 3.5 ASR streaming 0.6B (sherpa-onnx int8) | ASR realtime tùy chọn | Chưa kiểm (NVIDIA) |
| `g-group-ai-lab/gipformer-65M-rnnt` | ASR nhẹ trên CPU (hai mô hình) | Chưa kiểm |
| `pyannote/speaker-diarization-community-1` | Tách người nói | Chưa kiểm (model gated) |
| `speechbrain/spkrec-ecapa-voxceleb` | Vector giọng nói | Chưa kiểm |
| Silero VAD (gói `silero-vad`) | Phát hiện tiếng nói | Chưa kiểm (dự án công bố MIT) |
| `welcomyou/vibert-capu-onnx` | Thêm dấu câu, viết hoa | CC-BY-SA-4.0 (đã kiểm) |
| `tourmii/vietnamese-punc-cap-denorm-v1` | Dấu câu, chuẩn hóa | Chưa kiểm |
| `facebook/nllb-200-distilled-600M` | Dịch | Chưa kiểm (Meta công bố CC-BY-NC-4.0) |
| `facebook/wav2vec2-base-960h` | Thử nghiệm phụ | Apache-2.0 (đã kiểm) |
| `bert-base-multilingual-cased` | Thử nghiệm phụ | Chưa kiểm |

## Thư viện bên thứ ba

Kho không chép mã nguồn thư viện bên thứ ba. Thư viện được cài lúc build từ các tệp khai báo phụ thuộc. Giấy phép dưới đây lấy theo công bố của từng dự án và chưa đối chiếu với tệp LICENSE trên máy chủ.

- **Go** (`backend/go.mod`): Fiber v2, gofiber/websocket (MIT); GORM, glebarez/sqlite (MIT); golang-jwt/jwt v5 (MIT); google/uuid (BSD-3-Clause); gorilla/websocket (BSD-2-Clause); joho/godotenv (MIT); golang.org/x/crypto (BSD-3-Clause); modernc.org/sqlite (BSD-3-Clause).
- **Python** (`requirements.txt`): PyTorch, transformers, accelerate, huggingface_hub (Apache-2.0 / BSD); pyannote.audio (MIT); speechbrain (Apache-2.0); silero-vad (MIT); sherpa-onnx (Apache-2.0); onnxruntime (MIT); librosa (ISC); numpy, scipy (BSD-3-Clause); FastAPI (MIT); uvicorn (BSD-3-Clause); chromadb (Apache-2.0); rapidfuzz (MIT); PyJWT (MIT); cryptography (Apache-2.0 / BSD).
- **Frontend** (`backend/public/package.json`, cài bằng npm trong `backend/Dockerfile`): htmx 1.9 (0BSD), Alpine.js (MIT), Chart.js (MIT), Font Awesome Free (biểu tượng CC BY 4.0, phông OFL-1.1, mã MIT), JetBrains Mono (OFL-1.1).
- **Phông chữ có trong kho**: Be Vietnam Pro, Inter (`backend/public/vendor/fonts/`), Lora (`backend/public/static/fonts/`). Cả ba dùng SIL OFL-1.1, cho phép phân phối lại.
- **Hạ tầng** (ảnh Docker): ChromaDB 1.4 (Apache-2.0), nginx 1.27 (BSD-2-Clause), vLLM (Apache-2.0).
