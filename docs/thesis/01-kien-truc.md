# 01. Kiến trúc hệ thống

**Thuộc bộ tài liệu**: E-Notebook — thiết kế hệ thống
**Nội dung**: Nguyên tắc kiến trúc, tổng quan, các lớp (client / Go backend / Python ASR), session lifecycle, bảo mật.


## 1. Nguyên tắc kiến trúc: hybrid stack, tách ASR, streaming-first

Kiến trúc E-Notebook tuân theo năm nguyên tắc cơ bản, quyết định cách các thành phần phân chia trách nhiệm và giao tiếp:

| Nguyên tắc | Áp dụng |
|---|---|
| **Hybrid stack** | Go cho API/web (hiệu năng, binary đơn), Python cho AI/ASR (hệ sinh thái ML). Mỗi lớp dùng ngôn ngữ mạnh nhất. |
| **Tách ASR khỏi web** | Python ASR là service độc lập (port 2001), Go backend đóng vai client — thay model/engine không ảnh hưởng web. |
| **Streaming-first** | Toàn bộ pipeline realtime hướng chunk: audio vào → kết quả ra liên tục, không chờ hết câu. |
| **Stateless services, stateful DB** | Go backend không giữ trạng thái phiên; SQLite + ChromaDB là nơi lưu trữ. |
| **Chunk-based processing** | Âm thanh chia chunk theo VAD; mỗi chunk gây một lần transcription; kết quả chồng lấp được dedup. |

Việc lựa chọn hybrid stack cho phép sử dụng điểm mạnh của từng ngôn ngữ: Go cung cấp khả năng biên dịch sẵn và hiệu năng cao cho lớp web, trong khi Python mang lại hệ sinh thái máy học phong phú với PyTorch, transformers, và các thư viện audio xử lý được kiểm chứng. Điều này giảm áp lực phát triển và tăng tính bảo trì.


## 2. Kiến trúc tổng thể: client, Go backend, Python ASR

![Hình 2.1. Kiến trúc ba lớp E-Notebook với luồng HTTP và WebSocket giữa các thành phần.](figures/fig-architecture.png)

Hình 2.1 minh họa cấu trúc ba lớp của hệ thống. Client (trình duyệt) giao tiếp với Go Backend (port 8080) qua HTTP/HTMX cho CRUD và qua WebSocket binary cho realtime streaming. Go Backend lại kết nối với Python ASR (port 2001) cũng qua WebSocket để relay audio và nhận transcript. Dữ liệu được lưu trong SQLite (backend) và ChromaDB (speaker embeddings).

```
+------------------------------------------+
| CLIENT (Browser)                          |
| HTMX + Alpine.js + AudioWorklet           |
| MediaRecorder + WebSocket                 |
+------------------+-----------------------+--------------------+
                   | HTTP/HTMX (JWT Bearer) |  WebSocket binary
                   v                        v
+----------------------------------------------------------------+
| GO BACKEND (Fiber, :8080)                                      |
|  cmd/main.go      - routes, static, middleware                 |
|  handlers         - user, org, meeting, file, note,            |
|                     asr-config, ai-provider, stats,            |
|                     utilities, settings, auth, middleware(JWT) |
|  services         - meeting, file, auth, ai, correction,       |
|                     speaker-memory, stats, org, user,          |
|                     translation-client                          |
|  models (GORM)    - User, Org, Meeting, Transcript, File,      |
|                     Speaker, UserAsrConfig, AIProviderConfig,  |
|                     MeetingNote, Translation, Correction,      |
|                     MeetingAiSummary, SpeakerMemory             |
|  stt/stt_client   - client goi Python ASR                      |
+----------+----------------------+-----------------------------+
           | HTTP                  | WS binary relay
           v                       v
+---------------------+  +-------------------------------------+
| SQLite (GORM)       |  | PYTHON ASR (FastAPI, :2001)         |
| meetings,           |  |  cohere_server.py   - entry point   |
| transcripts,        |  |  ws_handler.py      - WS protocol   |
| files, users, notes |  |  session_manager_v2 - session       |
+---------------------+  |  realtime_adapter   - engine wiring |
                         |  feature_flags      - flags         |
                         |  +-----------------------------+    |
                         |  | cohere_asr/ (core engine)   |    |
                         |  | realtime_transcriber.py     |    |
                         |  | transcription_engine.py     |    |
                         |  | chunk_builder.py            |    |
                         |  | deduplication.py            |    |
                         |  | dual_model_engine.py        |    |
                         |  | streaming_diarization.py    |    |
                         |  | speaker_memory.py           |    |
                         |  | noise_gain.py               |    |
                         |  | token_committer.py          |    |
                         |  | vad_utils.py / ten_vad.py   |    |
                         |  | streaming_config.py         |    |
                         |  +-----------------------------+    |
                         +----------------+--------------------+
                                          |
                  +------------------------+----------------+
                  | ChromaDB (:8000)  speaker memory        |
                  | Translation service (:2002) NLLB        |
                  | Nginx HTTPS proxy (:8443)               |
                  +------------------------------------------+
```

Ba lớp này hợp tác xác định cách dữ liệu chảy: trình duyệt ghi âm và gửi chunk audio tới Go Backend, mà backend relay sang Python ASR; ASR xử lý qua pipeline (VAD → dual-model → dedup → diarization) rồi trả kết quả ngược lại backend; backend lưu vào database và render UI. Cách tách này cho phép backend stateless, trong khi Python ASR giữ session streaming độc lập.


## 3. Lớp Client: HTMX + Alpine.js + AudioWorklet

### 3.1 Công nghệ frontend và vai trò từng thành phần

HTMX xử lý mọi tương tác dữ liệu: các sự kiện `hx-get`, `hx-post`, `hx-target` được server xử lý, trả về HTML fragment mà HTMX swap vào DOM mà không cần render JSON client-side. Alpine.js quản lý trạng thái UI thuần túy như active tab, sidebar state, dark mode toggle. AudioWorklet + AudioContext capture micro và cắt PCM 16-bit thành chunk. MediaRecorder ghi archive blob song song, được upload khi kết thúc phiên.

| Công nghệ | Vai trò |
|---|---|
| HTMX | Mọi tương tác dữ liệu qua `hx-get` / `hx-post` / `hx-target` — server trả HTML fragment, htmx swap vào DOM. |
| Alpine.js | Trạng thái UI thuần túy: `activeTab`, `sidebarOpen`, dark mode toggle. |
| AudioWorklet + AudioContext | Capture micro, cắt chunk PCM 16-bit. |
| MediaRecorder | Ghi archive blob song song với streaming (upload khi kết thúc). |

### 3.2 Luồng realtime trong browser (app.js)

Khi người dùng nhấn nút ghi âm, trình duyệt thực hiện một chuỗi bước: (1) gọi `startRecording()` để khởi tạo `getUserMedia` và `AudioContext`; (2) khởi động `AudioWorkletProcessor` (từ `audio_processor_worklet.js`) để xử lý audio frame từ micro; (3) mở kết nối WebSocket tới `/api/ws/transcribe`; (4) mỗi frame audio được encode thành binary frame `[metadata JSON][PCM int16]` và gửi qua WebSocket; (5) khi nhận JSON transcription từ server, `handleMessage()` render vào `#transcript-output`; (6) đồng thời MediaRecorder tạo blob archive, được upload khi người dùng nhấn stop.

```
startRecording() -> getUserMedia -> AudioContext
  -> AudioWorkletProcessor (audio_processor_worklet.js) -> PCM chunk
  -> mở WebSocket /api/ws/transcribe
  -> mỗi chunk: gửi binary frame [metadata JSON][PCM int16]
  -> nhận JSON transcription -> handleMessage() render vào #transcript-output
  -> MediaRecorder tạo blob archive -> upload khi stop
```

### 3.3 Cấu trúc file frontend

| File | Vai trò |
|---|---|
| `backend/public/index.html` | SPA shell: sidebar nav, main-area, recorder-area, login overlay |
| `backend/public/static/js/app.js` | Auth, HTMX config, recording, tab switching, transcript render |
| `backend/public/static/css/app.css` | Design system (Tactical Workstation) |
| `backend/public/vendor/` | htmx, alpinejs, chart.js, font-awesome |
| `web/audio_processor_worklet.js` | AudioWorklet xử lý micro |
| `web/live_transcription.html` | Trang demo transcription độc lập |


## 4. Lớp Go Backend: Fiber, :8080

### 4.1 Entry point: cmd/main.go

Khởi động backend theo năm bước tuần tự: (1) load config từ env (`config.Config`); (2) khởi tạo SQLite + auto-migrate models (`database.Db`); (3) đăng ký middleware (JWT auth, CORS, static files); (4) đăng ký toàn bộ routes (chi tiết tại `04-api-du-lieu.md`); (5) phục vụ `public/` làm static web + SPA shell.

### 4.2 Lớp Handler: phân quyền và routing

Mỗi handler nhận `*fiber.Ctx`, phân quyền qua middleware, gọi service, trả JSON hoặc HTML fragment. Việc tách handler và service cho phép reuse logic và test độc lập.

| Handler | Nhóm tính năng |
|---|---|
| `user_handler.go` | login, users CRUD (admin) |
| `org_handler.go` | orgs CRUD (admin) |
| `meeting_handler.go` | meetings CRUD, transcribe, streaming WS, dashboard, transcript render, notes |
| `file_handler.go` | upload file, phục vụ file có bảo vệ |
| `note_handler.go` | ghi chú meeting CRUD |
| `asr_config_handler.go` | per-user ASR presets |
| `ai_provider_handler.go` | AI provider config (summary/action items) |
| `stats_handler.go` | dashboard stats |
| `utilities_handler.go` | dịch thuật, translate history |
| `settings_handler.go` | system settings |
| `middleware.go` | JWT auth middleware + role checks |

### 4.3 Lớp Service: business logic

Lớp service chứa business logic tách biệt khỏi HTTP transport:

```text
meeting_service.go       - business logic meeting + transcript
file_service.go          - luu file, doc file, xoa
auth_service.go          - hash password, JWT generate/verify
ai_service.go            - OpenAI-compatible chat completions (summary)
correction_service.go    - transcript correction tracking (WER/CER)
speaker_memory_service.go- quan ly speaker labels
stats_service.go         - dashboard metrics
translation_client.go    - goi Translation service
user_service.go          - users CRUD
org_service.go           - orgs CRUD
meeting_ai_summary_service.go - luu AI summary
```

### 4.4 STT Client: stt/stt_client.go

Go backend giao tiếp với Python ASR qua hai đường: HTTP cho file transcription (đồng bộ/bất đồng bộ), WebSocket cho realtime. Kết nối Python ASR được quản lý qua connection pool; `TranscribeAudio` gọi `POST /transcribe_file` (đồng bộ); `TranscribeAudioAsync` gọi `POST /transcribe_file_async` + poll task status; streaming relay WS browser → Python ASR, nhận kết quả → lưu Transcript.


## 5. Lớp Python ASR: FastAPI, :2001

### 5.1 Entry: cohere_server.py

FastAPI app với `lifespan()` quản lý vòng đời resource. CLI args chính: `--host --port --language --device --use-vad-chunking --use-diarization --use-dedup --use-enhancement --vad-threshold --min-chunk-size --buffer-trimming-sec --diarization-interval`.

Startup sequence tuân theo sáu bước: (1) khởi tạo `SessionManagerV2(max_sessions=12, stale_timeout=300s, cleanup_interval=60s)`; (2) load `FeatureFlagManager` từ config JSON + env override; (3) backend factory tạo `CohereASR` (CohereLabs/cohere-transcribe-03-2026); (4) Gipformer backend lazy-load (models/gipformer-65m, fallback None); (5) warmup: transcribe 1 giây silence (khởi tạo GPU kernels); (6) spawn 2 transcription_worker (async task queue).

```text
1. SessionManagerV2(max_sessions=12, stale_timeout=300s, cleanup_interval=60s)
2. FeatureFlagManager (config/feature_flags.json + env override)
3. backend_factory -> CohereASR (CohereLabs/cohere-transcribe-03-2026)
4. Gipformer backend lazy-load (models/gipformer-65m, fallback None)
5. Warmup: transcribe 1 giây silence (khoi tao GPU kernels)
6. Spawn 2 transcription_worker (async task queue)
```

### 5.2 Pipeline realtime (chi tiết tại 03-nghien-cuu.md)

![Hình 2.2. Luồng realtime pipeline: WebSocket frame → audio buffer → VAD chunking → dual-model transcription → dedup → diarization → JSON output.](figures/fig-rt-pipeline.png)

Hình 2.2 biểu diễn pipeline realtime. WebSocket frame binary được decode thành metadata và PCM audio. Âm thanh qua noise_gain (WebRTC) vào StreamingSession.audio_buffer. StreamingVADChunkBuilder (Silero VAD) phát hiện âm thanh và cắt chunk. Mỗi chunk vào TranscriptionEngine với dual-model (Cohere + Gipformer chạy song song, chọn kết quả theo agreement). Kết quả qua StreamingDeduplicator (loại n-gram overlap), TokenCommitter (finalize confidence/timeout), StreamingDiarization (PyAnnote + SpeakerMemory/ChromaDB). TranscriptionResult {committed_text, buffer_text, segments, speakers, latency_ms} được gửi WebSocket.

```text
WS binary frame -> insert_audio()
  -> noise_gain (WebRTC) -> StreamingSession.audio_buffer
  -> StreamingVADChunkBuilder (Silero VAD) -> AudioChunk
  -> TranscriptionEngine.transcribe_chunks()
       (dual-model: Cohere + Gipformer song song, agreement-based chon)
  -> StreamingDeduplicator (n-gram overlap removal)
  -> TokenCommitter (confidence/timeout -> finalize tokens)
  -> StreamingDiarization (PyAnnote + SpeakerMemory/ChromaDB)
  -> TranscriptionResult {committed_text, buffer_text, segments, speakers, latency_ms}
  -> WS send_json
```

### 5.3 Session lifecycle: SessionManagerV2

![Hình 2.3. Session lifecycle: INITIALIZING → ACTIVE → FINALIZING → (remove).](figures/fig-seq-realtime.png)

Hình 2.3 minh họa vòng đời session. Session được tạo khi WebSocket connect (`create_session`), trạng thái `INITIALIZING`. Sau khi đọc metadata, phiên chuyển sang `ACTIVE`. Khi `finalized=true` hoặc disconnect, trạng thái `FINALIZING`. Sau đó gọi `remove_session()`: cleanup → đóng WS → xóa khỏi dict.

| Trạng thái | Chuyển tiếp |
|---|---|
| `INITIALIZING` | được tạo khi WS connect (`create_session`) |
| `ACTIVE` | sau khi đọc metadata, xác nhận phiên hợp lệ |
| `FINALIZING` | khi `finalized=true` hoặc disconnect |
| (xóa) | `remove_session()`: gọi `transcriber.finish()` → đóng WS → xóa khỏi dict |

Stale cleanup mỗi 60s: xóa session `status==CLOSED` hoặc idle > 300s. GPU concurrency được bảo vệ bởi `asyncio.Semaphore(max_sessions)`.

### 5.4 Feature flags: feature_flags.py

| Flag | Default | Mô tả |
|---|---|---|
| `use_new_realtime` | enabled 100% | Dùng engine realtime mới |
| `enable_backpressure` | enabled 100% | Điều khiển backpressure WebSocket |
| `enable_diarization` | enabled 100% | Bật diarization |
| `enable_metrics` | enabled 100% | Thu metrics |
| `enable_streaming_dedup` | **disabled** | Dedup streaming (enforce trong code) |

Override qua env `FEATURE_<NAME>` / `FEATURE_<NAME>_PERCENTAGE`, config JSON, hoặc API toggle. Percentage rollout dùng `md5(context) % 100 < percentage`.


## 6. Bảo mật: JWT, TLS, giới hạn request

| Lớp | Cơ chế |
|---|---|
| Go backend | JWT Bearer (Authorization header); WS dùng `?token=` query param |
| JWT | HS256, claims: `user_id`, `username`, `role`, `org_id`, expiry 72h |
| Role | `admin` / `member`; routes user/org chỉ admin |
| File protected | File audio/download cần token (URL có `?token=`) |
| ASR WS | JWT qua query string hoặc metadata `{"token": ...}`; thiếu → `AUTH_FAILED` + close |
| Giới hạn | metadata ≤ 1024 B, audio ≤ 10 MB / frame, max file upload 100 MB |
| CORS | `ALLOWED_ORIGINS` (config), mặc định `*` |
| Upload limit | `UPLOAD_RATE_LIMIT` (20/period), `MAX_UPLOAD_MB` (200) |
| HTTPS | Nginx reverse proxy (8443), self-signed cert auto-generate nếu thiếu |


## 7. Nhận xét thiết kế: điểm mạnh và hạn chế

**Điểm mạnh**:
- Tách bạch web/AI → thay model ASR không đụng web; CI/CD độc lập.
- Streaming-first: độ trễ thấp, trải nghiệm realtime tốt.
- Speaker memory xuyên phiên: chất lượng diarization tăng theo thời gian.

**Điểm cần lưu ý (hạn chế)**:
- `ws_handler.py` có enum `MessageType`/`FlowControlStatus` nhưng loop chính gọi `send_json` trực tiếp — phần đó là legacy/dead code.
- 4/5 feature flags không được enforce trong code (chỉ `enable_streaming_dedup` có check thực tế).
- Session `IDLE`/`ERROR` được định nghĩa nhưng không có setter trong luồng hiện tại.

Hạn chế này sẽ được giải quyết trong chương sau, nơi trình bày lý do lựa chọn từng công nghệ và cách chúng hỗ trợ các nguyên tắc kiến trúc nêu trên.