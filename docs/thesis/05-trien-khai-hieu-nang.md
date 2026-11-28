# 05. Triển Khai, Hiệu Năng & Giám Sát

**Thuộc bộ tài liệu**: E-Notebook — thiết kế hệ thống
**Nội dung**: Kiến trúc triển khai (Docker/K8s), cấu hình GPU/CPU, hiệu năng đo được, giám sát, bảo mật.


## 1. Kiến trúc triển khai: Docker Compose và Kubernetes

### 1.1 Docker Compose (GPU) — `docker-compose.yml`

5 services độc lập, giao tiếp qua Docker DNS:

| Service | Image | Port (host:container) | Tài nguyên | Ghi chú |
|---|---|---|---|---|
| `enotebook-backend` | `enotebook-backend:v3.0.0` | `${BACKEND_PORT:-8080}:8080` | CPU only | Go Fiber backend, volumes `backend-data`, `backend-uploads` |
| `chroma` | `chromadb/chroma:${CHROMA_VERSION:-1.4.0}` | internal `8000` | CPU | `ANONYMIZED_TELEMETRY=FALSE`, volume `chroma-data` |
| `cohere-asr` | `cohere-asr:v2.0.0` | `${ASR_PORT:-2001}:2001` | GPU 1× NVIDIA | `FEATURE_USE_NEW_REALTIME=true`, `DEVICE=cuda`, `MAX_SESSIONS=50`, volumes `asr-transcripts`, `asr-logs`, HF cache |
| `translation` | `enotebook-translation:v1.0.0` | `${TRANSLATION_PORT:-2002}:2002` | CPU | `MODEL_NAME=facebook/nllb-200-distilled-600M`, `DEVICE=cpu` |
| `enotebook-https` | `nginx:1.27-alpine` | `${HTTPS_PORT:-8443}:8443` | CPU | TLS termination, certs từ `./certs`, config `deploy/nginx/enotebook-https.conf` |

Luồng dữ liệu: Client → Nginx (TLS termination, port 8443) → Go Backend (auth, session, port 8080) → ASR Server (WebSocket `/asr`, port 2001, GPU) → Translation Service (port 2002, CPU). ChromaDB chỉ truy cập nội bộ bởi backend/ASR để speaker memory.

### 1.2 Docker Compose (CPU) — `docker-compose.cpu.yml`

4 services (không có GPU reservation):

| Service | Image | Ghi chú |
|---|---|---|
| `enotebook-backend` | `enotebook-backend:v3.0.0-cpu` | Cùng env với GPU version |
| `chroma` | `chromadb/chroma:1.4.0` | Không map host port, backend truy cập qua `chroma:8000` |
| `cohere-asr` | `cohere-asr:v2.0.0-cpu` | `DEVICE=cpu`, healthcheck `retries=20`, `start_period=900s` |
| `enotebook-https` | `nginx:1.27-alpine` | Giống GPU version |

### 1.3 Kubernetes — `k8s/deployment-v2.yaml` (DUY NHẤT file K8s)

```yaml
Deployment: cohere-asr-v2
  replicas: 2
  GPU: nvidia.com/gpu: 1 (requests + limits)
  Resources: requests memory=8Gi cpu=2, limits memory=16Gi cpu=4
  Service: LoadBalancer, ports 443/80 → targetPort 2001
  Secret: cohere-asr-secrets (key: admin-token)
  Env chính:
    FEATURE_USE_NEW_REALTIME=true
    FEATURE_USE_NEW_REALTIME_PERCENTAGE=100
    MODEL_NAME=CohereLabs/cohere-transcribe-03-2026
    DEVICE=cuda
    MAX_SESSIONS=100
    USE_DIARIZATION=true
  Node selector: gpu=true, toleration nvidia.com/gpu:NoSchedule
```

Không có deployment riêng cho backend/translation/nginx trong repo — chỉ ASR.


## 2. Cấu hình môi trường: biến env và feature flags

### 2.1 Biến môi trường quan trọng (từ `.env.example` + `backend/internal/config/config.go`)

| Env | Mặc định | Ý nghĩa |
|---|---|---|
| `JWT_SECRET` | `change-this-long-random-secret` | Secret ký JWT (HS256) |
| `MODEL_NAME` | `CohereLabs/cohere-transcribe-03-2026` | Model ASR chính |
| `LANGUAGE` | `vi` | Ngôn ngữ mặc định |
| `DEVICE` | `cuda` | `cuda` hoặc `cpu` |
| `HF_TOKEN` | — | Hugging Face token (pyannote diarization) |
| `HF_CACHE_DIR` | `.hf-cache` | Thư mục cache HF (mount vào container) |
| `MAX_SESSIONS` | `50` | Giới hạn session đồng thời trên ASR |
| `MIN_CHUNK_SIZE` | `2.0` | Kích thước chunk tối thiểu (giây) |
| `VAD_THRESHOLD` | `0.25` | Ngưỡng VAD (0–1) |
| `SESSION_TIMEOUT` | `300` | Timeout session (giây) |
| `WS_TIMEOUT` | `300` | Timeout WebSocket (giây) |
| `USE_DIARIZATION` | `true` | Bật speaker diarization |
| `ADMIN_TOKEN` | `change-this-admin-token` | Token admin ASR |
| `BACKEND_PORT` | `8080` | Port Go backend |
| `ASR_PORT` | `2001` | Port ASR server |
| `HTTPS_PORT` | `8443` | Port Nginx HTTPS |
| `TRANSLATION_PORT` | `2002` | Port translation service |
| `ALLOWED_ORIGINS` | `*` | CORS origins |
| `MAX_UPLOAD_MB` | `200` | Kích thước file upload tối đa |
| `UPLOAD_RATE_LIMIT` | `20` | Rate limit upload (requests/phút) |
| `DATABASE_PATH` | `enotebook.db` | SQLite path |
| `SERVER_HOST` | `0.0.0.0` | Bind address backend |
| `STT_SERVICE_URL` | `http://localhost:2001` | URL ASR (backend gọi) |
| `CHROMA_URL` | `http://chroma:8000` | URL ChromaDB |
| `TRANSLATION_SERVICE_URL` | `http://translation:2002` | URL translation |
| `AI_BASE_URL` | `https://api.openai.com/v1` | OpenAI-compatible endpoint |
| `AI_API_KEY` | — | API key cho AI summary |
| `AI_MODEL` | `gpt-4.1-mini` | Model AI summary |
| `NLLB_MODEL` | `facebook/nllb-200-distilled-600M` | Model translation |
| `FEATURE_USE_NEW_REALTIME` | `true` | Feature flag realtime engine |
| `FEATURE_USE_NEW_REALTIME_PERCENTAGE` | `100` | Rollout percentage |

**Đã đổi tên từ bản cũ**: `COHERE_API_KEY` → `HF_TOKEN`, `ASR_SERVER_URL` → `STT_SERVICE_URL`, `MODEL_ID` → `MODEL_NAME`, `ENABLE_DIARIZATION` → `USE_DIARIZATION`, `OLLAMA_BASE_URL` → `AI_BASE_URL`.

### 2.2 Feature flags (`server/feature_flags.py`)

Chỉ có **5 flags** tồn tại:

| Flag | Mặc định | Trạng thái | Ghi chú |
|---|---|---|---|
| `use_new_realtime` | `enabled=true, percentage=100` | **ON** | Engine realtime mới (Sprint 2) |
| `enable_backpressure` | `enabled=true, percentage=100` | **ON** | WebSocket backpressure control |
| `enable_diarization` | `enabled=true, percentage=100` | **ON** | Speaker diarization |
| `enable_metrics` | `enabled=true, percentage=100` | **ON** | Thu thập metrics |
| `enable_streaming_dedup` | `enabled=false, percentage=0` | **OFF** | Streaming deduplication (duy nhất OFF) |

Override qua env: `FEATURE_<NAME>` (boolean) và `FEATURE_<NAME>_PERCENTAGE` (0–100). Rollout percentage dùng MD5 hash của context (user_id/session_id) để đảm bảo cùng user luôn cùng bucket.

**Flags KHÔNG TỒN TẠI** (đã xóa): `enable_audio_enhancement`, `use_dual_model`, `enable_realtime_diarization`, `enable_translation`.


## 3. Hiệu năng: số liệu đo được

Các số liệu dưới đây được đo trong giai đoạn phát triển Engine v2 (07–08/2026), trên GPU NVIDIA RTX 3060 (chi tiết tại Chương 4). Mỗi chỉ số gắn với script đo tương ứng để tái lập.

| Chỉ số | Giá trị | Nguồn đo | Ghi chú |
|---|---|---|---|
| Latency P50 / P95 / P99 | ~200 / ~380 / ~580 ms | `tests/benchmark_realtime_simple.py` | Realtime (insert audio → có text) |
| Error rate (WER) | ~0.43% | `scripts/asr_benchmark.py` + `tests/compare_wer_cer.py` | WER/CER trên dataset test nội bộ |
| Memory / session | ~394 MB (peak ~450 MB) | `tests/benchmark_realtime_simple.py` | Đo trong phiên realtime |
| RTF | ~0.04x | `scripts/asr_benchmark.py` | Nhanh hơn realtime ~25 lần |
| Sessions / GPU | 50–80 | Ước lượng từ ~394 MB/phiên trên GPU 32 GB (A100) | Không phải số đo trực tiếp; xem phân tích tại 03 |
| Worker pool | 2 workers | `server/cohere_server.py` (`NUM_WORKERS=2`) | File transcription bất đồng bộ |

*Nguồn tổng hợp: `README.md` Performance Summary + `tests/benchmark_*.py` (6 configs: Baseline/VAD_Only/VAD_Dedup/Full_Features/Diarization/TEN_VAD), `tests/compare_wer_cer.py`, `scripts/asr_benchmark.py`. Thời điểm đo: 07–08/2026. Môi trường: GPU NVIDIA RTX 3060, batch 1.*

### 3.1 Yếu tố ảnh hưởng latency

| Giai đoạn | Latency | Tối ưu |
|---|---|---|
| Audio buffer đến đủ chunk | 0.6–3s | Giảm chunk size (đánh đổi quality) |
| ASR infer | ~200ms | GPU |
| Token commit | ≤2.5s (timeout) | Confidence-based commit sớm |
| Diarization | interval 8s | Tăng interval nếu cần nhẹ hơn |


## 4. Giám sát và Observability: metrics, health checks, logs

### 4.1 Metrics thực tế (KHÔNG phải Prometheus format)

| Endpoint | Trả về | Format |
|---|---|---|
| `GET /metrics` (ASR:2001) | `active_sessions`, `memory_mb`, `timestamp` | JSON |
| `GET /health` (mỗi service) | `{"status": "ok", "model": "..."}` | JSON |
| `GET /api/system/stt/health` (Backend:8080) | Proxy → ASR `/health` | JSON |
| `GET /api/system/stt/metrics` (Backend:8080) | Proxy → ASR `/metrics` | JSON |

**KHÔNG CÓ**: Prometheus metrics, endpoint `/health/ready`. File `monitoring/grafana-dashboard.json` tồn tại trong repo (dashboard "Real-time ASR v2 Rollout" — traffic split v1/v2, latency P95, error rate) nhưng tham chiếu các metric Prometheus (`cohere_asr_sessions_total`, `cohere_asr_latency_bucket`) mà ASR hiện **không expose** — dashboard chưa thể sử dụng trực tiếp, cần bổ sung exporter Prometheus.

### 4.2 Logs

- Cấu trúc JSON, mức log điều chỉnh qua biến môi trường
- ASR logs: volume `asr-logs` → `/app/logs`
- Backend logs: stdout/stderr container


## 5. Security: xác thực, mã hóa, giới hạn

| Hạng mục | Thực trạng |
|---|---|
| Auth (Backend) | JWT HS256 (`backend/internal/services/auth_service.go`), bcrypt cost 14, scope session theo org/user |
| JWT verify (ASR) | PyJWT HS256 trên endpoint `/asr` (token qua query param hoặc metadata) |
| TLS | Nginx (`enotebook-https`) termination HTTPS, certs từ `./certs` |
| Secrets | Qua env/secret manager; KHÔNG commit `.env` (JWT_SECRET, ADMIN_TOKEN, HF_TOKEN) |
| File upload | Validate loại/kích thước (`MAX_UPLOAD_MB=200`, `UPLOAD_RATE_LIMIT=20`) |
| CORS | Giới hạn origin qua `ALLOWED_ORIGINS` |
| Translation health | `GET /health` trên port 2002 |


## 6. Backup & Recovery: SQLite, audio, model cache

- **SQLite** (`DATABASE_PATH`): backup file đơn giản (`cp enotebook.db backup/`), WAL mode cho concurrency
- **Audio uploads** (`UPLOAD_DIR`): volume `backend-uploads`, backup định kỳ
- **Model cache** (`HF_CACHE_DIR`): volume mount `.hf-cache`, tái sử dụng giữa deploy
- **Transcripts/Logs ASR**: volumes `asr-transcripts`, `asr-logs`


## 7. Roadmap triển khai

| Bước | Nội dung |
|---|---|
| 1 | Docker Compose single-node (CPU fallback) |
| 2 | GPU node + Nginx TLS |
| 3 | Kubernetes (GPU pool, HPA theo session) |
| 4 | Active learning: correction dataset → fine-tune → update model |

*(CI/CD: `deploy/` webhook — build image + deploy script tự động.)*

Roadmap hiện tại đang ở bước 2 (GPU node + Nginx TLS), với bước 3 (Kubernetes + HPA) là mục tiêu tiếp theo khi số phiên đồng thời vượt ngưỡng 80/GPU.

Những số liệu đã đo được ở trên — P95 ~380ms, error rate ~0.43%, ~394MB/session, RTF ~0.04x — chứng minh kiến trúc này khả thi ở quy mô nhỏ. Tuy nhiên, các hạn chế còn tồn tại trong việc mở rộng đa GPU, đồng bộ feature flags, và tích hợp dịch thuật thời gian thực sẽ được phân tích chi tiết trong Chương 7 (Tổng kết thiết kế và trạng thái hệ thống).