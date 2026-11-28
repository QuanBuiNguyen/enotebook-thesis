# 09 — Changelog kể từ baseline `5b2574b` (re-audit 2026-10-28)

| Trường | Giá trị |
|---|---|
| Survey timestamp (UTC) | 2026-10-28T10:30Z – 10:45Z |
| Current Git HEAD | `ffefd644511b8235ba4499d81f8ea54783eacc00`; runtime = working tree chưa commit |
| Previous baseline SHA | `5b2574b4921f2c5c82e8f5ffc969c38774799213` (ancestor của HEAD: đã kiểm tra) |
| Runtime version | backend `sha256:01b5374f1813…` (`dev`); ASR `sha256:b6ed7224e249…` |
| Evidence classification | CODE-CONFIRMED qua `git log`, `git diff --ignore-cr-at-eol 5b2574b`, đọc implementation (không suy từ commit message); RUNTIME khi có ghi chú |
| Limitations | Working tree dùng CRLF trong khi baseline dùng LF, nên diff thô bị phóng đại; đã dùng `--ignore-cr-at-eol`. Không dùng `git add`, `stash` hay `fetch`. Thay đổi chưa commit không có tác giả và thời điểm trong Git. **Không giả định** commit đã được deploy; trạng thái deploy được xác minh riêng trong `04`. |

---

## 1. Thống kê

| Phạm vi | File | + | − |
|---|---|---|---|
| Commit (`5b2574b..ffefd64`) | 68 | 4.888 | 657 |
| Toàn bộ (baseline → working tree) | 100 | 12.812 | 1.998 |
| `server/` + `cohere_asr/` | 10 | 1.531 | 385 |
| `backend/` (tracked) | 65 | 9.283 | 1.471 |
| `docker-compose.yml`, `deploy/`, Dockerfile | 3 | 85 | 1 |
| Untracked | 130 mục (trong đó khoảng 93 file `backend/internal`, 11 test, khoảng 15 script, `scripts/airgap/`, docs, `.bak`) | | |

**Commit sau baseline:**

| SHA | Ngày | Tiêu đề |
|---|---|---|
| `1a59a6c` | 2026-09-10 | phase1: vocab injection, enhancement split, FTS search, citations |
| `895c8c1` | 2026-09-10 | phase2: note SEEK, pause/resume, waveform, rename speaker |
| `cb0247e` | 2026-09-10 | phase3: summary templates, cross-meeting chat, action items |
| `c521284` | 2026-09-10 | phase4: thu âm bền bỉ, PWA, backup, test handlers, SLO |
| `27b8eb1` | 2026-09-23 | UI refresh (Workspace teal) |
| `8d98ef8` | 2026-09-23 | Docker build cache |
| `ffefd64` | 2026-09-25 | Harden ASR task lifecycle and recovery |

Ghi chú: 4 commit phase1–4 có ngày tác giả 10/09, **trước** ngày khảo sát baseline (13/09), nhưng không nằm trong `5b2574b`. Có thể ngày được đặt lại hoặc commit được rebase. Audit chỉ ghi nhận thứ tự trong Git, không suy luận gì thêm.

## 2. Bảng thay đổi theo 14 nhóm

C = committed, U = uncommitted/untracked.

| Nhóm | Component | Old (5b2574b) | New (runtime 28/10) | Commit | File / Symbol / Lines | Impact |
|---|---|---|---|---|---|---|
| 1 Kiến trúc | Engine realtime | Chỉ Cohere | Bộ chọn engine; Nemotron lazy | U | `realtime_adapter.py:create_adapter:341-355`; `nemotron_adapter.py` | Mở đường cho streaming RNN-T; production chưa dùng |
| 1 Kiến trúc | LLM local | Chỉ LLM ngoài | Service vLLM `enotebook-llm` (hiện đã exited) cùng AI router | U | `docker-compose.llm.yml`; `ai_router.go` | Hybrid local/cloud |
| 2 Realtime ASR | Chuẩn hoá mức | Đỉnh từng frame | Rolling peak | U | `cohere_server.py:1190-1200` | Ổn định biên độ |
| 2 Realtime ASR | Post-refinement | Bật | Tắt | U | `realtime_transcriber.py:103` | |
| 2 Realtime ASR | LocalAgreement-2 | — | Có, tắt bằng env | U | `local_agreement.py`; `realtime_transcriber.py:314-319, 494-595` | A/B nghiên cứu |
| 2 Realtime ASR | Lỗi cấu hình | Đóng âm thầm | Khung `INVALID_REALTIME_CONFIG` | U | `cohere_server.py:58-70` | |
| 3 File ASR | No-speech gate | — | Có (mặc định bật) | U | `cohere_server.py:410-423, 1678-1698`; `cohere_backend.py:517` | Hết ảo giác ở đoạn im lặng (E13) |
| 3 File ASR | VAD lỗi | Fallback cả file | `VADUnavailableError` hoặc 503 | U | `vad_utils.py:121-194`; `cohere_server.py:2007-2016` | Fail-closed |
| 3 File ASR | Sync batch | Gọi hàm không tồn tại (500) | Lặp theo file | U | `cohere_server.py:1844-1870` | **FIXED** |
| 3 File ASR | Task store | Chỉ trong bộ nhớ | SQLite + đánh dấu failed khi khởi động | **C `ffefd64`** | `server/task_store.py`; `cohere_server.py:723-726` | Bền vững |
| 4 Model | Nemotron 3.5 streaming int8 | — | FILE + code | U | `/models/nemotron`; `nemotron_transcriber.py` | |
| 4 Model | Qwen3.5-9B-AWQ | — | FILE (manifest PASS) | ngoài repo | `enotebook-deploy/2026-09-27-w00/model-manifest-verify.json` | |
| 5 Audio preprocessing | Tách enhancement | 1 cờ | `use_webrtc_ns` (realtime) / `use_spectral_gating` (file) phía Go | C `1a59a6c` | `models/asr_config.go:54-60` | Python vẫn chỉ đọc `use_enhancement` |
| 5 Audio preprocessing | Audio cho diarization | Sau enhancement | Trước enhancement | U | `cohere_server.py:397, 557, 1954` | |
| 6 VAD/chunking | Chính sách cắt streaming | Theo đồng hồ / N lần im lặng | Chỉ ở im lặng an toàn hoặc trần; trượt cửa sổ idle | U | `chunk_builder.py:418-550, 626, 651` | Giảm cắt giữa từ |
| 6 VAD/chunking | Ràng buộc cấu hình | — | `chuan_hoa_rang_buoc` | U | `chunk_builder.py:56-84` | |
| 6 VAD/chunking | Xác suất Silero | ≤8 cửa sổ | Mọi frame, giá trị max thật | U | `vad_utils.py:201-230` | |
| 6 VAD/chunking | Trần chunk | `buffer_max×1,5` | `max(chunk,3,0)` | U | `realtime_transcriber.py:227` | |
| 6 VAD/chunking | VAD chunk cho file | Không merge | `_merge_short_chunks` theo `min_chunk_s` | U | `cohere_backend.py:670` | E4: min 3,5 tốt hơn |
| 7 Diarization/speaker | Diarization realtime | Đồng bộ | Thread nền | U | `realtime_transcriber.py:439-476, 702` | Giảm độ trễ ASR |
| 7 Diarization/speaker | Embedding | Mọi đoạn | Đoạn dài nhất của mỗi speaker | U | `streaming_diarization.py:303-316` | |
| 7 Diarization/speaker | Chroma lệch chiều | **Xoá collection** | Ghi nhận, fallback | U | `speaker_memory.py:264-295` | **FIXED** (mất dữ liệu); khớp realtime vẫn trả rỗng |
| 7 Diarization/speaker | `/speaker_embedding`, enroll từ mẫu, backfill | — | Có | U | `cohere_server.py:834`; `speaker_handler.go` | |
| 7 Diarization/speaker | Nhãn fallback | `"SPEAKER_1"` | `null` | U | `cohere_server.py:2244` | Rủi ro với consumer |
| 7 Diarization/speaker | Cắt câu theo speaker | Theo ký tự | Theo từ | U | `cohere_server.py:2134` | **FIXED** cắt giữa từ |
| 8 Dedup/postprocess | Tourmii | Cắt ở 512 token | Cửa sổ 480 token, kiểm tra giữ ≥60% | U | `text_postprocess.py:582-745` | **FIXED** mất văn bản dài |
| 8 Dedup/postprocess | Phrase list | Lỗi thang RapidFuzz; ngưỡng 0,80–0,90 | Sửa thang; 0,92–0,98 | U | `text_postprocess.py:809-849, 924-929` | **FIXED** thay thế sai |
| 8 Dedup/postprocess | Phrase list cho file | Chỉ realtime | Cả file | U | `cohere_server.py:521-526` | |
| 9 Meeting/summary | Template, chat, action items | — | Có | C `cb0247e` | `main.go:420-429` | |
| 9 Meeting/summary | Map-reduce, router, kiểm chứng trích dẫn, review | — | Có | U | `ai_summary_mapreduce.go`, `ai_router.go`, `citation_verify.go` | |
| 9 Meeting/summary | Trash, revisions, folders | — | Có | U | `trash_service.go`, `transcript_revision_service.go`, `folder*_service.go` | Revision làm phình DB |
| 10 Frontend | Pause/resume, waveform, SEEK | — | Có | C `895c8c1` (+U) | `app.js:1992-2034, 1679-1708` | |
| 10 Frontend | IndexedDB backup, PWA, service worker | — | Có | C `c521284` (+U) | `app.js:1462-1569`; `sw.js` | Recovery có xác nhận thủ công |
| 10 Frontend | UI Workspace, deep-link, folders/trash | — | Có | C `27b8eb1` + U | `app.js:203-830` | |
| 11 API/data | Khoảng 40 route mới; 6 bảng mới + cột | — | Có | C + U | `03` | |
| 12 Deployment | Healthcheck, file secret, env `ENOTEBOOK_*`, mount nemotron, `ASR_TASK_DB` | — | Có | U | `docker-compose.yml` | |
| 12 Deployment | Nginx rate limit, log không ghi query | — | Có | U | `deploy/nginx/enotebook-https.conf` | |
| 12 Deployment | Bootstrap admin | `admin/admin` | Mật khẩu bootstrap hoặc ngẫu nhiên | U | `bootstrap_admin.go:56-91` | **FIXED** |
| 12 Deployment | Mã hoá API key | Plaintext | AES-GCM | U | `secret_box.go` | **FIXED** (RUNTIME 3/3) |
| 13 Testing/benchmark | Test Python mới (11), Go test (59 mới hoặc sửa), harness Go, script đo | — | Có | U | `tests/`, `backend/**_test.go`, `scripts/` | Có số liệu mức B (`06`) |
| 14 Refactor | Nhãn thương hiệu BTL86 và alias | Có | Đã xoá | U (`D btl86.png`) | `index.html`, `text_postprocess.py:784` | Trung lập hoá |

**Không đổi** (đã kiểm tra lại): `feature_flags.py`, `session_manager_v2.py` (12 phiên), `deduplication.py`, `token_committer.py`, `transcription_engine.py`, `dual_model_engine.py`, `diarization.py`, `ten_vad.py`, `noise_gain.py`, `translation_server.py`, `/health` và `/metrics` của ASR, việc bind argparse/env.

## 3. Gắn nhãn lại các kết luận của audit tháng 9 (mục III)

| File cũ | Kết luận tháng 9 | Nhãn 28/10 | Ghi chú |
|---|---|---|---|
| 00 | HEAD `5b2574b`, working tree sạch | **CHANGED** | HEAD `ffefd64`; 70 M / 1 D / 130 ?? |
| 00/04 | 5 container, image `v3.0.0` / `v2.0.0` | **CHANGED** | Cùng tag nhưng image ID mới; thêm `enotebook-llm` (exited) |
| 00/02 | Realtime ép `dual_*`→cohere | **UNCHANGED** | `realtime_adapter.py:129-143` |
| 00/02 | Gipformer load nhưng không dùng realtime | **UNCHANGED** | Thêm: mọi config tắt dual |
| 00/05 | `max_sessions=12` so với compose 50 | **UNCHANGED** | |
| 02/05 | Diarization thường tắt trong phiên | **CHANGED** | Config 7/9/1 bật; chạy trên thread nền |
| 00/05 | Chroma: không thấy hoạt động truy vấn | **UNCHANGED** (runtime) / **FIXED** (xoá collection) | |
| 05 | TEN VAD là dead code | **UNCHANGED** | |
| 00/04 | NLLB onnx-int8 → fallback torch | **UNCHANGED** | Log 05/10 |
| 05 | Grafana chỉ là design; ASR không có Prometheus | **UNCHANGED** | Backend có metrics JSON mới |
| 05 | Feature flags: chỉ dedup được enforce | **UNCHANGED** | |
| 06 | Headline P95 380 ms / 0,43% / RTF 0,04x / 50–80: DOCUMENT-ONLY | **UNCHANGED** (vẫn D) | Có số B mới thay thế |
| 06 | "Không có raw benchmark" | **CHANGED** | Có raw mức B (E1–E14) |
| 00/04 | GPU thực tế 4090 (tài liệu ghi 3060) | **UNCHANGED** | Thêm: dùng chung với chatbot-vllm |
| 04 | Cổng 8080/2001/2002 public | **UNCHANGED** | |
| 03/04 | DB: 6 meeting, 2 user, khoảng 2,6 MB | **CHANGED** | 110 meeting (94 trong thùng rác), 2 user, 1,17 GB |
| 03 | `admin/admin` seed | **FIXED** | bootstrap_admin |
| 03 | API key plaintext | **FIXED** | `enc:v1:` |
| 03 | JWT 72 h, không thu hồi | **CHANGED** | Vẫn 72 h; thêm session_version |
| 02 | Sync batch gọi hàm không tồn tại | **FIXED** | |
| 02 | VAD lỗi → decode cả file | **CHANGED** | Fail-closed |
| 05 | Trang demo legacy ở `:2001/` | **UNCHANGED** | |
| 05 | `MODEL_NAME`/`USE_DIARIZATION` env không bind | **UNCHANGED** | Thêm `VAD_THRESHOLD`, `MIN_CHUNK_SIZE` |
| 05 | Kubernetes yaml không dùng | **UNCHANGED** | |
| 00 | AI dùng LLM ngoài | **CHANGED** | Router hybrid; LLM local dừng; provider ngoài qua tunnel |
| 04 | Uptime 15–20 phút, có phiên lịch sử | **CHANGED** | Uptime khoảng 3 tuần; 0 phiên kể từ 06/10 |
| — | Clone `/home/phudu` khác HEAD | **UNKNOWN** | Không kiểm tra lại (theo yêu cầu không dùng) |

Không có kết luận nào bị **REGRESSED** theo nghĩa chức năng trước đây chạy được nay hỏng. Có các rủi ro mới (revision phình DB, nhãn `null`, `seq` không có tác dụng, LLM local dừng); xem `08 P2`. Không có kết luận nào thuộc loại **REMOVED**.
