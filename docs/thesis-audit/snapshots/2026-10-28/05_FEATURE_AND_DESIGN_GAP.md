# 05 — Feature matrix và khoảng cách thiết kế/hiện thực (re-audit 2026-10-28)

| Trường | Giá trị |
|---|---|
| Survey timestamp (UTC) | 2026-10-28T10:30Z – 10:45Z |
| Current Git HEAD | `ffefd644511b8235ba4499d81f8ea54783eacc00`; runtime = working tree chưa commit |
| Previous baseline SHA | `5b2574b4921f2c5c82e8f5ffc969c38774799213` |
| Runtime version | backend `dev` / `w12_folders_shares_v1`; ASR `sha256:b6ed7224e249…` |
| Evidence classification | Chỉ dùng: `RUNTIME-CONFIRMED`, `IMPLEMENTED-NOT-RUNTIME-VERIFIED`, `PARTIAL`, `DESIGN-ONLY`, `DEAD/LEGACY`, `NOT-FOUND`, `BROKEN` |
| Limitations | "RUNTIME-CONFIRMED" nghĩa là có dấu vết runtime: log, health, dòng DB hoặc artifact thực nghiệm. Không có phiên người dùng thật nào kể từ 06/10. Không gọi API có xác thực để thử tính năng. |

---

## 1. Kiểm chứng lại các mục A–M

| Mục | Câu hỏi | Kết luận 28/10 | Status | Evidence |
|---|---|---|---|---|
| A | Dual-model realtime | Vẫn ép `dual_*`→`cohere`; mọi config `use_dual_model=0` | `BROKEN` (so với thiết kế dual realtime) | `realtime_adapter.py:129-143`; DB |
| B | Gipformer | Có load (eager) nhưng không dùng ở realtime lẫn file (config tắt) | `PARTIAL` (loaded, không inference) | log khởi động; `cohere_server.py:739` |
| C | max_sessions | 12 (hard-coded); `MAX_SESSIONS=50` bị bỏ qua | `RUNTIME-CONFIRMED` (=12) | log; `cohere_server.py:730`; `session_manager_v2.py:95` |
| D | Diarization | Thread nền; config realtime 7/9 và file 1 đều bật; container hiện tại chưa chạy | `IMPLEMENTED-NOT-RUNTIME-VERIFIED` (bản hiện tại) | `realtime_transcriber.py:439-476` |
| E | Chroma | Container healthy; truy vấn theo `org_id`; lệch chiều không còn xoá collection; chưa thấy hoạt động truy vấn | `PARTIAL` | `speaker_memory.py:264-295` |
| F | TEN VAD | Không có module nào import | `DEAD/LEGACY` | grep |
| G | Translation onnx | onnx-int8 lỗi `torch.int4`, fallback torch; health vẫn báo onnx | `BROKEN` (backend onnx) / dịch vẫn hoạt động | log 2026-10-05 16:16Z |
| H | Grafana/Prometheus | Không có Prometheus ở ASR; backend `/api/metrics` dạng JSON (admin) | `DESIGN-ONLY` (Grafana); JSON metrics `IMPLEMENTED-NOT-RUNTIME-VERIFIED` | `observability_handler.go:28` |
| I | Feature flags | Vẫn chỉ `enable_streaming_dedup` được enforce | `PARTIAL` | `cohere_server.py:1050-1052` |
| J | Benchmark headline (P95 380 ms, 0,43%, RTF 0,04x, 50–80 phiên) | Không có raw; RTF đo được ≈0,19 (file, lô 10) | `NOT-FOUND` (raw) | `06` |
| K1 | Recording recovery (IndexedDB) | Lưu blob MediaRecorder mỗi 1 s; quét sau đăng nhập; upload khi người dùng xác nhận; **không** tự retranscribe | `IMPLEMENTED-NOT-RUNTIME-VERIFIED` | `app.js:1462-1569` |
| K2 | Reconnect | 6 lần, backoff; phiên ASR mới, không resume, không gửi audio bị mất | `PARTIAL` | `app.js:1630-1663` |
| K3 | Speaker switching thủ công | Chip speaker → `speaker_change` → `turn_boundary` | `IMPLEMENTED-NOT-RUNTIME-VERIFIED` | `app.js:1292`; `meeting_handler.go:463` |
| K4 | Map-reduce summary | Chunk ≤1600 token, map tuần tự, reduce deterministic bằng Go | `IMPLEMENTED-NOT-RUNTIME-VERIFIED` | `ai_summary_mapreduce.go:146` |
| K5 | Action items | Trích từ summary; trường có kiểu; PATCH/PUT | `RUNTIME-CONFIRMED` (16 dòng) | DB |
| K6 | Export Word | DOCX kèm trạng thái review | `IMPLEMENTED-NOT-RUNTIME-VERIFIED` | `ExportDocx:3693` |
| L | Realtime và file | Khác VAD, enhancement, postprocess, persistence | (xem `02 §3`) | — |
| M | Retranscribe / upgrading | Chạy trong thực nghiệm rt_off/rt_nhom2 (meeting 308/309, 990–994) | `RUNTIME-CONFIRMED` (artifact thực nghiệm) | `rt_off_summary.json`, `/tmp/rt_nhom2.log` |

## 2. Feature matrix

| Feature | Code | Runtime | Ghi chú |
|---|---|---|---|
| Realtime transcription (Cohere) | IMPLEMENTED | `RUNTIME-CONFIRMED` (thực nghiệm 01–05/10) | 0 phiên kể từ 06/10 |
| Nemotron streaming engine | IMPLEMENTED (untracked) | `PARTIAL` (đã suy luận trong thực nghiệm 03/10; không active) | Không có đường UI hay Go để chọn |
| LocalAgreement-2 | IMPLEMENTED | `PARTIAL` (A/B thực nghiệm; tắt ở production) | WER thực nghiệm kém hơn (26–62%) |
| Realtime trace theo tầng | IMPLEMENTED | `PARTIAL` (DOCUMENT `ban-va-3…`; tắt) | |
| Chunker VAD mới | IMPLEMENTED | `IMPLEMENTED-NOT-RUNTIME-VERIFIED` trên container hiện tại | |
| No-speech gate (file) | IMPLEMENTED | `RUNTIME-CONFIRMED` (pilot nhóm 4, artifact `/tmp/pilot_gateoff/*`) | Realtime chưa có gate tương đương |
| File và async transcription | IMPLEMENTED | `RUNTIME-CONFIRMED` (FLEURS 200 câu; 4 job qua UI đầu tháng 10) | |
| ASR task store và recovery | IMPLEMENTED (C `ffefd64`) | `IMPLEMENTED-NOT-RUNTIME-VERIFIED` | Recovery = đánh dấu failed, không chạy lại |
| Retranscribe ("nâng cấp") | IMPLEMENTED | `RUNTIME-CONFIRMED` | |
| Dedup streaming | IMPLEMENTED | `RUNTIME-CONFIRMED` (trace FLEURS bỏ 3 từ chồng lấn; DOCUMENT) | |
| Token commit | IMPLEMENTED | `IMPLEMENTED-NOT-RUNTIME-VERIFIED` | |
| Diarization realtime | IMPLEMENTED | `IMPLEMENTED-NOT-RUNTIME-VERIFIED` | |
| Diarization file / gán người nói | IMPLEMENTED | `PARTIAL` (thực nghiệm AMI: gán đúng 89,3%; xem `06`) | |
| Speaker enroll từ mẫu + backfill | IMPLEMENTED (U) | `PARTIAL` (3 profile, 9 embedding) | Backfill đọc transcript của mọi org (rủi ro) |
| Speaker memory Chroma | IMPLEMENTED | `PARTIAL` | |
| WebRTC NS (realtime) / spectral gating (file) | IMPLEMENTED | `PARTIAL` (spectral gating: thí nghiệm FLEURS B 9,02%) | |
| Phrase list / vocab injection | IMPLEMENTED | `PARTIAL` (mọi config `length(phrase_list)` = 0 hoặc NULL) | |
| Tourmii/ViBert | IMPLEMENTED | `PARTIAL` (thí nghiệm D 9,33%; tắt ở mọi config) | |
| AI summary + template | IMPLEMENTED | `RUNTIME-CONFIRMED` (12 summary, 1 template) | |
| Kiểm chứng trích dẫn + review status | IMPLEMENTED (U) | `RUNTIME-CONFIRMED` (`verified`/`unverified`/`legacy`) | |
| AI router hybrid + fallback | IMPLEMENTED (U) | `PARTIAL` (provider local đã dừng) | |
| LLM local (vLLM Qwen 9B AWQ) | Deploy file | `BROKEN` hiện tại (exited); trước đó `RUNTIME-CONFIRMED` (4 summary) | |
| Chat liên cuộc họp | API (C `cb0247e`) | `IMPLEMENTED-NOT-RUNTIME-VERIFIED`; không có UI | |
| Action items có kiểu | IMPLEMENTED | `RUNTIME-CONFIRMED` (16) | |
| FTS search | IMPLEMENTED | `RUNTIME-CONFIRMED` (`transcripts_fts`=76) | |
| Transcript revisions + diff | IMPLEMENTED (U) | `RUNTIME-CONFIRMED` (11.125) | Tăng dung lượng quá mức |
| Trash / restore / purge | IMPLEMENTED (U) | `RUNTIME-CONFIRMED` (145 audit; 94 meeting trong thùng rác) | Purge định kỳ tắt (`TRASH_RETENTION_DAYS=0`) |
| Folders / shares | IMPLEMENTED (U) | `IMPLEMENTED-NOT-RUNTIME-VERIFIED` (0 dòng) | |
| Mã hoá API key (secret_box) | IMPLEMENTED (U) | `RUNTIME-CONFIRMED` (3/3 `enc:v1:`) | |
| Rate limit login/upload/AI | IMPLEMENTED (U) | `IMPLEMENTED-NOT-RUNTIME-VERIFIED` | |
| Session version (thu hồi JWT) | IMPLEMENTED (U) | `IMPLEMENTED-NOT-RUNTIME-VERIFIED` | JWT vẫn 72 h |
| Kiểm tra `seq` gói WS | IMPLEMENTED phía Go | `BROKEN` (client không gửi `seq`) | |
| Pause/resume, waveform, PWA, service worker | IMPLEMENTED | `IMPLEMENTED-NOT-RUNTIME-VERIFIED` | |
| Version/health có schema | IMPLEMENTED (U) | `RUNTIME-CONFIRMED` | `version=dev` |
| Metrics JSON backend | IMPLEMENTED (U) | `IMPLEMENTED-NOT-RUNTIME-VERIFIED` | |
| Grafana | — | `DESIGN-ONLY` | |
| Translation NLLB | IMPLEMENTED | `RUNTIME-CONFIRMED` (torch); onnx `BROKEN` | |
| Benchmark harness Go | IMPLEMENTED (U) | `NOT-FOUND` (corpus seed không tồn tại; không có output) | |
| Kubernetes | yaml | `DEAD/LEGACY` | |
| Trang demo `web/live_transcription.html` | Python `:2001/` | `DEAD/LEGACY` nhưng vẫn public | |

## 3. Khoảng cách thiết kế/hiện thực vẫn còn

1. Dual-model realtime (thiết kế) và Cohere đơn (hiện thực).
2. Năng lực 50–80 phiên (thiết kế/compose) và 12 phiên (code); chưa có phép đo đồng thời.
3. Health translation báo onnx-int8 nhưng thực tế chạy torch.
4. Grafana/Prometheus chỉ có trong thiết kế.
5. Biến env của ASR không có tác dụng.
6. Tài liệu nói có reconnect/recovery bền bỉ, nhưng reconnect không resume và `seq` không được gửi.
7. Mục tiêu "AI local/air-gapped": provider mặc định của một user là endpoint bên ngoài; LLM local đã dừng.
