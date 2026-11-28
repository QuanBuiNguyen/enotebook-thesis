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