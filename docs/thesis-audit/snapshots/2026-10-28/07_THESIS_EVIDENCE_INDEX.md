# 07 — Chỉ mục bằng chứng cho luận văn (re-audit 2026-10-28)

| Trường | Giá trị |
|---|---|
| Survey timestamp (UTC) | 2026-10-28T10:30Z – 10:45Z |
| Current Git HEAD | `ffefd644511b8235ba4499d81f8ea54783eacc00`; runtime = working tree chưa commit |
| Previous baseline SHA | `5b2574b4921f2c5c82e8f5ffc969c38774799213` |
| Runtime version | backend `sha256:01b5374f1813…` (`dev`, `w12_folders_shares_v1`); ASR `sha256:b6ed7224e249…` |
| Evidence classification | CODE / RUNTIME / DOCUMENT; benchmark A–D (xem `06`) |
| Limitations | Đường dẫn trong `/tmp` dễ mất; nên sao lưu sang thư mục bằng chứng có kiểm soát trước khi viết. Line number theo working tree ngày 28/10. File chưa commit có thể đổi mà không để lại lịch sử. |

---

## 1. Phân loại nội dung luận văn

| Loại | Nội dung | Cách trình bày |
|---|---|---|
| **Lý thuyết / thư viện kế thừa** | Kiến trúc encoder–decoder (Cohere Transcribe), RNN-T (Gipformer, Nemotron streaming), Silero VAD, pyannote, ECAPA-TDNN, NLLB, LocalAgreement (whisper-streaming), WebRTC NS/AGC, spectral gating, FTS5, AES-GCM | Ch2. Trích nguồn gốc; không coi là đóng góp |
| **Thiết kế / tích hợp** | Giao thức khung WS; adapter chọn engine theo phiên; chunker VAD streaming có ràng buộc; dedup n-gram ranh giới; TokenCommitter; diarization nền kèm speaker memory; no-speech gate; mô hình 2 pha realtime→nâng cấp; AI router hybrid; map-reduce summary kèm kiểm chứng trích dẫn; revision/trash/folder | Ch3. Trích file:symbol:line |
| **Tính năng đang vận hành (RUNTIME)** | Realtime Cohere, file/async, retranscribe, AI summary kèm review status, action items, FTS, trash, revisions, mã hoá key, dịch NLLB (torch) | Ch3/Ch4. Kèm health, DB count, log |
| **Phần kiểm chứng được (B)** | E1–E14 trong `06` | Ch4. Kèm hạn chế |
| **Phần chưa có bằng chứng** | Latency P95, năng lực đồng thời, DER, chất lượng summary, headline cũ (D) | Ch4 "hạn chế" hoặc bỏ |
| **Hướng phát triển** | Dual realtime, Nemotron production, TEN VAD, Prometheus, bind env, resume WS, gate cho realtime | Ch5 |

## 2. Chỉ mục claim → bằng chứng

| # | Claim có thể viết | Evidence (đường dẫn / lệnh) | Loại |
|---|---|---|---|
| 1 | Hệ thống gồm 5 dịch vụ Docker (nginx, Go, ASR, translation, Chroma) trên 1 RTX 4090 | `docker ps`; `docker-compose.yml`; `04 §1` | RUNTIME |
| 2 | Client gửi PCM16 16 kHz mono theo khung `[u32][JSON][PCM]` | `app.js:1411-1426, 1727-1740`; `audio_processor_worklet.js:20-51` | CODE |
| 3 | Realtime dùng Cohere đơn mô hình; dual bị vô hiệu | `realtime_adapter.py:129-143`; DB `use_dual_model=0` | CODE + RUNTIME |
| 4 | Engine Nemotron có thể chọn theo phiên (thử nghiệm) | `realtime_adapter.py:341-355`; `nemotron_transcriber.py:66-146`; `rt_nm-104_summary.json` | CODE + B |
| 5 | Chunker cắt tại khoảng lặng an toàn, có trần độ dài | `chunk_builder.py:56-84, 418-550` | CODE |
| 6 | Diarization chạy nền, không chặn luồng ASR | `realtime_transcriber.py:439-476, 702` | CODE |
| 7 | Đường file chặn ảo giác bằng no-speech gate | `cohere_server.py:410-423, 1678-1698`; `cohere_backend.py:517`; E13 | CODE + B |
| 8 | Tác vụ async được lưu bền vào SQLite | `server/task_store.py`; `cohere_server.py:723-726` | CODE (commit `ffefd64`) |
| 9 | Bản realtime được "nâng cấp" bằng đường file sau phiên | `app.js:2133-2186`; `meeting_handler.go:3135-3210`; E8/E9 | CODE + B |
| 10 | WER file khoảng 9,75% / CER 5,60% trên FLEURS vi 200 câu | `/tmp/fleurs.log`; `scripts/fleurs_cham.py` | B |
| 11 | Spectral gating và Tourmii cải thiện nhẹ WER FLEURS (9,02% / 9,33%) | `/tmp/fleurs_bien.log` | B |
| 12 | min_chunk 3,5 s tốt hơn 0,6 s trên đường file (9,78% và 11,69%), kết quả lặp lại được | `/tmp/fleurs_lap.log` | B |
| 13 | Gán người nói đúng 89,3% từ trên AMI ES2002b | `/tmp/do_ami.log` | B |
| 14 | AI summary có kiểm chứng trích dẫn và trạng thái review | `citation_verify.go:86`; DB `review_status` | CODE + RUNTIME |
| 15 | API key AI được mã hoá AES-GCM khi lưu | `secret_box.go`; DB 3/3 `enc:v1:` | CODE + RUNTIME |
| 16 | Xoá mềm kèm nhật ký xoá | `trash_service.go`; DB `deletion_audits`=145 | CODE + RUNTIME |
| 17 | Lịch sử phiên bản transcript | `transcript_revision_service.go:75`; DB 11.125 | CODE + RUNTIME |
| 18 | Dịch NLLB chạy CPU (torch; onnx-int8 thất bại) | log translation; `/health` | RUNTIME |
| 19 | Giới hạn 12 phiên realtime đồng thời | `cohere_server.py:730`; `session_manager_v2.py:95`; log | CODE + RUNTIME |
| 20 | Hệ thống có endpoint health kèm schema version | `GET /health` | RUNTIME |

## 3. Claim KHÔNG được viết

- Dual-model realtime đang chạy.
- Nemotron đang phục vụ production.
- TEN VAD hoặc Grafana đang vận hành.
- 50–80 phiên mỗi GPU; P95 380 ms; lỗi 0,43%; RTF 0,04x.
- "Hệ thống AI hoàn toàn nội bộ / air-gapped". Hiện tại: LLM local đã dừng và có provider bên ngoài.
- "Reconnect tiếp nối phiên không mất dữ liệu". Hiện tại: phiên mới; audio trong lúc mất kết nối chỉ được giữ ở bản ghi MediaRecorder.
- Bất kỳ số liệu nào gắn với RTX 3060.
- "Phiên bản `ffefd64` là bản đang chạy".

## 4. Gợi ý lưu giữ bằng chứng (không thực hiện trong đợt này)

Trước khi viết Ch4, nên sao lưu `/tmp/fleurs*.log`, `/tmp/gp_*.log`, `/tmp/rt_*.log`, `/tmp/nhom4.log`, `/tmp/do_ami.log`, `/tmp/fleurs_out/` và `/tmp/pilot_gateoff/` sang thư mục bằng chứng có kiểm soát (ví dụ `enotebook-deploy/<ngày>/evidence/`), kèm checksum, và ghi rõ chúng được tạo trên image nào.
