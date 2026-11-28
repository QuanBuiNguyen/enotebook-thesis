# 04. API Contracts & Data Model

**Thuộc bộ tài liệu**: E-Notebook — thiết kế hệ thống
**Nội dung**: Hợp đồng giao tiếp Frontend ↔ Go Backend ↔ FastAPI ASR, định dạng tin nhắn WebSocket, data model SQLite.

> Nguồn: `backend/cmd/main.go`, `backend/internal/models/*.go`, `server/cohere_server.py`, `server/ws_handler.py`, `server/translation_server.py`.


## 1. Luồng giao tiếp hệ thống: ba lớp phối hợp

Hệ thống E-Notebook vận hành qua ba lớp giao tiếp chính: trình duyệt (client), Go backend (web layer), và Python ASR (AI layer). Mỗi lớp có trách nhiệm riêng, giao tiếp qua giao thức HTTP/REST và WebSocket.

```text
Browser (HTMX + Alpine)
    │  HTTPS / REST            (CRUD, auth, upload, meeting, summary, HTMX pages)
    ▼
Go Backend (Fiber) :8080
    │  HTTP /asr               (WebSocket relay, JWT auth)
    │  HTTP REST /api/*        (data, config, file management)
    ▼
FastAPI ASR Server :2001
    │  WS /asr                 (streaming realtime transcription)
    │  HTTP /transcribe_file   (file-based transcription, async)
    │  HTTP /health, /metrics, /feature-flags (monitoring)
    ▼
ML Pipeline (VAD → ASR → dedup → diarization → postprocess)

Go Backend :8080 ──HTTP──▶ Translation Server :2002  (NLLB-200: /translate, /ocr)
```

Frontend chịu trách nhiệm thu âm (qua MediaRecorder + AudioWorklet), hiển thị transcript realtime, và thực hiện các thao tác CRUD. Go backend xử lý xác thực JWT, quản lý cuộc họp và bản ghi, upload file, relay WebSocket tới Python ASR, lưu transcript, và cung cấp các tính năng AI. FastAPI ASR nhận audio (realtime qua WebSocket hoặc file batch), chạy toàn bộ pipeline ML, và trả về text, speaker, cùng metadata.


## 2. REST API: quản lý vòng đời cuộc họp

Go backend (Fiber) cung cấp REST API để quản lý toàn bộ vòng đời cuộc họp và dữ liệu phiên âm. Toàn bộ endpoint dưới `/api` yêu cầu xác thực JWT (middleware `AuthMiddleware`), ngoại trừ `/api/login`. Các endpoint admin yêu cầu thêm middleware `RequireRole("admin")`.

Ngoài API JSON, backend còn phục vụ các trang HTMX (HTML partial) dưới cùng prefix `/api` — ví dụ `/api/meetings/dashboard`, `/api/asr-configs/page` — dùng cho giao diện SPA shell (danh sách ở mục 2.15).

### 2.1 Xác thực

JWT (HS256) được dùng để xác thực qua middleware; mật khẩu được hash bằng bcrypt (cost 14) trước khi lưu. Token truyền trong header `Authorization: Bearer <token>` hoặc query param `?token=<token>` khi dùng WebSocket. Token hết hạn sau 72 giờ (`auth_service.go`).

| Method | Path | Chức năng |
|---|---|---|
| POST | `/api/login` | Đăng nhập `{username, password}` → trả JWT |
| PUT | `/api/me/password` | Đổi mật khẩu (đã xác thực) |

### 2.2 Quản lý cuộc họp

Các endpoint meetings cho phép tạo, đọc, cập nhật, và xóa cuộc họp. Toàn bộ dữ liệu được scope theo `org_id`, đảm bảo người dùng chỉ truy cập cuộc họp trong tổ chức của họ.

| Method | Path | Chức năng |
|---|---|---|
| GET | `/api/meetings` | Danh sách meeting (scope theo org) |
| GET | `/api/meetings/:id` | Chi tiết meeting |
| GET | `/api/meetings/:id/detail` | Chi tiết đầy đủ (metadata + transcript + speakers) |
| POST | `/api/meetings` | Tạo meeting |
| PUT | `/api/meetings/:id` | Cập nhật metadata |
| DELETE | `/api/meetings/:id` | Xóa meeting |
| POST | `/api/meetings/bulk-delete` | Xóa hàng loạt meeting (theo danh sách id) |

### 2.3 Phiên âm: realtime và file-based

Endpoint realtime WebSocket cho phép streaming audio từ browser. Các endpoint file-based cho phép upload file và transcribe đồng bộ hoặc bất đồng bộ (task queue phía Python ASR).

| Method | Path | Chức năng |
|---|---|---|
| GET | `/api/ws/transcribe` | WebSocket — streaming realtime transcription (JWT qua `?token=` hoặc metadata) |
| POST | `/api/meetings/transcribe` | Upload file → transcribe đồng bộ (blocking) |
| POST | `/api/meetings/transcribe-async` | Upload file → transcribe bất đồng bộ (task queue) |
| GET | `/api/meetings/:id/status` | Trạng thái transcription (pending/processing/completed) |
| GET | `/api/transcription/:id` | Lấy bản ghi phiên âm hoàn chỉnh |
| POST | `/api/transcripts/:id/document` | Lưu transcript dạng document (định dạng rich text) |

### 2.4 Chỉnh sửa và Active Learning

Người dùng gửi bản chỉnh sửa để huấn luyện model. Các correction được lưu để tính WER/CER và cải thiện model trong tương lai.

| Method | Path | Chức năng |
|---|---|---|
| POST | `/api/correction` | Gửi bản chỉnh sửa toàn bộ transcript |
| POST | `/api/correction/segment` | Gửi chỉnh sửa một segment |
| POST | `/api/correction/ai-correct/:meetingId` | AI auto-correct transcript |

> Ghi chú: endpoint export dataset correction (`/api/corrections/dataset/export`) đã bị ẩn (commented out) từ 2026-07-25, deferred.

### 2.5 Tóm tắt cuộc họp (AI)

Tóm tắt cuộc họp, danh sách việc cần làm, và ghi chú được tạo qua OpenAI-compatible API (configurable qua `AIBaseURL`).

| Method | Path | Chức năng |
|---|---|---|
| GET | `/api/meetings/:id/summary` | Lấy AI summary (overview, key points, decisions) |
| POST | `/api/meetings/:id/summary` | Tạo/lưu AI summary |
| PUT | `/api/meetings/:id/summary` | Cập nhật AI summary |
| GET | `/api/meetings/:id/action-items` | Lấy action items từ summary |

### 2.6 Ghi chú cuộc họp

Người dùng viết ghi chú tại các timestamp cụ thể trong cuộc họp.

| Method | Path | Chức năng |
|---|---|---|
| GET | `/api/meetings/:id/notes` | Danh sách ghi chú |
| POST | `/api/meetings/:id/notes` | Tạo ghi chú (timestamp + content) |
| PUT | `/api/notes/:id` | Cập nhật ghi chú |
| DELETE | `/api/notes/:id` | Xóa ghi chú |

### 2.7 Người nói (Speaker Diarization)

Quản lý speaker trong cuộc họp: gán tên, đăng ký voice embedding (speaker memory qua ChromaDB).

| Method | Path | Chức năng |
|---|---|---|
| GET | `/api/meetings/:id/speakers` | Danh sách người nói + label (SPEAKER_1, SPEAKER_2, ...) |
| PUT | `/api/meetings/:id/speakers` | Cập nhật tên người nói |
| POST | `/api/meetings/:id/speakers/enroll` | Đăng ký voice profile mới (embedding vào speaker memory) |

### 2.8 Upload file và quản lý

Endpoint upload hỗ trợ rate limiting (`UPLOAD_RATE_LIMIT`, mặc định 20 req/phút). File được lưu trong `uploads/` và path được ghi vào database.

| Method | Path | Chức năng |
|---|---|---|
| POST | `/api/files/upload` | Upload file (rate limited) |
| GET | `/api/files/:id` | Download file |
| GET | `/api/files/:id/stream` | Stream file (cho playback) |

### 2.9 Export và tiện ích

| Method | Path | Chức năng |
|---|---|---|
| GET | `/api/meetings/:id/export` | Export transcript thành DOCX |
| GET | `/api/utilities/translate` | Trang HTMX — form dịch |
| POST | `/api/utilities/translate` | Dịch text (online: AI; offline: NLLB-200) |
| GET | `/api/utilities/translate/history` | Lịch sử dịch của user |
| GET | `/api/utilities/translate/history/:id` | Chi tiết dịch |
| DELETE | `/api/utilities/translate/history` | Xóa tất cả lịch sử |
| DELETE | `/api/utilities/translate/history/:id` | Xóa một bản dịch |

### 2.10 Cấu hình ASR (User ASR Configs)

Người dùng lưu nhiều ASR configs với các tham số VAD, chunk size, diarization, v.v. Config có thể đánh dấu mặc định riêng cho realtime và file transcription.

| Method | Path | Chức năng |
|---|---|---|
| GET | `/api/user-configs` | Danh sách config (JSON API) |
| GET | `/api/user-configs/default` | Lấy config mặc định |
| GET | `/api/user-configs/:id` | Chi tiết config |
| POST | `/api/user-configs` | Tạo config mới |
| PUT | `/api/user-configs/:id` | Cập nhật config |
| DELETE | `/api/user-configs/:id` | Xóa config |
| POST | `/api/user-configs/:id/default` | Đặt làm mặc định |

> Cùng một handler phục vụ thêm prefix `/api/asr-configs` (các trang HTMX: `/page`, `/new`, `/:id/edit`, `POST /:id/default-file`, `POST /:id/default-realtime`).

### 2.11 Cấu hình AI Provider

Người dùng cấu hình OpenAI-compatible endpoint (base_url, api_key, model) cho tính năng summary và action items.

| Method | Path | Chức năng |
|---|---|---|
| POST | `/api/ai-providers` | Tạo AI provider config |
| PUT | `/api/ai-providers/:id` | Cập nhật |
| DELETE | `/api/ai-providers/:id` | Xóa |
| POST | `/api/ai-providers/:id/default` | Đặt làm mặc định |
| POST | `/api/ai-providers/:id/test` | Kiểm tra provider đã lưu |
| POST | `/api/ai-providers/test` | Kiểm tra config từ form |

> Không có endpoint JSON list riêng; trang cấu hình dùng routes HTMX `/api/ai-providers/page`, `/new`, `/:id/edit`.

### 2.12 Thống kê và hệ thống

| Method | Path | Chức năng |
|---|---|---|
| GET | `/api/stats/dashboard` | Dashboard stats (meetings, transcriptions, storage) |
| GET | `/api/system/stt/health` | Health check Python ASR server |
| GET | `/api/system/stt/metrics` | Metrics từ ASR server (active sessions, memory) |
| GET | `/api/system/settings` | Trang HTMX — cài đặt hệ thống |

### 2.13 Quản lý người dùng (Admin)

| Method | Path | Chức năng |
|---|---|---|
| POST | `/api/register` | Đăng ký user mới (admin only) |
| GET | `/api/users` | Danh sách users (JSON API) |
| GET | `/api/users/:id` | Chi tiết user |
| PUT | `/api/users/:id` | Cập nhật user |
| DELETE | `/api/users/:id` | Xóa user |

> Trang quản lý dùng routes HTMX: `/api/users/management`, `/table`, `/new`, `/:id/edit`.

### 2.14 Quản lý tổ chức (Admin)

| Method | Path | Chức năng |
|---|---|---|
| GET | `/api/orgs` | Danh sách orgs (JSON API) |
| POST | `/api/orgs` | Tạo org mới |
| GET | `/api/orgs/:id` | Chi tiết org |
| PUT | `/api/orgs/:id` | Cập nhật org |
| DELETE | `/api/orgs/:id` | Xóa org |

> Trang quản lý dùng routes HTMX: `/api/orgs/management`, `/table`, `/new`, `/:id/edit`.

### 2.15 Routes HTMX (HTML pages)

Toàn bộ routes bắt đầu bằng tiền tố dưới đây phục vụ HTML partial cho giao diện SPA (HTMX swap), không phải JSON API:

| Method | Path | Chức năng |
|---|---|---|
| GET | `/api/meetings/dashboard`, `/meetings/new`, `/meetings/table`, `/meetings/stats`, `/meetings/:id/edit` | Trang danh sách/form meeting |
| GET | `/api/asr-configs/page`, `/asr-configs/new`, `/asr-configs/:id/edit` | Trang cấu hình ASR |
| POST | `/api/asr-configs/:id/default-file`, `/asr-configs/:id/default-realtime` | Đặt config mặc định cho file/realtime |
| GET | `/api/ai-providers/page`, `/ai-providers/new`, `/ai-providers/:id/edit` | Trang cấu hình AI provider |
| GET | `/api/users/management`, `/users/table`, `/users/new`, `/users/:id/edit` | Trang quản lý user |
| GET | `/api/orgs/management`, `/orgs/table`, `/orgs/new`, `/orgs/:id/edit` | Trang quản lý org |


## 3. FastAPI ASR Endpoints

Python ASR server (port 2001) cung cấp API cho transcription, feature flags, và monitoring. Toàn bộ endpoint (trừ `/`) yêu cầu xác thực `admin-token`.

### 3.1 Health & Monitoring

| Method | Path | Chức năng |
|---|---|---|
| GET | `/` | Thông tin server (version, model, session counts) |
| GET | `/health` | Health check — `{status, model, ...}` |
| GET | `/metrics` | Metrics JSON — `{active_sessions, memory_mb, timestamp}` (không phải Prometheus format) |

### 3.2 Feature Flags

| Method | Path | Chức năng |
|---|---|---|
| GET | `/feature-flags` | Danh sách feature flags + state |
| POST | `/feature-flags/{name}/toggle` | Toggle flag on/off (runtime) |

### 3.3 WebSocket: Realtime Transcription

| Method | Path | Chức năng |
|---|---|---|
| WS | `/asr` | Streaming transcription (binary protocol, JWT auth) — chi tiết tại mục 4 |

### 3.4 File Transcription (Batch)

| Method | Path | Chức năng |
|---|---|---|
| POST | `/transcribe_file` | Transcribe file(s) synchronously |
| POST | `/transcribe_file_async` | Queue file(s) cho async transcription |
| GET | `/transcription_tasks` | Danh sách task + status |
| GET | `/transcription_tasks/{task_id}` | Chi tiết task + kết quả |
| DELETE | `/transcription_tasks/{task_id}` | Xóa task đã hoàn thành |


## 4. Translation Server (Port 2002)

Translation server (NLLB-200, FastAPI) chạy trên port riêng, chỉ Go backend gọi qua HTTP.

| Method | Path | Chức năng |
|---|---|---|
| GET | `/health` | Health check |
| POST | `/translate` | Dịch text: `{text, source_lang, ...}` → `{translated_text}` |
| POST | `/ocr` | OCR ảnh: `file + lang` → `{text}` |


## 5. WebSocket Protocol: Binary Framing

### 5.1 Connection

Client kết nối tới Go backend (`GET /api/ws/transcribe`, relay qua `stt` client) hoặc trực tiếp Python ASR (`WS /asr`). Xác thực bằng JWT:
- Go backend: query param `?token=` hoặc `Authorization: Bearer`.
- Python ASR: query param `?token=` hoặc metadata message.

### 5.2 Message Format: Client → Server

Mỗi message là binary với cấu trúc:

```
[4 bytes: metadata_length (uint32 little-endian)]
[N bytes: JSON metadata]
[M bytes: PCM audio (int16, 16kHz)]
```

**Metadata JSON** (các key được server đọc — `ws_handler.py` + `cohere_server.py`):
```json
{
  "sampleRate": 16000,
  "user_id": "user123",
  "record_id": "rec456",
  "org_id": 1,
  "token": "<jwt_token_if_not_in_query_param>",
  "finalized": false,
  "language": "vi",
  "use_vad": true,
  "use_dedup": true,
  "use_diarization": true,
  "use_enhancement": false,
  "use_postprocess": false,
  "postprocess_model": "tourmii",
  "chunk_size": 3.0,
  "min_chunk_size": 0.6,
  "chunk_overlap": 0.4,
  "buffer_max_duration": 6.0,
  "silence_threshold": 0.6,
  "vad_threshold": 0.38,
  "diarization_interval": 8.0,
  "diarization_min_audio": 5.0,
  "force_commit_timeout": 2.5,
  "use_dual_model": false,
  "dual_model_strategy": "cohere"
}
```

**Giới hạn bảo mật** (`ws_handler.py`):
- `metadata_length` ≤ 1024 bytes
- Audio ≤ 10 MB/frame
- Tổng message ≤ 10 MB (`max_message_size`)
- Timeout nhận message: 300 giây

**Audio:** PCM int16 samples @ 16kHz, mono. Server parse thành `float32` array (scale ÷ 32768.0).

### 5.3 Message Format: Server → Client

Server gửi JSON. Message `type` thuộc enum `MessageType` (audio, transcription, status, error, flow_control).

**transcription** (kết quả realtime — `send_transcription`):
```json
{
  "type": "transcription",
  "committed_text": "Xin chào mọi người",
  "buffer_text": "hôm nay chúng ta",
  "segments": [
    {"text": "Xin chào mọi người", "start": 0.0, "end": 2.5, "speaker": "SPEAKER_0", "confidence": 0.98}
  ],
  "speakers": [
    {"speaker": "SPEAKER_0", "start": 0.0, "end": 12.0}
  ],
  "latency_ms": 245.3,
  "timestamp": 1752230400.123
}
```

- `committed_text`: Text đã chốt (committed tokens)
- `buffer_text`: Text còn trong buffer (chưa commit)
- `segments`: Các segment đã commit kèm speaker + timestamp + confidence
- `speakers`: Danh sách người nói với time boundaries
- `latency_ms`: Độ trễ xử lý (ms)

**status** (trạng thái session — `send_status`):
```json
{"type": "status", "status": "processing|closing|...", "details": {}, "timestamp": ...}
```

**flow_control** (backpressure — `send_flow_control`):
```json
{
  "type": "flow_control",
  "action": "pause|slow_down",
  "reason": "...",
  "queue_size": 18,
  "recommended_interval_ms": 1000,
  "timestamp": ...
}
```

- `pause`: queue đạt `max_queue_size` (mặc định 20) — client nên tạm dừng
- `slow_down`: queue vượt `backpressure_threshold` (mặc định 15) — client tăng khoảng cách gửi
- `recommended_interval_ms`: 500 (GREEN) / 1000 (YELLOW) / 2000 (RED)

**error** (lỗi — `send_error`):
```json
{"type": "error", "error": "message", "error_code": "AUTH_FAILED|TIMEOUT|MESSAGE_TOO_LARGE|...", "timestamp": ...}
```

### 5.4 Dòng chảy session

1. Client connects → Server accepts, awaits first message
2. Client gửi các binary frame (metadata trong frame đầu tiên) → Server khởi tạo adapter
3. Server xử lý audio, gửi `transcription` messages theo từng chunk commit
4. Client set `finalized: true` trong metadata frame cuối → Server commit buffer, gửi transcription cuối
5. Server gửi `status: closing` → đóng connection


## 6. Mô hình dữ liệu: SQLite + GORM

### 6.1 Các thực thể chính

Hệ thống sử dụng SQLite (file `enotebook.db` mặc định) với ORM GORM (driver `github.com/glebarez/sqlite` — pure Go, không cần CGO). Auto-migration chạy tự động khi backend khởi động.

**User** — Người dùng hệ thống
- `id` (PK)
- `username` (unique, not null)
- `full_name` (not null, default `''`)
- `email` (text)
- `password` (bcrypt hash, not null, excluded from JSON)
- `org_id` (FK → Org, default: 1)
- `role` (enum: "admin" | "member", default: "member")
- `created_at`, `updated_at`

**Org** — Tổ chức
- `id` (PK), `name` (not null), `description` (text), `created_at`, `updated_at`

**Meeting** — Cuộc họp
- `id` (PK)
- `title` (not null)
- `description` (text)
- `start_time` (not null), `end_time`
- `user_id` (FK → User, not null)
- `status` (enum: "pending" | "processing" | "completed", default: "pending")
- `source` (enum: "meeting" | "file_upload", default: "meeting")
- `task_id` (string, ID từ Python ASR task queue)
- `created_at`, `updated_at`

**Transcript** — Bản ghi phiên âm
- `id` (PK)
- `meeting_id` (FK → Meeting, not null)
- `text` (text, full transcript)
- `rich_text` (text, định dạng rich text)
- `segments` (text/JSON, danh sách segment objects)
- `speakers` (text/JSON, danh sách speaker objects)
- `original_text` (text, trước chỉnh sửa)
- `created_at`, `updated_at`

**Segment** (JSON bên trong Transcript.segments)
- `text` (string), `start` (float, giây), `end` (float, giây), `speaker` (string), `confidence` (float, 0–1)

**Speaker** — Người nói trong một cuộc họp (bảng riêng)
- `id` (PK), `meeting_id` (FK → Meeting, not null)
- `label` (string, e.g. "SPEAKER_1"), `name` (string, e.g. "Nguyễn Văn A")

**Correction** — Bản chỉnh sửa (active learning)
- `id` (PK)
- `transcript_id` (FK → Transcript, not null)
- `original_text` (text), `corrected_text` (text)
- `segment_index` (int, nullable), `speaker`, `start`, `end` (nullable)
- `error_type` (string, optional)
- `delta_chars` (int), `delta_words` (int)
- `wer` (float), `cer` (float)
- `created_at`

**File** — File audio upload
- `id` (PK), `filename` (not null), `path` (not null, trong `uploads/`)
- `meeting_id` (FK → Meeting, not null), `created_at`

**UserAsrConfig** — Cấu hình ASR per user
- `id` (PK), `user_id` (FK → User, not null)
- `name` (default: "Mặc định")
- `is_default`, `is_default_realtime`, `is_default_file` (bool)
- Audio flags: `use_vad` (default true), `use_dedup` (default true), `use_enhancement` (default false), `use_diarization` (default true), `use_postprocess` (default false), `use_dual_model` (default false), `dual_model_strategy` (default "cohere"), `postprocess_model` (default "tourmii")
- Parameters: `vad_threshold` (0.38), `chunk_size` (3.0), `min_chunk_size` (0.6), `chunk_overlap` (0.4), `silence_threshold` (0.5), `buffer_max_duration` (6.0), `force_commit_timeout` (2.5), `dedup_overlap` (0.5)
- Diarization: `diarization_interval` (8.0), `diarization_min_audio` (5.0), `min_speakers` (0), `max_speakers` (0)
- `language` (default: "vi"), `created_at`, `updated_at`

**AIProviderConfig** — OpenAI-compatible provider config
- `id` (PK), `user_id` (FK → User, not null)
- `name` (not null), `base_url` (not null), `api_key` (text, excluded from JSON), `model` (not null)
- `is_default` (default false), `is_enabled` (default true)
- `created_at`, `updated_at`

**MeetingAISummary** — Tóm tắt AI (unique per meeting)
- `id` (PK)
- `meeting_id` (FK → Meeting, unique, not null), `user_id` (FK → User, not null)
- `model` (text), `transcript_hash` (text)
- `overview` (text), `key_points_json`, `decisions_json`, `action_items_json` (text/JSON)
- `created_at`, `updated_at`

**MeetingNote** — Ghi chú cuộc họp
- `id` (PK), `meeting_id` (FK), `user_id` (FK)
- `timestamp` (float, giây), `content` (text), `created_at`

**Translation** — Lịch sử dịch
- `id` (PK), `user_id` (FK, index)
- `source_lang` (default "auto"), `mode` (enum "online"|"offline", default "online"), `input_type` (enum "text"|"image", default "text")
- `source_text`, `result_text`, `created_at`

**SpeakerProfile** — Profile người nói (org-scoped, speaker memory)
- `id` (PK), `org_id` (FK → Org, not null, index)
- `display_name` (not null, index), `created_by` (FK → User, not null)
- `created_at`, `updated_at`

**SpeakerEmbedding** — Voice embedding (Chroma vector store)
- `id` (PK)
- `profile_id` (FK → SpeakerProfile, not null, index)
- `org_id` (FK → Org, not null, index)
- `source_meeting_id` (FK → Meeting, optional), `source_label` (e.g. "SPEAKER_0")
- `vector_json` (text/JSON, excluded from JSON), `dimensions` (int)
- `created_at`

### 6.2 Mối quan hệ

```text
Org 1──n User
Org 1──n Meeting
Org 1──n SpeakerProfile

User 1──n Meeting
User 1──n UserAsrConfig
User 1──n AIProviderConfig
User 1──n MeetingNote
User 1──n Translation

Meeting 1──1 Transcript (logical)
Meeting 1──n Speaker
Meeting 1──n File
Meeting 1──1 MeetingAISummary (unique)
Meeting 1──n MeetingNote
Meeting 1──n Correction

Transcript 1──n Correction
SpeakerProfile 1──n SpeakerEmbedding
```

### 6.3 Thiết kế lưu trữ

**Denormalization:** Segments và Speakers được lưu dưới dạng JSON array trong bảng Transcript, tránh join phức tạp và tối ưu cho realtime updates — phù hợp quy mô single-node SQLite.

**Audio files:** Bảng `File` chỉ lưu metadata + đường dẫn; file thực tế nằm trong thư mục `uploads/`.

**Vector embeddings:** `SpeakerEmbedding.vector_json` lưu vector nội bộ (backup), đồng thời được push tới ChromaDB để vector search (speaker memory).

**Active Learning:** Bảng `Correction` thu thập bản chỉnh sửa từ người dùng làm dataset fine-tuning trong tương lai; mỗi bản ghi kèm error type, WER/CER.

### 6.4 Lưu ý triển khai

SQLite được chọn vì tính đơn giản và pure-Go driver (không cần CGO/GCC), phù hợp single-node.

Nếu mở rộng multi-node (PostgreSQL):
- Chuyển driver GORM từ `github.com/glebarez/sqlite` sang `gorm.io/driver/postgres`
- Cấu hình connection string qua biến môi trường
- Model definitions tương thích (GORM handles dialects)

Backup: SQLite có thể backup bằng file copy (đảm bảo không có active connection) hoặc `sqlite3 .dump` cho logical backup.


Chương tiếp theo (Chương 5) sẽ trình bày quá trình triển khai, đánh giá hiệu năng, benchmark kết quả, và các bài học rút ra từ vận hành hệ thống.