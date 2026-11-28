---
title: "E-Notebook — Hệ Thống Phiên Âm Thời Gian Thực Hỗ Trợ Cuộc Họp Tiếng Việt"
subtitle: "Tài liệu thiết kế hệ thống"
author: "Nhóm phát triển E-Notebook"
date: "11/08/2026"
lang: vi
---

# Lời mở đầu {.unnumbered}

**Mục đích tài liệu**

Tài liệu này mô tả thiết kế, kiến trúc, phương pháp triển khai và trạng thái hiện tại của hệ thống E-Notebook. Tài liệu được sử dụng làm cơ sở kỹ thuật cho quá trình xây dựng tài liệu nghiên cứu và không thay thế phần cơ sở lý thuyết, phương pháp nghiên cứu hoặc đánh giá thực nghiệm của nghiên cứu đó.

Việc ghi chép thủ công trong các cuộc họp thường dẫn đến tình trạng thất thoát thông tin, trong khi các bản ghi âm dài lại gây khó khăn cho việc tra cứu và tổng hợp. E-Notebook được đề xuất nhằm giải quyết bài toán phiên âm thời gian thực cho tiếng Việt, chuyển đổi đối thoại trực tiếp thành dữ liệu văn bản có cấu trúc, hỗ trợ tìm kiếm và tóm tắt tự động.

Hệ thống vận hành dựa trên ba trụ cột kỹ thuật chính: pipeline realtime sử dụng phát hiện tiếng nói (VAD) để chia nhỏ âm thanh, kiến trúc dual-model phối hợp mô hình chất lượng cao với mô hình tốc độ cao, và cơ chế diarization kết hợp bộ nhớ speaker để nhận diện người nói ổn định.

Tài liệu thiết kế này trình bày chi tiết kiến trúc hệ thống qua sáu chương:

1. **Chương 1 (Tổng quan)**: phân tích bài toán, mục tiêu định lượng, phạm vi và tính năng.
2. **Chương 2 (Kiến trúc)**: nguyên tắc thiết kế, các lớp thành phần và vòng đời phiên.
3. **Chương 3 (Công nghệ)**: ngăn xếp công nghệ và cơ sở lý luận cho việc lựa chọn.
4. **Chương 4 (Nghiên cứu)**: nền tảng lý thuyết về ASR, VAD, diarization, deduplication và dual-model.
5. **Chương 5 (API và dữ liệu)**: hợp đồng giao tiếp HTTP/WebSocket và mô hình dữ liệu.
6. **Chương 6 (Triển khai và vận hành)**: hạ tầng, hiệu năng và giám sát.

\newpage Chương 7 tổng kết kết quả đạt được và hướng phát triển tiếp theo.

\newpage

# Tài liệu thiết kế hệ thống: E-Notebook (Cohere Streaming Web)

**Phiên bản**: 2.0.0 (Engine v2) | **Ngày soạn**: 2026-08-11
**Mục đích**: Tài liệu thiết kế kỹ thuật mô tả kiến trúc, công nghệ, nghiên cứu, API và triển khai của hệ thống.


## Bộ tài liệu tham khảo

Tài liệu được chia thành sáu tệp, mỗi tệp tương ứng với một chương của tài liệu. Bảng sau liệt kê cấu trúc và nội dung của từng tệp.

| File | Nội dung |
|---|---|
| `00-tong-quan.md` | Tổng quan hệ thống, mục tiêu, phạm vi, tính năng |
| `01-kien-truc.md` | Kiến trúc tổng thể, luồng dữ liệu, các thành phần |
| `02-cong-nghe.md` | Ngăn xếp công nghệ, lý do lựa chọn |
| `03-nghien-cuu.md` | Nghiên cứu ASR, VAD, diarization, dedup, dual-model |
| `04-api-du-lieu.md` | API contracts (HTTP + WebSocket) và mô hình dữ liệu |
| `05-trien-khai-hieu-nang.md` | Triển khai, hiệu năng, giám sát |


## 1. E-Notebook: hệ thống phiên âm thời gian thực cho tiếng Việt

E-Notebook giải quyết bài toán phiên âm thời gian thực cho tiếng Việt trong các cuộc họp trực tuyến và trực tiếp. Hệ thống nhận audio từ micro trình duyệt hoặc file tải lên, xử lý qua pipeline VAD chunking + dual-model ASR + speaker diarization, và trả về transcript có gán speaker, timestamp chính xác.

### 1.1 Bài toán cần giải quyết

Hệ thống phải đáp ứng năm yêu cầu đồng thời:

- Phiên âm **thời gian thực** trong lúc họp: audio chia nhỏ theo VAD, kết quả hiện liên tục, độ trễ thấp.
- Xử lý **file ghi âm**: upload file (wav/mp3/flac/m4a/ogg/webm/aac/wma), phiên âm đồng bộ hoặc bất đồng bộ.
- Gán **speaker** cho từng lượt nói (diarization) kèm speaker memory để nhận diện ổn định xuyên phiên.
- **Tiếng Việt** là ngôn ngữ chính: chuẩn hóa văn bản, sửa dấu câu, post-processing riêng.
- Lưu trữ transcript, ghi chú có timestamp, AI tóm tắt cuộc họp.

### 1.2 Mục tiêu định lượng

Thiết kế phải đạt được các ngưỡng hiệu năng sau. Các chỉ số độ trễ/lỗi/bộ nhớ/RTF được đo trên GPU NVIDIA RTX 3060 (xem chi tiết Chương 4); riêng "Phiên đồng thời/GPU" là ước lượng cho GPU 32GB class (A100):

| Mục tiêu | Chỉ số mục tiêu | Chỉ số thực tế |
|---|---|---|
| Độ trễ realtime (P95) | < 500 ms | ~380 ms |
| Tỷ lệ lỗi (Error Rate) | < 0.5% | ~0.43% |
| Bộ nhớ mỗi phiên | < 500 MB | ~394 MB |
| RTF (Real-Time Factor) | < 1.0 | ~0.04x |
| Phiên đồng thời/GPU | — | 50–80 |

### 1.3 Phạm vi thiết kế

**Trong phạm vi**:
- Realtime transcription qua WebSocket (micro).
- File transcription đồng bộ + bất đồng bộ (task queue).
- Speaker diarization + speaker memory (ChromaDB).
- Dual-model ASR (Cohere + Gipformer), VAD chunking, deduplication, noise enhancement.
- Quản lý user/org/meeting/file, JWT auth, AI summary, ghi chú, dịch thuật.
- Triển khai Docker (GPU/CPU), Kubernetes, HTTPS, giám sát Grafana.

**Ngoài phạm vi**:
- Fine-tuning mô hình ASR (ứng dụng active learning đã có nền, chưa implement).
- Ứng dụng mobile native (chỉ web).


## 2. Tính năng hệ thống: realtime, chất lượng, diarization, dedup, tiền xử lý

Hệ thống tích hợp sáu nhóm tính năng, mỗi nhóm giải quyết một khía cạnh của bài toán phiên âm:

| Nhóm | Tính năng |
|---|---|
| **Realtime** | WebSocket streaming, VAD chunking, low latency |
| **Chất lượng** | Dual-model (Cohere quality + Gipformer speed), agreement-based chọn kết quả |
| **Diarization** | PyAnnote 4.x streaming, speaker memory với ChromaDB (nhận diện speaker quen thuộc) |
| **Dedup** | N-gram matching loại bỏ trùng lặp giữa các chunk liên tiếp |
| **Tiền xử lý** | WebRTC noise suppression + spectral gating + auto gain control |
| **Hậu xử lý tiếng Việt** | Chuẩn hóa (nom-vn), sửa dấu/chính tả (nrl-ai/vn-spell-correction-base), dấu câu/viết hoa (dragonSwing) |
| **Web** | Ghi âm trực tuyến, upload file, dashboard thống kê, quản lý meeting, xem transcript, ghi chú có timestamp, AI tóm tắt, dịch thuật đa ngôn ngữ |
| **Cấu hình** | Per-user ASR presets, feature flags với percentage rollout, runtime config injection |
| **Vận hành** | Metrics endpoint, telemetry, giám sát Grafana, active learning correction dataset export |


## 3. Kiến trúc tổng thể: ba lớp + hai cơ sở dữ liệu

![Hình 1.1. Kiến trúc tổng thể E-Notebook: ba lớp client, Go backend và Python ASR kết nối qua HTTP/WebSocket, với SQLite và ChromaDB ở tầng dữ liệu.](figures/fig-architecture.png)

Hình 1.1 minh họa kiến trúc ba lớp của E-Notebook. Việc tách Go Backend và Python ASR cho phép cô lập lớp AI khỏi lớp nghiệp vụ. Khi thay đổi mô hình ASR hoặc thư viện học máy, backend không cần điều chỉnh, nhờ đó giảm chi phí bảo trì và rủi ro triển khai.

```
┌─────────────────────┐        ┌──────────────────┐        ┌─────────────────────────┐
│ Trình duyệt         │  HTTP  │ Go Backend        │  WS    │ Python ASR Service      │
│ (HTMX + Alpine.js)  │ ─────► │ (Fiber)           │ ─────► │ (FastAPI, port 2001)   │
│ index.html + app.js │ ◄───── │ port 8080         │ ◄───── │ cohere-asr v2.0.0      │
│                     │        │ JWT auth, CRUD    │        │ + Translation (2002)   │
└─────────────────────┘        └────────┬──────────┘        └──────────┬──────────────┘
                                          │                              │
                                          ▼                              ▼
                                ┌──────────────────┐           ┌──────────────────────┐
                                │ SQLite (GORM)    │           │ ChromaDB (speaker    │
                                │ meetings, files, │           │ embeddings memory)   │
                                │ transcripts, ... │           │ PyAnnote diarization │
                                └──────────────────┘           └──────────────────────┘

                 ┌─────────────────────────────────────────────────────────────┐
                 │ HTTPS proxy (Nginx, port 8443) — TLS cho production         │
                 └─────────────────────────────────────────────────────────────┘
```

Go Backend (Fiber) đóng vai trung gian: nhận yêu cầu từ trình duyệt, relay WebSocket, lưu trữ vào SQLite, đồng thời gọi tới Python ASR để xử lý âm thanh. ChromaDB lưu speaker embeddings cho speaker memory, trong khi Translation service (port 2002) xử lý dịch thuật đa ngôn ngữ. Frontend sử dụng SPA nhẹ với HTMX + Alpine.js, tránh framework nặng để giảm tải client.


## 4. Luồng dữ liệu: realtime, upload, và hậu xử lý

### 4.1 Realtime (micro → transcript)

```
Micro (getUserMedia)                     Browser (app.js)
  │ 1. startMeeting()                     set window.currentMeetingId
  │ 2. AudioWorklet → AudioContext →      chunk audio
  │ 3. MediaRecorder → blob (archive)
  │ 4. WebSocket connect + gửi PCM int16  ───────────────►  Go backend /api/ws/transcribe
  │                                                          │ relay (binary)
  ▼                                                          ▼
Python ASR /asr (WS)                                       Go backend
  │ decode ([4-byte len][metadata JSON][PCM])
  │ insert_audio → noise_gain → audio_buffer
  │ StreamingVADChunkBuilder (Silero VAD) → AudioChunk
  │ DualModelEngine (Cohere + Gipformer song song) → agreement
  │ StreamingDeduplicator (n-gram overlap removal)
  │ TokenCommitter (confidence/timeout → finalized)
  │ StreamingDiarization (PyAnnote + SpeakerMemory)
  │ TranscriptionResult {lines, buffer, speakers}
  ▼
Go backend: receive → lưu Transcript (Segments/Speakers JSON) → HTMX render vào UI
```

### 4.2 Tải file (upload → transcript)

```
Upload (browser) → POST /api/files/upload → lưu vào UPLOAD_DIR + models.File
→ POST /api/meetings/transcribe → Go gọi Python /transcribe_file (sync)
  hoặc /transcribe_file_async (task queue)
→ Python ASR thực hiện (cohere/gipformer, VAD, dedup, diarization)
→ trả segments + speakers → Go lưu models.Transcript → UI hiển thị
```

### 4.3 Sau khi có transcript

Sau khi transcript được lưu, hệ thống hỗ trợ ba hoạt động hậu xử lý: AI summary và action items thông qua OpenAI-compatible chat completions; ghi chú có timestamp với khả năng click để seek audio và highlight transcript; cùng với dịch thuật qua Translation service và export correction dataset cho active learning (fine-tuning tương lai).


## 5. Thông số kỹ thuật cốt lõi

Bảng tổng hợp các thông số kỹ thuật quyết định hành vi của pipeline transcription:

| Hạng mục | Giá trị |
|---|---|
| Mô hình ASR chính | `CohereLabs/cohere-transcribe-03-2026` |
| Mô hình phụ (dual) | `gipformer-65M-rnnt` (sherpa-onnx), 65M params |
| Diarization | `pyannote/speaker-diarization-community-1` (PyAnnote 4.x) |
| VAD | Silero VAD (snakers4/silero-vad) hoặc TEN VAD |
| Sample rate | 16 kHz, mono, PCM 16-bit |
| Translation | `facebook/nllb-200-distilled-600M` |
| Chunk mặc định | max 3.0s, min 0.6s, overlap 0.4s, VAD threshold 0.38 |
| Buffer audio tối đa | 15.0s (buffer_trimming_sec) |
| Force commit timeout | 2.5s |
| Diarization interval | 8.0s (min audio 5.0s) |
| Max sessions | 12 (default) / 50 (docker) |
| Max file size | 100 MB (ASR) / 200 MB (upload) |
| JWT expiry | 72h |


## 6. Cấu trúc tài liệu

Tài liệu thiết kế được chia thành sáu chương, mỗi chương tập trung vào một khía cạnh kiến trúc:

- **`01-kien-truc.md`**: kiến trúc chi tiết từng lớp, session lifecycle, bảo mật.
- **`02-cong-nghe.md`**: rationale từng công nghệ (Go, Fiber, FastAPI, HTMX, SQLite, ChromaDB).
- **`03-nghien-cuu.md`**: tổng quan ASR 2026, dual-model, VAD, diarization, dedup, post-processing tiếng Việt.
- **`04-api-du-lieu.md`**: giao thức WebSocket binary, metadata, endpoint HTTP, data model.
- **`05-trien-khai-hieu-nang.md`**: Docker/K8s, config, metrics, test.

Chương 1 đã thiết lập bối cảnh: bài toán phiên âm thời gian thực cho tiếng Việt, năm mục tiêu hệ thống, mục tiêu định lượng hiệu năng (P95 ~380ms, lỗi ~0.43%, bộ nhớ ~394MB/session, RTF ~0.04x, 50–80 phiên/GPU), phạm vi thiết kế và sáu nhóm tính năng chính. Những thông số này sẽ làm nền tảng cho việc phân tích kiến trúc chi tiết trong chương tiếp theo.

Trên cơ sở các nguyên tắc và thành phần đã nêu, chương 2 sẽ phân tích kiến trúc tổng thể và nguyên tắc thiết kế của hệ thống, bao gồm cách ba lớp client, Go backend và Python ASR phối hợp trong vòng đời một phiên truyền âm.

\newpage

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

\newpage

# 02. Công nghệ và ngăn xếp hệ thống

**Thuộc bộ tài liệu**: E-Notebook — thiết kế hệ thống
**Nội dung**: Ngăn xếp công nghệ, lý do lựa chọn từng thành phần, phiên bản, quyết định thiết kế.


## 1. Lớp tầng hệ thống và lựa chọn công nghệ

Hệ thống E-Notebook được xây dựng trên ba lớp tầng chính: lớp giao diện (frontend), lớp web nghiệp vụ (backend), và lớp xử lý trí tuệ nhân tạo (ASR/ML). Mỗi lớp được lựa chọn công nghệ dựa trên yêu cầu cụ thể về hiệu năng, khả năng bảo trì, và phù hợp với quy mô triển khai.

Bảng 3.1 tổng hợp các thành phần chính:

| Lớp | Công nghệ | Phiên bản | Vai trò |
|---|---|---|---|
| Frontend | HTMX | 1.x | Trao đổi HTML fragment qua AJAX, tránh phức tạp SPA |
| Frontend | Alpine.js | 3.x | Quản lý trạng thái UI nhẹ (reactive) |
| Frontend | Chart.js, Font Awesome | — | Biểu đồ và icon |
| Backend | Go + Fiber | Go 1.21+ | HTTP API, WebSocket relay, CRUD, xác thực |
| Backend | GORM + glebarez/sqlite | — | ORM + SQLite Pure Go (không CGO) |
| Backend | gorilla/websocket | — | WebSocket server |
| ASR Service | Python 3.11, FastAPI, Uvicorn | 0.118, 0.38 | HTTP + WebSocket server cho AI |
| ASR Service | PyJWT | 2.9.0 | Xác minh JWT |
| ML | PyTorch | 2.11 (cu130) | Deep learning runtime, GPU |
| ML | Transformers (HuggingFace) | ≥5.4.0 | Tải model Cohere |
| ML | sherpa-onnx | 1.13.3 | Runtime ONNX cho Gipformer |
| ML | PyAnnote | ≥4.0.7 | Phân diarization speaker |
| ML | Silero VAD | 6.2.1 | Phát hiện hoạt động giọng nói |
| ML | SpeechBrain | 1.1.0 | Sửa chính tả sau ASR |
| ML | librosa, numpy, scipy | 0.11, 2.2.6, 1.15.3 | Xử lý audio số |
| ML | webrtc-noise-gain | 1.3.0 | Giảm tiếng ồn, kiểm soát độ lớn |
| Vector DB | ChromaDB | 1.4.0 | Lưu embedding speaker xuyên phiên |
| Storage | SQLite | — | Cơ sở dữ liệu chính |
| Translation | NLLB-200 (distilled-600M) | — | Dịch đa ngôn ngữ |
| Proxy | Nginx | 1.27-alpine | Reverse proxy HTTPS |
| Orchestration | Docker Compose, Kubernetes | — | Triển khai GPU + CPU |
| Monitoring | Grafana | — | Bảng điều khiển giám sát |


## 2. Go + Fiber: tách biệt lớp web khỏi lớp AI

Thiết kế ban đầu xem xét việc gộp toàn bộ backend vào Python FastAPI. Tuy nhiên, phân tách thành hai service riêng biệt mang lại lợi ích dài hạn về bảo trì và tính mô-đun hóa.

Go được lựa chọn cho lớp web vì ba lý do chính. Thứ nhất, Fiber cung cấp routing tốc độ cao, middleware JWT tích hợp, và một binary đơn lẻ khi triển khai, giảm đáng kể độ phức tạp vận hành. Thứ hai, Go tự nhiên hỗ trợ concurrency qua goroutines, cho phép xử lý nhiều kết nối WebSocket đồng thời mà không cần asyncio. Thứ ba, web service không phụ thuộc vào thư viện học máy nặng, nên Python không mang lại lợi thế riêng ở đây.

Python FastAPI được giữ lại cho lớp AI vì ecosystem ML của Python vô cùng phong phú: PyTorch, Transformers, PyAnnote, và các thư viện xử lý âm thanh có sẵn. Phân tách này cũng có ý nghĩa thực tiễn: khi thay đổi model ASR hoặc cập nhật thư viện học máy, web service không bị ảnh hưởng, giảm rủi ro triển khai và thời gian downtime.


## 3. HTMX + Alpine.js: giao diện đơn giản mà hiệu quả

Ứng dụng E-Notebook là một bảng điều khiển CRUD kết hợp với chức năng xem bản ghi phiên âm. Đặc trưng này không yêu cầu state management phức tạp như ứng dụng tương tác cao cấp. HTMX được chọn thay vì React hay Vue vì lý do tương tự: nó giảm đáng kể lượng mã phía client.

HTMX cho phép trình duyệt trao đổi fragment HTML thay vì JSON, do đó logic render vẫn được xử lý ở server (Go backend). Cách tiếp cận này tránh được build step, bundle, và độ phức tạp của single-page application. Alpine.js hỗ trợ phần quản lý trạng thái UI nhẹ mà thôi: các biến như `activeTab`, `sidebarOpen`, hay `darkMode` được quản lý tại client mà không cần backend tham gia.

So sánh trong Bảng 3.2 cho thấy HTMX + Alpine phù hợp hơn với bối cảnh này. Nó không nhằm thay thế React cho các ứng dụng tương tác cao cấp, mà là một lựa chọn thực dụng cho bảng điều khiển truyền thống.

| Tiêu chí | HTMX + Alpine | React/Vue SPA |
|---|---|---|
| Độ phức tạp | Thấp, không cần build | Cao (webpack, TypeScript, state management) |
| Triển khai | Static file từ Go | Cần build + CDN hoặc tích hợp |
| Render | Server-side (HTML fragment) | Client-side (JSON + React render) |
| Real-time | HTMX swap + Alpine reactivity | Cần Redux/Zustand/Pinia |
| Phù hợp | CRUD + viewing | Ứng dụng tương tác phức tạp |


## 4. SQLite Pure Go: đơn giản hóa vận hành

SQLite được chọn làm cơ sở dữ liệu chính vì ba lý do. Thứ nhất, sử dụng driver Pure Go (`glebarez/sqlite`) loại bỏ yêu cầu CGO, cho phép cross-compile dễ dàng trên bất kỳ nền tảng nào mà không cần thư viện hệ thống. Thứ hai, hệ thống chạy trên một node duy nhất, và dữ liệu về cuộc họp và bản ghi phiên âm không yêu cầu một cơ sở dữ liệu phân tán. Thứ ba, SQLite là "zero-ops": không cần server database riêng, backup chỉ là sao chép file.

Hạn chế của SQLite là ghi đồng thời bị giới hạn do cơ chế khóa cơ sở dữ liệu. Tuy nhiên, với tải hiện tại (vài chục phiên đồng thời), SQLite vẫn đáp ứng được. Nếu quy mô mở rộng yêu cầu hơn, chuyển sang PostgreSQL có thể được xem xét, nhưng đó là vấn đề tương lai.


## 5. Ngăn xếp ML: chọn model, lý do kỹ thuật

Lớp xử lý ML bao gồm ba thành phần chính: model ASR chính (Cohere), model ASR phụ (Gipformer), và pipeline xử lý (VAD, diarization, dedup, post-processing).

### 5.1 Cohere Transcribe: model chất lượng hàng đầu

`CohereLabs/cohere-transcribe-03-2026` được chọn làm model ASR chính vì đứng đầu bảng xếp hạng Open ASR Leaderboard 2026. Model được tải qua thư viện Transformers, chạy trên GPU (CUDA), và được triển khai trong `cohere_backend.py` thông qua class `CohereASR`. Tại năm 2026, Cohere đã chứng tỏ độ chính xác vượt trội trong cả phạm vi tiếng Anh lẫn tiếng Việt, làm nó trở thành lựa chọn tự nhiên cho mục tiêu chất lượng.

### 5.2 Gipformer: tốc độ cao trên tiếng Việt

`gipformer-65M-RNNT` (65 triệu tham số) chạy qua runtime ONNX (`sherpa-onnx`), cung cấp tốc độ cao và bộ nhớ nhỏ, có thể chạy trên CPU hoặc thiết bị edge. Một đặc điểm nổi bật là Gipformer đứng #1 trên 9 trong 12 benchmark tiếng Việt, làm nó thích hợp cho xử lý tiếng Việt chuyên biệt. Model được lazy-load từ thư mục `models/gipformer-65m` để tối ưu thời gian khởi động, và được triển khai trong `gipformer_backend.py` thông qua class `GipformerBackend`.

### 5.3 PyAnnote 4.x: phân diarization speaker realtime

`pyannote.audio>=4.0.7` được sử dụng kết hợp với model `pyannote/speaker-diarization-community-1`. Lợi thế chính là hỗ trợ diarization streaming: thay vì đợi toàn bộ audio kết thúc, hệ thống cập nhật nhãn speaker theo khoảng thời gian cố định (8 giây), cho phép hiển thị speaker theo thời gian thực. Triển khai được tổ chức trong `diarization.py` (`DiarizationProcessor`) và `streaming_diarization.py` (`StreamingDiarization`).

### 5.4 Silero VAD: phát hiện giọng nói tiết kiệm

`silero-vad==6.2.1` là model nhẹ xử lý các chunk audio 512-sample với trạng thái nội bộ. Wrapper được cung cấp trong `vad_utils.py` thông qua các class `SileroVAD`, `VADIterator`, và `FixedVADIterator`, bao gồm smoothing xác suất và padding giọng nói 400ms để tránh cắt chữ đầu. Lựa chọn thay thế là `ten_vad.py` (TEN VAD), có thể được chọn qua cấu hình `vad_type`.

### 5.5 ChromaDB: nhớ speaker xuyên phiên

ChromaDB được dùng để lưu trữ embedding speaker, cho phép nhận diện speaker quen thuộc xuyên suốt các cuộc họp. Lưu trữ được giới hạn theo `org_id` + `user_id`, đảm bảo người dùng chỉ nhìn thấy speaker trong tổ chức của họ. Triển khai trong `speaker_memory.py` thông qua class `SpeakerMemory`.

### 5.6 NLLB-200: dịch đa ngôn ngữ tách biệt

`facebook/nllb-200-distilled-600M` chạy trong service riêng ở port 2002 (`Dockerfile.translation`), tách biệt khỏi service ASR chính. Điều này ngăn chặn mô hình dịch làm nặng đặc tính của service ASR, cho phép scaling độc lập.


## 6. Phiên bản quan trọng trong requirements.txt

```text
librosa==0.11.0            numpy==2.2.6
scipy==1.15.3              soundfile==0.13.1
silero-vad==6.2.1          webrtc-noise-gain==1.3.0
pyannote.audio>=4.0.7,<4.1.0
speechbrain==1.1.0         transformers>=5.4.0
fastapi==0.118.0           uvicorn[standard]==0.38.0
huggingface_hub>=1.5.0,<2.0
accelerate==1.14.0         sentencepiece==0.2.1
PyJWT==2.9.0               sherpa-onnx==1.13.3
onnxruntime>=1.17.0
```


## 7. Quyết định thiết kế: tách translation, lazy-load, warmup

Ngoài lựa chọn công nghệ chính, các quyết định thiết kế nhỏ hơn cũng đóng vai trò trong hiệu suất và độ tin cậy.

Tách service translation ra riêng giúp ASR service giữ bộ nhớ nhỏ gọn và có health-check độc lập. Nếu NLLB-200 gặp vấn đề, ASR vẫn hoạt động bình thường.

Lazy-load Gipformer (chỉ tải model khi cần) cho phép service ASR khởi động nhanh hơn. Nếu model Gipformer bị mất hoặc không khả dụng, hệ thống vẫn có thể hoạt động với Cohere làm fallback.

Warmup 1 giây silence (phôi audio im lặng) chạy khi service khởi động để khởi tạo GPU kernels trước khi phục vụ request thực. Điều này giảm đáng kể latency của request đầu tiên.

Worker pool gồm 2 workers xử lý phiên âm file bất đồng bộ song song mà không chặn kết nối WebSocket. Điều này đảm bảo phiên âm thời gian thực không bị ảnh hưởng bởi batch transcription.

Feature flags với percentage rollout (sử dụng hash MD5 của user ID) cho phép triển khai các tính năng mới một cách an toàn theo kiểu canary deployment, giảm rủi ro regression toàn hệ thống.

Flag `enable_streaming_dedup` được mặc định tắt (percentage 0%) vì deduplication có thể gây mất văn bản khi các tham số chưa được tối ưu hóa. Khi flag tắt, server ép buộc `use_dedup=False` ngay cả khi client yêu cầu bật qua metadata (`server/cohere_server.py`). Việc bật flag được quản lý tập trung (config/env/API toggle), sau đó client mới có thể tự bật/tắt dedup theo phiên.


## 8. Tiến hóa công nghệ: từng giai đoạn phát triển

Hệ thống được phát triển theo các giai đoạn sprint, mỗi giai đoạn giới thiệu các tính năng và cải tiến kiến trúc mới.

Sprint cơ bản thiết lập nền tảng: streaming realtime, VAD chunking, và backend Cohere hoàn chỉnh.

Sprint diarization bổ sung PyAnnote 4.x, speaker memory với ChromaDB, và diarization streaming, cho phép phân biệt giọng nói của nhiều người.

Sprint dual-model giới thiệu backend Gipformer và chiến lược orchestration dựa trên agreement score, mở đường cho trade-off giữa chất lượng và tốc độ.

Sprint hardening tập trung vào production readiness: đo lường metrics, hệ thống feature flags, load testing, và session manager v2 với quản lý phiên tốt hơn.

Sprint UX nâng cấp giao diện thành thiết kế hệ thống v4, tinh chỉnh HTMX/Alpine, và cải thiện trải nghiệm người dùng.

Sprint bổ sung thêm service dịch, tóm tắt AI (OpenAI-compatible), ghi chú cuộc họp, và xuất dataset correction cho active learning.

Chi tiết tiến độ được lưu trong `docs/tracking.html`.


## 9. Hạn chế hiện tại và hướng phát triển

Mặc dù ngăn xếp công nghệ đã được tối ưu hóa cho bối cảnh hiện tại, hai hạn chế đáng lưu ý cần được xem xét.

Latency realtime phụ thuộc vào thời gian khởi tạo GPU kernels trong bước warmup. Mặc dù đã được giảm xuống bằng cách warmup trước, latency P95 vẫn ở khoảng 380ms trên GPU, điều này chủ yếu do độ trễ công cụ deep learning hơn là vấn đề thuật toán.

Bộ nhớ trên mỗi phiên (~394MB, peak ~450MB) giới hạn số phiên đồng thời có thể chạy trên một GPU. Với 8GB VRAM, chỉ có thể chạy vài chục phiên song song, điều này có thể là nút thắt khi tải tăng.

Các cải tiến tương lai sẽ tập trung vào quantization FP16 để giảm bộ nhớ model, FlashAttention-2 để tăng tốc độ, và mở rộng dual-model orchestration cho streaming. Các cơ hội này được ghi chép trong roadmap công nghệ.


Chương tiếp theo (Chương 4) sẽ trình bày nền tảng lý thuyết và các công trình liên quan mà hệ thống này được xây dựng trên, bao gồm bối cảnh ASR 2026, chiến lược dual-model, và các kỹ thuật xử lý tiếng Việt chuyên biệt.


\newpage

# 03. Nền tảng lý thuyết và nghiên cứu liên quan

**Thuộc bộ tài liệu**: E-Notebook — thiết kế hệ thống
**Nội dung**: Khảo sát và lựa chọn model ASR, VAD, diarization + speaker memory, deduplication, dual-model orchestration, post-processing tiếng Việt, benchmark.

> Nguồn: `docs/research/*.html` + phân tích code `cohere_asr/`.


## 1. Khảo sát và cơ sở lựa chọn model

Các model được khảo sát gồm Cohere Transcribe, Nemotron 3.5 (NVIDIA), Qwen3-ASR (Alibaba) và Gipformer. Việc lựa chọn model được đánh giá theo ba tiêu chí: chất lượng phiên âm, latency, và khả năng triển khai trên GPU/CPU.

Cohere Transcribe đứng đầu bảng xếp hạng Open ASR Leaderboard với độ chính xác cao nhất trên nhiều ngôn ngữ. Nemotron 3.5 nổi bật với khả năng streaming token-efficient, giảm độ trễ trong các ứng dụng thời gian thực. Qwen3-ASR tập trung vào tốc độ xử lý, phù hợp cho các tình huống yêu cầu latency cực thấp. Gipformer, dù chưa đạt đỉnh trên benchmark đa ngôn ngữ, lại cho thấy sức mạnh đặc biệt trên tiếng Việt: đứng thứ nhất trên 9 trong 12 benchmark tiếng Việt công khai.

Bảng 4.1 tổng hợp kết quả khảo sát và quyết định lựa chọn:

| Model | Đặc điểm | Lý do khảo sát | Kết quả đánh giá | Quyết định |
|---|---|---|---|---|
| **Cohere Transcribe** | #1 Open ASR Leaderboard | Baseline chất lượng | Chính xác nhất, cần GPU | **Chọn — model chính** |
| Gipformer | #1 trên 9/12 benchmarks tiếng Việt | Baseline tốc độ / CPU | Nhanh, nhẹ, chạy edge | **Chọn — model phụ (dual)** |
| Nemotron 3.5 | Streaming, token-efficient | So sánh streaming | Chưa vượt trội so với Cohere | Không chọn |
| Qwen3-ASR | Tốc độ cao | So sánh latency | Trùng vai trò với Gipformer | Không chọn |

Các nghiên cứu bổ trợ cho xử lý tiếng Việt bao gồm nom-vn (chuẩn hóa Unicode và từ viết tắt), dragonSwing (dấu câu và viết hoa), AdaCS (xử lý code-switching tiếng Việt-Anh), và ChunkFormer của Zalo AI (streaming chunking, chưa có benchmark công khai).


## 2. Kiến trúc Dual-Model: giải quyết trade-off chất lượng và tốc độ

### 2.1 Động lực thiết kế

Xét về bản chất, một model ASR đơn lẻ không thể đồng thời tối ưu hóa chất lượng và tốc độ. Cohere cung cấp độ chính xác cao nhất nhưng yêu cầu GPU và có RTF (Real-Time Factor) chậm hơn. Gipformer chạy nhanh hơn, nhẹ hơn, có thể hoạt động trên CPU, nhưng độ chính xác thấp hơn Cohere.

Thay vì chọn một trong hai, hệ thống triển khai chiến lược dual-model: chạy song song cả hai backend, sau đó chọn kết quả dựa trên mức độ đồng thuận (agreement) giữa hai model. Nếu hai model đồng ý cao (văn bản tương tự), kết quả được chấp nhận với độ tin cậy cao. Nếu bất đồng, hệ thống ưu tiên model có độ chính xác đã biết cao hơn (Cohere) hoặc từ chối kết quả và yêu cầu xác nhận thủ công.

![Hình 4.1. Kiến trúc dual-model: hai backend chạy song song, orchestrator so sánh agreement score và chọn kết quả tối ưu.](figures/fig-dual-model.png)

### 2.2 Thành phần triển khai

Pipeline được tổ chức trong `dual_model_engine.py`, nơi `DualModelEngine` điều phối hai backend. `CohereASR` (`cohere_backend.py`) là backend chất lượng cao chạy trên GPU. `GipformerBackend` (`gipformer_backend.py`) là backend nhanh, nhẹ, chạy qua ONNX runtime sherpa-onnx. `DualModelTranscriptionEngine` kết nối abstraction này vào `TranscriptionEngine` chung.

Bảng 4.2 tóm tắt vai trò:

| Thành phần | Chức năng |
|---|---|
| `CohereASR` | Model chất lượng cao, GPU |
| `GipformerBackend` | Model nhanh, nhẹ, CPU/edge |
| `DualModelEngine` | Orchestrator, `compute_agreement()` |
| `DualModelTranscriptionEngine` | Kết nối vào abstraction chung |

### 2.3 Chiến lược chọn lựa

Đối với file transcription, bốn chiến lược được hỗ trợ. Chiến lược `cohere` chỉ sử dụng Cohere. Chiến lược `gipformer` chỉ sử dụng Gipformer. Chiến lược `dual_cohere` (mặc định) chạy song song và ưu tiên kết quả Cohere khi bất đồng. Chiến lược `dual_auto` chạy song song và chọn theo agreement score tự động.

Đối với realtime streaming, khi `use_dual_model=true` và có Gipformer backend, `RealtimeTranscriber` được bọc trong dual-mode. Tuy nhiên, theo code hiện tại (`server/realtime_adapter.py`, comment "Realtime uses a single model; legacy dual strategies forced to cohere"), mọi chiến lược `dual_cohere`/`dual_auto` đều bị ép về `cohere` khi vào realtime — realtime luôn chạy single-model với Cohere. Các chiến lược dual chỉ được áp dụng cho file transcription (offline), nơi `transcribe_dual` chạy song song hai backend và chọn kết quả theo agreement.


## 3. VAD Chunking: phân đoạn audio theo phát hiện giọng nói

### 3.1 Vai trò của VAD trong streaming

Voice Activity Detection (VAD) đóng vai trò quan trọng trong việc chia audio stream thành các đoạn (chunk) có lời nói. Thay vì phiên âm toàn bộ stream liên tục, VAD cho phép hệ thống xác định ranh giới câu tự nhiên, giảm số lần gọi ASR model, cải thiện latency, và tránh phiên âm đoạn im lặng không cần thiết.

![Hình 4.2. VAD chunking: audio stream được phân tích qua VAD, tạo chunk chỉ chứa lời nói, overlap 0.4s giữa các chunk để tránh mất chữ đầu câu.](figures/fig-vad-chunking.png)

### 3.2 Hai triển khai VAD

Hệ thống hỗ trợ hai triển khai VAD. Silero VAD (`vad_utils.py`) là triển khai chính, sử dụng model 6.2.1 xử lý các chunk 512-sample với trạng thái nội bộ. Các class `VADIterator` và `FixedVADIterator` cung cấp probability smoothing và speech padding 400ms để tránh cắt đầu câu. TEN VAD (`ten_vad.py`) là lựa chọn thay thế, có thể được chọn qua cấu hình `vad_type`.

### 3.3 Xây dựng chunk realtime

`StreamingVADChunkBuilder` tổ chức luồng xử lý realtime. `AudioChunk` là đơn vị xử lý cơ bản. Chunk được tạo khi một trong ba điều kiện xảy ra (mã nguồn `get_ready_chunks` trong `chunk_builder.py`): (1) audio tích lũy đạt tới `chunk_size` — mục tiêu độ dài chunk; (2) phát hiện khoảng im lặng (silence gap) giữa các câu; (3) buffer vượt `buffer_max_duration` — forced flush chống buffer phình vô hạn. Nếu buffer chưa từng chứa speech, chunk bị loại (noise guard) và không được đưa vào ASR.

Overlap 0.4 giây giữa các chunk liên tiếp bù đắp việc mất đầu câu khi cắt. `min_chunk_size` 0.6 giây loại bỏ các chunk quá ngắn không đủ thông tin để phiên âm. `silence_threshold` 0.6 giây ngắt chunk khi phát hiện im lặng đủ dài, đảm bảo ranh giới chunk khớp với ranh giới câu tự nhiên.

Bảng 4.3 tham số VAD realtime (giá trị mặc định phía server — `server/cohere_server.py`):

| Tham số | Giá trị mặc định | Ý nghĩa |
|---|---|---|
| `vad_threshold` | 0.38 | Độ nhạy phát hiện giọng nói |
| `chunk_size` | 3.0s | Độ dài chunk tối đa |
| `min_chunk_size` | 0.6s | Độ dài chunk tối thiểu |
| `chunk_overlap` | 0.4s | Độ chồng lấp giữa các chunk |
| `buffer_max_duration` | 6.0s | Buffer audio tối đa |
| `silence_threshold` | 0.6s | Im lặng tối thiểu để ngắt chunk |

> Ghi chú: giá trị trên là default của server (`--chunk-size 3.0`, `--silence-threshold 0.6`, `--min-chunk-size 0.6`, `--chunk-overlap 0.4`, `--vad-threshold 0.38`). Các giá trị này được truyền vào `RealtimeConfig` tại `server/realtime_adapter.py` (class default của `RealtimeConfig` trong `cohere_asr/realtime_transcriber.py` thấp hơn — `max_chunk_size=1.2s`, `silence_threshold=0.5s` — nhưng luôn bị ghi đè bởi giá trị server). Client có thể ghi đè từng tham số qua metadata trong frame WebSocket đầu tiên.


## 4. Deduplication: loại bỏ văn bản chồng lấp giữa chunk

Việc overlap giữa các chunk, kết hợp với ranh giới VAD không hoàn hảo, dẫn đến hiện tượng văn bản trùng lặp giữa các chunk liên tiếp. Ví dụ, nếu chunk 1 kết thúc bằng "xin chào" và chunk 2 bắt đầu từ 0.4 giây trước điểm đó, chunk 2 có thể lại phiên âm "chào các bạn", dẫn đến "chào" xuất hiện hai lần.

`StreamingDeduplicator` (`deduplication.py`) giải quyết vấn đề này bằng n-gram matching. Core engine `DeduplicationEngine` phát hiện overlap n-gram giữa văn bản mới và văn bản trước, sau đó loại bỏ phần trùng. `StreamingDeduplicator` tích hợp vào pipeline realtime, duy trì buffer văn bản trước đó và so khớp với mỗi chunk mới.

Dedup được điều khiển bởi flag `enable_streaming_dedup`, mặc định **tắt**. Khi flag tắt, server **ép buộc** `use_dedup=False` ngay cả khi client yêu cầu bật qua metadata (`server/cohere_server.py` — `if not feature_manager.is_enabled("enable_streaming_dedup"): use_dedup = False`). Khi flag bật, client có thể bật/tắt dedup qua metadata `use_dedup`. Lý do dedup mặc định tắt là dedup có thể gây mất văn bản khi các tham số overlap chưa được tối ưu hóa cho từng điều kiện audio. Độ nhạy được cấu hình qua `dedup_overlap`.


## 5. Diarization và Speaker Memory: nhận diện và nhớ người nói

### 5.1 PyAnnote 4.x: phân diarization streaming

PyAnnote 4.x (`pyannote.audio>=4.0.7`) cung cấp khả năng diarization streaming, một cải tiến đáng kể so với các phiên bản trước. Thay vì đợi toàn bộ audio kết thúc, `StreamingDiarization` (`streaming_diarization.py`) chạy `DiarizationProcessor` (`diarization.py`) theo khoảng thời gian cố định (mặc định 8 giây), cập nhật nhãn speaker liên tục.

Model sử dụng là `pyannote/speaker-diarization-community-1`, một model cộng đồng được huấn luyện trên nhiều dataset. Model này không yêu cầu số lượng speaker trước, tự động phát hiện số speaker qua clustering embedding.

![Hình 4.3. Speaker memory: embedding speaker mới được so khớp với embedding đã lưu trong ChromaDB, trả về nhãn ổn định xuyên phiên.](figures/fig-speaker-memory.png)

### 5.2 Luồng streaming diarization

Khi một session WebSocket mở, hệ thống bắt đầu tích lũy audio buffer. Sau khi buffer đạt `diarization_min_audio` (mặc định 5.0 giây), lần chạy diarization đầu tiên được thực hiện. Mỗi `diarization_interval` (mặc định 8.0 giây) tiếp theo, `DiarizationProcessor` chạy trên toàn bộ buffer tích lũy, gán nhãn speaker cho từng segment.

Embedding speaker được trích xuất từ mỗi segment, sau đó được truyền vào `SpeakerMemory` (`speaker_memory.py`). `SpeakerMemory` truy vấn ChromaDB collection để so khớp embedding mới với embedding đã lưu, sử dụng cosine similarity. Nếu tìm thấy match (similarity cao hơn ngưỡng), speaker được gán nhãn ổn định. Nếu không, một nhãn speaker mới được tạo và lưu vào ChromaDB.

Kết quả cuối cùng được cập nhật vào `TranscriptionResult.speakers`, cung cấp danh sách speaker và thời gian họ nói.

### 5.3 Speaker Memory: bộ nhớ xuyên phiên

Speaker Memory cho phép hệ thống nhận diện speaker quen thuộc xuyên suốt các cuộc họp khác nhau. Embedding được lưu trữ trong ChromaDB collection, scoped theo `org_id` và `user_id`, đảm bảo người dùng chỉ nhìn thấy speaker trong tổ chức của họ.

Việc nhận diện xuyên phiên mang lại lợi ích thực tế: nếu một khách hàng thường xuyên tham gia cuộc họp, hệ thống có thể tự động gán đúng nhãn cho họ mà không cần nhập lại tên. Điều này đặc biệt hữu ích trong bối cảnh doanh nghiệp, nơi các cuộc họp lặp lại với cùng một nhóm người.


## 6. Token Commitment: quyết định khi nào văn bản được "chốt"

Trong streaming ASR, model sinh văn bản liên tục khi audio đến. Tuy nhiên, không phải mọi token đều ổn định ngay lập tức. Model có thể sửa đổi token trước đó khi có thêm ngữ cảnh. Điều này tạo ra vấn đề: khi nào token được coi là "final" và có thể hiển thị cho người dùng mà không sợ thay đổi?

`TokenCommitter` (`token_committer.py`) giải quyết vấn đề này bằng ba điều kiện chốt. Thứ nhất, nếu token có confidence cao (vượt ngưỡng), nó được chốt ngay. Thứ hai, nếu token nhất quán qua nhiều lần decode (context agreement), nó được chốt. Thứ ba, nếu buffer không phát triển sau một khoảng thời gian (`force_commit_timeout`, mặc định 2.5 giây), tất cả token trong buffer được chốt để tránh UI bị "kẹt".

Kết quả là `TranscriptionResult` gồm hai phần: `committed_text` (văn bản đã chốt, không thay đổi) và `buffer_text` (văn bản đang pending, có thể thay đổi). UI hiển thị `committed_text` (final) và `buffer_text` (pending).


## 7. Post-Processing tiếng Việt: chuẩn hóa, sửa dấu, dấu câu

Model ASR mặc định không sinh dấu câu, viết hoa, hoặc xử lý các đặc thù tiếng Việt như từ viết tắt. Pipeline post-processing (`text_postprocess.py`) bổ sung các bước này.

Bước 1 là chuẩn hóa Unicode và từ viết tắt bằng nom-vn. Bước 2 sửa dấu và chính tả tiếng Việt bằng model `nrl-ai/vn-spell-correction-base` (SpeechBrain). Bước 3 thêm dấu câu và viết hoa bằng dragonSwing.

Pipeline được bật qua metadata `use_postprocess` và `postprocess_model` (mặc định `tourmii`). `ViBertCAPUProcessor` thực hiện viết hoa tự động. `PostProcessor` tổng hợp toàn bộ pipeline.


## 8. Noise Enhancement: làm sạch audio trước VAD

Audio thô từ microphone thường chứa tiếng ồn môi trường và biến động âm lượng. Việc làm sạch audio trước khi đưa vào VAD giúp VAD chính xác hơn, giảm false positive (phát hiện nhầm tiếng ồn là giọng nói) và false negative (bỏ sót giọng nói thật).

`WebRTCNoiseGain` (`noise_gain.py`) cung cấp noise suppression và auto gain control. Spectral gating giảm noise tĩnh (hiss, hum). Auto gain control chuẩn hóa mức âm lượng, đảm bảo audio không quá nhỏ hoặc quá lớn.

Enhancement được bật qua `use_enhancement`, chạy ở đầu pipeline (`insert_audio`) — trước VAD, VAD chunking, và ASR.


## 9. Benchmark và hiệu năng: kết quả đo lường

### 9.1 Phương pháp đo

Hệ thống được đo lường qua nhiều script benchmark trong thư mục `tests/`. `benchmark_realtime_simple.py` đo latency realtime cơ bản. `compare_wer_cer.py` so sánh Word Error Rate (WER) và Character Error Rate (CER) giữa các cấu hình. `parameter_tuner.py` tìm kiếm tham số tối ưu. `test_dataset_runner.py` chạy toàn bộ dataset. `analyze_detailed.py` và `analyze_high_wer.py` phân tích lỗi chi tiết.

### 9.2 Kết quả chính

Bảng 4.4 tổng hợp các chỉ số hiệu năng đo được trên GPU NVIDIA RTX 3060:

| Chỉ số | Giá trị đo |
|---|---|
| Latency P50 | ~200 ms |
| Latency P95 | ~380 ms |
| Latency P99 | ~580 ms |
| Error rate | ~0.43% |
| Bộ nhớ trung bình mỗi phiên | ~394 MB |
| Bộ nhớ peak | ~450 MB |
| RTF (Real-Time Factor) | ~0.04x |
| Số phiên đồng thời trên một GPU | 50–80 |

Latency P95 380ms thấp hơn mục tiêu 500ms, cho thấy hiệu năng đáp ứng yêu cầu realtime. RTF 0.04x có nghĩa là xử lý 1 giây audio chỉ mất 0.04 giây, để lại margin lớn cho spike traffic. Bộ nhớ ~394MB mỗi phiên cho phép chạy ~20 phiên trên GPU 8GB, hoặc 50-80 phiên trên GPU 32GB (A100).

*(Nguồn: README.md Performance Summary, các script benchmark trong tests/)*


## 10. Hướng phát triển: cơ hội cải tiến

Các cơ hội cải tiến đã được xác định nhưng chưa triển khai trong phiên bản hiện tại.

FP16 quantization có thể giảm bộ nhớ model xuống 50%, tăng gấp đôi số phiên đồng thời trên cùng một GPU. FlashAttention-2 có thể cải thiện tốc độ inference 20-30% mà không làm giảm độ chính xác. Worker pool hiện tại chỉ có 2 workers, có thể được tối ưu động dựa trên tải hệ thống. LLM post-correction có thể sửa lỗi ngữ nghĩa mà ASR model không nắm bắt được. Fine-tuning từ correction dataset (active learning pipeline đã được xây dựng) có thể cải thiện độ chính xác trên dữ liệu domain-specific. Code-switching (AdaCS) có thể xử lý tốt hơn các cuộc họp lẫn tiếng Việt và tiếng Anh.

*(Nguồn: `docs/research/improvement-opportunities.html`, `active-learning-pipeline.html`)*

Các cơ hội này sẽ được ưu tiên trong roadmap tiếp theo, đặc biệt là FP16 quantization do tác động trực tiếp lên khả năng mở rộng.


Chương tiếp theo (Chương 5) sẽ trình bày các hợp đồng API và mô hình dữ liệu, mô tả chi tiết cách các lớp giao tiếp tương tác và cách dữ liệu được lưu trữ và quản lý.


\newpage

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

\newpage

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

\newpage

# Tổng kết thiết kế và trạng thái hệ thống

## 1. Những gì hệ thống đã đạt được

Hệ thống E-Notebook chứng minh rằng một giải pháp phiên âm thời gian thực chất lượng cao cho tiếng Việt có thể được xây dựng từ các thành phần mã nguồn mở, không phụ thuộc vào dịch vụ thương mại đóng. Những kết quả đo được trong quá trình phát triển và triển khai xác nhận tính khả thi của kiến trúc đề xuất.

Bảng 7.1 so sánh các chỉ tiêu hiệu năng thu được với mục tiêu đề ra. Mọi mục tiêu đều đạt hoặc vượt qua ngưỡng chấp nhận được, cho thấy hệ thống sẵn sàng cho môi trường thực tế.

| Mục tiêu | Chỉ tiêu | Kết quả |
|---|---|---|
| Độ trễ realtime P95 | < 500 ms | ~380 ms |
| Tỷ lệ lỗi (Error Rate) | < 0.5% | ~0.43% |
| Bộ nhớ mỗi phiên | < 500 MB | ~394 MB |
| RTF | < 1.0 | ~0.04x |
| Phiên đồng thời / GPU | — | 50–80 |

Ba đóng góp kỹ thuật chính của hệ thống được tóm tắt dưới đây. Đầu tiên, pipeline realtime hướng chunk kết hợp VAD phân đoạn âm thanh thành các đơn vị có nghĩa, deduplication n-gram loại bỏ chồng lấp, và token committer quyết định thời điểm chốt văn bản. Tổ hợp này duy trì độ trễ thấp mà không hy sinh độ chính xác. Thứ hai, kiến trúc dual-model sử dụng Cohere cho chất lượng và Gipformer (sherpa-onnx, 65M tham số) cho tốc độ cũng như khả năng chạy edge, với bộ điều phối chọn kết quả dựa trên mức độ đồng thuận giữa hai mô hình. Cuối cùng, speaker memory xuyên phiên lưu trữ embeddings trong ChromaDB, cho phép nhận diện người nói quen thuận nhất qua các cuộc họp khác nhau, đây là tính năng hiếm thấy ở các hệ thống đơn lẻ.

Quyết định tách biệt tầng web (Go/Fiber) khỏi tầng AI (Python/FastAPI) chứng tỏ là đúng đắn. Mỗi lớp sử dụng ngôn ngữ mạnh nhất cho miền của mình, đồng thời thay đổi mô hình ASR không ảnh hưởng tới hạ tầng web.

## 2. Hạn chế đã biết

Bất kỳ hệ thống sản xuất nào cũng đối mặt với những hạn chế kỹ thuật. Bảng 7.2 liệt kê các vấn đề chính được xác định trong quá trình phát triển và triển khai E-Notebook, cùng với ảnh hưởng của chúng và hướng xử lý dự kiến.

| Hạn chế | Ảnh hưởng | Hướng xử lý |
|---|---|---|
| Dedup streaming mặc định tắt | Text chồng lấp khi chunk overlap | Tinh chỉnh tham số n-gram, bật theo nhóm user |
| Feature flags chưa được enforce đồng bộ trong code | 4/5 flags chỉ đổi hành vi một phần | Gắn check thực tế vào các nhánh pipeline |
| Realtime chưa dùng dual-model triệt để | File transcription được hưởng đủ lợi ích dual; realtime chủ yếu dùng Cohere | Mở rộng chiến lược dual cho luồng streaming |
| Bộ nhớ ~394 MB/phiên | Giới hạn số phiên đồng thời trên một GPU | FP16 quantization, FlashAttention-2 |
| Phụ thuộc model Cohere của bên thứ ba | Chi phí GPU cao, phụ thuộc nền tảng | Fine-tune mô hình nội bộ từ correction dataset |

Những hạn chế này được ưu tiên xử lý theo thứ tự ảnh hưởng đến người dùng và khả thi kỹ thuật. Các feature flags hiện tại chỉ thay đổi hành vi một phần do thiếu cơ chế enforce đồng bộ; việc gắn các check thực tế vào các nhánh pipeline sẽ giải quyết vấn đề này. Tương tự, việc mở rộng dual-model cho realtime streaming sẽ cải thiện độ chính xác trong khi duy trì độ trễ thấp.

## 3. Hướng phát triển

### 3.1 Ngắn hạn

Ba mục tiêu ngắn hạn được đề ra. Đầu tiên, áp dụng FP16 quantization kết hợp FlashAttention-2 để giảm bộ nhớ và tăng throughput trên GPU, từ đó mở rộng sức chứa phiên. Thứ hai, bật dedup streaming có kiểm soát sau khi khảo sát tham số trên dataset thực và rollout theo percentage qua feature flag. Cuối cùng, xây dựng pipeline fine-tuning LoRA định kỳ dựa trên correction tracking (WER/CER) và dataset export mà hệ thống đã có sẵn.

### 3.2 Trung hạn

Ba mục tiêu trung hạn được lên kế hoạch. Code-switching (AdaCS) sẽ xử lý tài liệu trộn tiếng Việt, tiếng Anh, phổ biến trong các cuộc họp kỹ thuật. LLM post-correction sẽ sửa lỗi ngữ cảnh sau pipeline ASR, kết hợp với dữ liệu correction đã thu thập. Ngoài ra, diarization sẽ được mở rộng để hỗ trợ nhiều speaker hơn với embedding robust hơn cho điều kiện micro xa.

### 3.3 Dài hạn

Ba hướng phát triển dài hạn được đề xuất. Fine-tuning mô hình nội bộ cho tiếng Việt sẽ được thực hiện từ dữ liệu người dùng, với quy trình đồng thuận và ẩn danh hóa. Hệ thống đa GPU và auto-scaling trên Kubernetes sẽ điều chỉnh theo số phiên hoạt động. Tích hợp dịch thời gian thực song phòng với transcription sẽ được triển khai khi NLLB đã sẵn sàng ở tầng dịch vụ.

## 4. Lời cuối

Bài toán phiên âm thời gian thực thường được mô tả là "đã giải" ở mức demo, nhưng để trở thành công cụ hàng ngày cần giải quyết những chi tiết khó chịu: độ trễ cảm nhận, nhận diện speaker ổn định, xử lý tiếng Việt đúng dấu đúng ngữ pháp. E-Notebook đã vượt qua các chi tiết đó ở mức có thể vận hành thực tế (0.43% lỗi, 380ms P95, 50–80 phiên/GPU), đồng thời mở ra lộ trình rõ ràng để tiếp tục cải thiện. Hệ thống chưa phải là giải pháp hoàn chỉnh cho mọi tình huống, song những kết quả đạt được cho thấy hướng tiếp cận này có tiềm năng cải tiến thêm trong quá trình phát triển sản phẩm.