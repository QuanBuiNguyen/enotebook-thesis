# 01 — Kiến trúc codebase (re-audit 2026-10-28)

| Trường | Giá trị |
|---|---|
| Survey timestamp (UTC) | 2026-10-28T10:30Z – 10:45Z |
| Current Git HEAD | `ffefd644511b8235ba4499d81f8ea54783eacc00`; runtime = working tree chưa commit |
| Previous baseline SHA | `5b2574b4921f2c5c82e8f5ffc969c38774799213` |
| Runtime version | backend `v3.0.0` / `app_version=dev` / `schema_version=w12_folders_shares_v1`; ASR `cohere-asr:v2.0.0` (`sha256:b6ed7224e249…`) |
| Evidence classification | CODE-CONFIRMED (đọc file working tree), RUNTIME-CONFIRMED (container, health, mount, hash) |
| Limitations | Line number lấy theo working tree ngày 28/10 và có thể lệch nếu ai đó sửa file sau thời điểm này. CRLF/LF làm `git diff` thô bị phóng đại; các số liệu dưới đây dùng `--ignore-cr-at-eol`. |

---

## 1. Định danh repository

| Mục | Giá trị | Evidence |
|---|---|---|
| Đường dẫn | `/mnt/usb/huong/cohere_streaming_web` | RUNTIME-CONFIRMED (compose project `cohere_streaming_web`, bind mount) |
| Branch / HEAD | `master` / `ffefd64` (2026-09-25) | CODE-CONFIRMED |
| Baseline là ancestor | `git merge-base --is-ancestor 5b2574b HEAD` → OK | CODE-CONFIRMED |
| Commit sau baseline | 7 (`1a59a6c`, `895c8c1`, `cb0247e`, `c521284`, `27b8eb1`, `8d98ef8`, `ffefd64`) | CODE-CONFIRMED |
| Δ commit (baseline→HEAD) | 68 file, +4.888 / −657 | `git diff --shortstat 5b2574b HEAD` |
| Δ tổng (baseline→working tree) | 100 file, +12.812 / −1.998 (bỏ qua CR) | `git diff --ignore-cr-at-eol --shortstat 5b2574b` |
| Working tree | 70 `M`, 1 `D` (`backend/public/btl86.png`), 130 `??` (có `.hf-cache/`, `docs/thesis-audit/` và file `.bak-*`) | `git status --porcelain` (không chạm index) |
| Clone khác | `/home/phudu/cohere_streaming_web` khác HEAD; **không dùng** | OBSERVED (từ lượt 1) |

## 2. Sơ đồ kiến trúc vận hành (runtime 2026-10-28)

```mermaid
flowchart TB
  Browser["Browser: HTMX + Alpine + AudioWorklet 16 kHz mono<br/>IndexedDB backup + Service Worker"]
  Nginx["Nginx TLS :8443<br/>rate limit login/api, log không ghi query"]
  Go["Go Fiber backend :8080 (cũng publish host)<br/>JWT+session_version, rate limit, bounded queue,<br/>AI router, trash/folders/revisions, secret_box"]
  SQLite[("SQLite enotebook.db 1.17 GB<br/>schema w12_folders_shares_v1")]
  ASR["FastAPI ASR :2001 (publish host)<br/>WS /asr, /transcribe_file(_async), /speaker_embedding"]
  Tasks[("tasks.sqlite<br/>ASR task store")]
  Chroma["ChromaDB 1.4.0 :8000 nội bộ"]
  NLLB["Translation NLLB-600M CPU :2002 (publish host)<br/>onnx-int8 lỗi → torch"]
  LLMloc["enotebook-llm vLLM Qwen3.5-9B-AWQ<br/>EXITED từ 2026-10-05"]
  LLMext["LLM bên ngoài (tunnel)<br/>provider DB của 1 user"]
  GPU["RTX 4090 24 GB (dùng chung chatbot-vllm)"]

  Browser -->|HTTPS/WSS| Nginx --> Go
  Go --> SQLite
  Go -->|WS relay + metadata cấu hình| ASR
  Go -->|HTTP multipart| ASR
  Go -->|HTTP| NLLB
  Go -->|HTTP Chroma v2| Chroma
  Go -.->|AI router hybrid| LLMloc
  Go -->|AI router hybrid| LLMext
  ASR --> Tasks
  ASR --> GPU
  ASR -->|query speaker| Chroma
  ASR -->|eager| Cohere["Cohere Transcribe 03-2026 (CUDA)"]
  ASR -->|eager| Gip["Gipformer-65M (sherpa-onnx)"]
  ASR -.->|lazy, chỉ khi asr_engine=nemotron| Nemo["Nemotron 3.5 streaming 0.6B int8 (sherpa-onnx)"]
  ASR -->|lazy| Pya["pyannote community-1 + ECAPA"]
```

Nét đứt nghĩa là có trong code hoặc cấu hình nhưng **không hoạt động** tại thời điểm khảo sát.

## 3. Các module chính và thay đổi

| Lớp | Thư mục / file | Vai trò | Thay đổi so với baseline |
|---|---|---|---|
| ASR server | `server/cohere_server.py` | FastAPI: WS `/asr`, file sync/async, task API, health, metrics | Sửa, chưa commit (ngoại trừ phần task store đã ở `ffefd64`). Thêm `/speaker_embedding`, rolling-peak normalize, no-speech gate, 503 `VAD_UNAVAILABLE`, nhãn speaker `null`, cắt câu theo từ. |
| ASR adapter | `server/realtime_adapter.py` | Tạo adapter cho từng phiên | Thêm bộ chọn engine (`create_adapter` 341–355); khối ép `dual_*`→`cohere` (129–143) **giữ nguyên** |
| Nemotron | `server/nemotron_adapter.py`, `cohere_asr/nemotron_transcriber.py` | Engine streaming thay thế | **Mới, untracked** |
| Streaming core | `cohere_asr/realtime_transcriber.py`, `chunk_builder.py`, `vad_utils.py` | Thu audio → VAD chunk → ASR → dedup → commit | Viết lại chính sách cắt; diarization chạy trên thread; post-refinement mặc định tắt |
| LocalAgreement-2 | `cohere_asr/local_agreement.py` | Ổn định hypothesis kiểu whisper-streaming | **Mới**; tắt qua `ENOTEBOOK_LA=0` |
| Trace | `cohere_asr/realtime_trace.py` | Ghi vết từng tầng (JSONL) | **Mới**; tắt qua `ENOTEBOOK_RT_TRACE=0` |
| Speaker | `cohere_asr/speaker_memory.py`, `streaming_diarization.py`, `diarization.py` | ECAPA/pyannote, Chroma | Không xoá collection khi lệch chiều vector; mỗi speaker chỉ tính embedding cho đoạn dài nhất |
| Postprocess | `cohere_asr/text_postprocess.py` | Regex VN, số, phrase list, Tourmii/ViBert | Tourmii theo cửa sổ 480 token; sửa lỗi thang RapidFuzz; nâng ngưỡng phrase list |
| Task store | `server/task_store.py` | Lưu tác vụ async ra SQLite | Mới, **committed** `ffefd64` |
| Go entry | `backend/cmd/main.go` | Route, middleware, job | Thêm khoảng 40 route; RequestContext; graceful shutdown |
| Go services | `backend/internal/services/*` | Nghiệp vụ | Hơn 17 service mới, untracked (`ai_router`, `ai_summary_mapreduce`, `citation_verify`, `secret_box`, `trash`, `folder*`, `transcript_revision`, `bounded_queue`, `observability`, `rate_limit`, `recording_session`…) |
| Go models | `backend/internal/models/*` | GORM | 6 model mới và nhiều cột mới (xem `03`) |
| Frontend | `backend/public/static/js/app.js`, `sw.js`, `manifest.json` | SPA HTMX | Thêm khoảng 1.200 dòng JS: pause/resume, waveform, IndexedDB backup, PWA, folders/trash, deep-link |
| Benchmark | `backend/cmd/benchmark`, `backend/internal/benchmark` | Harness WER/CER/DER/summary | **Mới, untracked**; corpus `scripts/bench/*.json` **không tồn tại** |
| Script thực nghiệm | `scripts/fleurs_cham.py`, `rt_wer_eval.py`, `nhom4_*`, `pilot_*`, `rt_bien_phien.py` | Đo WER/CER thực tế | **Mới, untracked**; có output raw (xem `06`) |
| Deploy | `docker-compose.yml`, `deploy/nginx/enotebook-https.conf` | Compose, nginx | Thêm healthcheck, biến `ENOTEBOOK_*`, file secret, mount nemotron, `ASR_TASK_DB`; nginx thêm rate limit và log không ghi query |

## 4. Đối chiếu source và image (VII)

| Service | Phương pháp | Kết quả | Mức |
|---|---|---|---|
| ASR | So hash file trong container với working tree và với HEAD | Khớp working tree, **không khớp HEAD** cho 9 file sửa và 4 file mới | RUNTIME-CONFIRMED |
| Backend Go | Thời điểm build binary (08:52:25 +07, 06/10) so với mtime source mới nhất (08:52) | Gần như đồng thời. Không thể so byte vì binary đã biên dịch. | INFERRED (NOT byte-verified) |
| Backend public | Hash `public/*` | Khớp working tree. `docker diff` cho thấy `index.html`, `app.css`, `sw.js` bị sửa trong container lúc 2026-10-06 09:08 +07 (hot-patch) | RUNTIME-CONFIRMED |
| Nginx | Bind mount `deploy/nginx/enotebook-https.conf` | Đúng file working tree | RUNTIME-CONFIRMED |
| Version | `/health` | `version:"dev"`; `ENOTEBOOK_APP_VERSION` không được đặt | RUNTIME-CONFIRMED |

**Kết luận:** production = working tree chưa commit. Luận văn không được viết "phiên bản commit `ffefd64`" như thể đó là hệ thống đang chạy. Cần ghi "trạng thái triển khai 2026-10-06, image `sha256:01b5374f…` / `sha256:b6ed7224…`".

## 5. Kế thừa và thiết kế/tích hợp (phục vụ Ch2/Ch3)

| Loại | Thành phần |
|---|---|
| Kế thừa (mô hình/thư viện bên thứ ba) | Cohere Transcribe 03-2026, Gipformer-65M, Nemotron 3.5 streaming (NVIDIA), Silero VAD, pyannote community-1, SpeechBrain ECAPA, NLLB-200, Tourmii/ViBert, sherpa-onnx, ChromaDB, vLLM, Fiber, GORM, HTMX/Alpine |
| Thiết kế/tích hợp trong hệ thống | Giao thức khung WS `[u32][JSON][PCM]`; adapter chọn engine theo phiên; chunker VAD streaming kèm ràng buộc cấu hình; dedup n-gram ranh giới; TokenCommitter; diarization nền kèm speaker memory; no-speech gate; pipeline "nâng cấp" realtime → file; AI router hybrid; map-reduce summary kèm kiểm chứng trích dẫn; trash, revisions, folders |
| Không gán tác giả | Audit **không** suy ra ai viết phần nào từ git log, vì working tree chưa commit nên không có thông tin tác giả. |
