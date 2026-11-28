# 02 — Pipeline ASR hiện tại (re-audit 2026-10-28)

| Trường | Giá trị |
|---|---|
| Survey timestamp (UTC) | 2026-10-28T10:30Z – 10:45Z |
| Current Git HEAD | `ffefd644511b8235ba4499d81f8ea54783eacc00`; **pipeline đang chạy = working tree chưa commit** (hash-verified cho ASR) |
| Previous baseline SHA | `5b2574b4921f2c5c82e8f5ffc969c38774799213` |
| Runtime version | ASR `cohere-asr:v2.0.0` (`sha256:b6ed7224e249…`, build 2026-10-04T06:32Z, start 2026-10-05T16:15Z); env: `ENOTEBOOK_ASR_ENGINE=cohere`, `ENOTEBOOK_LA=0`, `ENOTEBOOK_RT_TRACE=0` |
| Evidence classification | CODE-CONFIRMED (file:function:line trên working tree); RUNTIME-CONFIRMED (log khởi động, env, cấu hình DB đọc read-only) |
| Limitations | Container ASR hiện tại **không có phiên** realtime hoặc file nào kể từ khi khởi động (05/10 16:15Z), nên hành vi realtime mới chỉ chứng minh được ở mức code và qua các phiên thực nghiệm ngày 04–05/10 (DB có 224 + 10 revision `asr`). Số dòng có thể lệch nếu file thay đổi sau ngày khảo sát. |

---

## 1. Trace 14 stage — đường realtime

Cấu hình thực tế là cấu hình mà Go gửi kèm mỗi khung (`meeting_handler.go:822-866`), lấy từ `user_asr_configs`. Hai cấu hình realtime mặc định trong DB là id 7 và 9: VAD 0,38, chunk 3,0 s, min_chunk 0,6 s, overlap 0,4, silence 0,6, buffer 6–8 s, force_commit 2,5 s, diarization bật, postprocess tắt, dual tắt.

| # | Stage | Code | Config / default hiệu lực | File:function:line | Runtime status | Thay đổi so với tháng 9 | Cách mô tả trong luận văn |
|---|---|---|---|---|---|---|---|
| 1 | Thu âm browser | `getUserMedia` (EC/NS/AGC **off**), `AudioContext(16000)`, AudioWorklet downmix mono, Float32→Int16 | Mỗi frame 128 mẫu (≈8 ms) gửi ngay, không batch | `app.js:startRecording:1411-1426`; `audio_processor_worklet.js:process:20-51`; `sendBinaryAudio:1727-1740` | IMPLEMENTED; UI không có phiên qua nginx kể từ 01/10 | Không đổi về DSP. Mới: pause/resume (bỏ frame), waveform, MediaRecorder lưu IndexedDB song song | "Client lấy mẫu 16 kHz mono PCM16, không xử lý tín hiệu phía trình duyệt" |
| 2 | WebSocket | Khung `[u32 LE metaLen][JSON][PCM]`; browser `/api/ws/transcribe?token=` → Go relay → `ws://cohere-asr:2001/asr` | Reconnect tối đa 6 lần, backoff 1–10 s, **không resume** (phiên mới). `seq`/`start_ms` **không được gửi** | `app.js:connectWebSocket:1647`, `scheduleWsReconnect:1630-1645`; `meeting_handler.go:StreamTranscription:142-924` | IMPLEMENTED | Go thêm kiểm tra trùng/đảo thứ tự theo `seq` (`recording_session.go:84`), nhưng client không gửi `seq` nên cơ chế này **không có tác dụng** | Mô tả giao thức; ghi rõ là reconnect không tiếp nối trạng thái ASR |
| 3 | Ingest (Python) | Xác thực JWT, `create_session` (giới hạn 12), parse khung, tạo adapter ở khung đầu | `max_sessions=12` (hard-coded) | `cohere_server.py:websocket_endpoint:896-1037`, `:730`; `session_manager_v2.py:95-116` | RUNTIME-CONFIRMED (log `max_sessions=12`) | Thêm khung lỗi `INVALID_REALTIME_CONFIG` (58–70, 1256–1264) | "Mỗi kết nối là một phiên; tối đa 12 phiên đồng thời" |
| 4 | Tiền xử lý | Int16→float, resample (scipy nếu ≠16 kHz); **rolling peak** (×0,995 mỗi frame) × `amplify_factor`; WebRTC NS+AGC nếu `use_enhancement` | `rolling_level=1` mặc định; enhancement chỉ bật ở cấu hình 7 | `cohere_server.py:1190-1200`, `decode_and_resample:2319`; `realtime_transcriber.py:206-214`; `noise_gain.py` | IMPLEMENTED | Đổi từ chuẩn hoá theo đỉnh từng frame sang rolling peak (chưa commit). Hai cờ `use_webrtc_ns`/`use_spectral_gating` chỉ tồn tại ở Go; Python chỉ đọc `use_enhancement` | Phân biệt rõ: realtime dùng WebRTC NS/AGC, file dùng spectral gating |
| 5 | VAD | Silero streaming: kiểm tra mỗi 0,5 s trên cửa sổ 1,5 s; chạy đủ mọi frame 512 mẫu, reset state một lần | `vad_threshold` lấy từ cấu hình (0,38). Fallback argparse 0,38 (env 0,25 **bị bỏ qua**) | `vad_utils.py:get_speech_probability:201-230`; `chunk_builder.py:418-550` | IMPLEMENTED | Viết lại (trước đây lấy ≤8 cửa sổ rồi dừng sớm). TEN VAD **vẫn chưa nối** | "Silero VAD; TEN VAD là phương án chưa tích hợp" |
| 6 | Chunking | `StreamingVADChunkBuilder`: chỉ cắt khi đuôi im lặng ≥ max(0,8; silence) **và** buffer ≥ max(chunk, min_chunk), hoặc đạt trần `max(chunk_size, 3,0)`; trượt bỏ phần im lặng; idle-break sau 10 s; lọc RMS 0,01 | `chuan_hoa_rang_buoc`: buffer_max ≥ max_chunk, min_chunk ≤ max_chunk | `chunk_builder.py:56-84, 418-550, 626, 651`; `realtime_transcriber.py:218-242` | IMPLEMENTED | **Thay đổi lớn** (trước: cắt theo đồng hồ). Trần chunk từ `buffer_max×1,5` thành `max(chunk,3)` | Mô tả là thuật toán phân đoạn theo khoảng lặng an toàn có trần độ dài |
| 7 | Model | Bộ chọn engine: metadata `asr_engine` → env `ENOTEBOOK_ASR_ENGINE` → `cohere`. Cohere `_transcribe_impl` (CUDA) | Production: **Cohere**. Go không gửi `asr_engine` | `realtime_adapter.py:create_adapter:341-355`; `cohere_backend.py` | RUNTIME-CONFIRMED (load và warmup Cohere trong log; env `cohere`) | Mới: nhánh Nemotron (lazy) | "Realtime dùng Cohere Transcribe; Nemotron là engine thử nghiệm có thể chọn theo phiên" |
| 8 | Dual model | `DualModelTranscriptionEngine` chỉ khi `use_dual_model`; `dual_*` bị **ép về `cohere`** | Mọi cấu hình DB đều có `use_dual_model=0` | `realtime_adapter.py:129-143` | CODE-CONFIRMED: không chạy | **Không đổi** | "Realtime đơn mô hình" |
| 9 | Dedup | `StreamingDeduplicator` n-gram 2–15 ở ranh giới chunk; cờ `enable_streaming_dedup` | Bật (`use_dedup=1`) | `realtime_transcriber.py:628-634`; `cohere_server.py:1050-1052` | IMPLEMENTED | Không đổi logic; thêm điểm trace | Mô tả thuật toán khớp n-gram chồng lấn |
| 10 | Token commit | `TokenCommitter.commit_batch`: ranh giới câu → confidence → đồng thuận ngữ cảnh → timeout | `force_commit_timeout=2,5` | `token_committer.py:96-149`; `realtime_transcriber.py:655, 726-749` | IMPLEMENTED | Trim buffer giữ đủ audio cho diarization. LocalAgreement-2 có trong code nhưng **tắt** (`ENOTEBOOK_LA=0`, 314–319) | Có thể mô tả LocalAgreement như thực nghiệm (A/B), không phải tính năng đang dùng |
| 11 | Diarization | pyannote community-1 (lazy; cần HF token), fallback heuristic năng lượng. Chạy trên **thread nền** `enote-diarization` với snapshot buffer | interval/min_audio bị ép 10 s/15 s với community-1 | `realtime_transcriber.py:_diarization_info:439-476, 702`; `streaming_diarization.py:120-148` | IMPLEMENTED; trên container hiện tại chưa chạy | Đổi từ đồng bộ sang thread nền. Nhãn fallback đổi `"SPEAKER_1"` → `null` | Mô tả diarization trực tuyến bất đồng bộ; nêu độ trễ gán nhãn ≥10–15 s |
| 12 | Speaker memory | ECAPA 192-d, so khớp cosine 0,55, Chroma `query(where org_id)` | Chỉ khi `org_id≠0` | `speaker_memory.py:46, 167-199, 264-295`; `streaming_diarization.py:447-450` | PARTIAL: hoạt động truy vấn Chroma chưa được quan sát | Khi lệch chiều vector: **không xoá collection nữa**, ghi nhận rồi fallback (thực tế trả về rỗng) | "Bộ nhớ người nói theo tổ chức (thử nghiệm)"; không khẳng định độ chính xác |
| 13 | Hậu xử lý VN | Realtime: hotfix dấu câu → phrase list → khôi phục dấu câu cơ bản; `postprocess_text(apply_numbers=True)` khi gửi. Tourmii/ViBert **không** chạy ở realtime | Phrase list: ngưỡng 0,98/0,95/0,92, sàn 0,90 | `realtime_transcriber.py:640-649`; `cohere_server.py:1322`; `text_postprocess.py:809-849, 924-929` | IMPLEMENTED | Sửa lỗi thang RapidFuzz; nâng ngưỡng; bỏ alias riêng (BTL86/TA-21) | Tách rõ hậu xử lý nhẹ (realtime) và mô hình (file) |
| 14a | Persistence | Go đệm dòng, flush mỗi 16 dòng / 3 s / khi ngắt → `UpdateTranscript` → **ghi một `transcript_revision` cho mỗi lần flush** | `snapshot_text` tối đa 200k ký tự | `meeting_handler.go:194-257, 530`; `meeting_service.go:747, 772, 814` | RUNTIME-CONFIRMED (11.120 revision `asr`, khoảng 912 MB) | Mới (chưa commit): revision, kiểm tra quyền sửa (`GetMeetingForEdit`) | Nêu là hạn chế: snapshot toàn văn mỗi lần flush gây tăng dung lượng theo O(n²) |
| 14b | UI | Bubble theo speaker, buffer tạm, idle-break, chip speaker thủ công, ghi chú SEEK (−8 s), "Về cuối" | — | `app.js:handleMessage:1872-1965`, `tsBubbleEl:1837-1870` | IMPLEMENTED | Mới: waveform, pause, `data-ts` trên mọi bubble | Ảnh chụp UI cần chụp lại trên bản hiện tại |
| — | Kết thúc phiên | Stop → upload bản ghi MediaRecorder → `PUT status=completed` → `POST retranscribe` ("nâng cấp") | — | `app.js:stopBtn.onclick:2133-2186`; `meeting_handler.go:3135-3210` | IMPLEMENTED (đã dùng trong thực nghiệm rt_off/rt_nhom2) | Retranscribe yêu cầu quyền sửa; trạng thái `upgrading` có guard | "Bản realtime là bản nháp; hệ thống tự nâng cấp bằng đường file sau khi kết thúc" |

## 2. Sequence diagram (realtime hiện tại)

```mermaid
sequenceDiagram
  autonumber
  participant B as Browser (AudioWorklet)
  participant N as Nginx :8443
  participant G as Go backend
  participant P as Python ASR /asr
  participant M as Cohere (GPU)
  participant D as Diarization thread
  participant C as Chroma
  participant S as SQLite

  B->>N: WSS /api/ws/transcribe?meeting_id&config_id&token
  N->>G: upgrade
  G->>S: đọc user_asr_configs (mỗi khung)
  G->>P: WS /asr?token (forward)
  loop mỗi ~8 ms
    B->>G: [len][{sampleRate,record_id,finalized}][PCM16]
    G->>P: [len][metadata cấu hình + org_id + resume_text][PCM16]
    P->>P: decode, rolling-peak, (WebRTC NS/AGC)
    P->>P: Silero VAD 0.5 s / cửa sổ 1.5 s → chunk khi im lặng an toàn
    P->>M: transcribe(chunk)
    M-->>P: segments
    P->>P: dedup n-gram → hotfix/phrase list → TokenCommitter
    P-)D: snapshot buffer (≥15 s, mỗi ≥10 s)
    D-)C: query ECAPA centroid (org_id)
    D--)P: speakers (kết quả mới nhất)
    P-->>G: {lines, buffer_transcription, speakers, idle_break}
    G->>S: flush (16 dòng / 3 s) → transcripts + transcript_revisions
    G-->>B: JSON → bubble UI
  end
  B->>G: finalized=true, rồi đóng
  P-->>G: final lines
  B->>G: upload bản ghi + PUT completed + POST retranscribe
  G->>P: /transcribe_file_async (nâng cấp)
```

## 3. Đường file (sync và async) và so sánh tham số

Hàng đợi async gồm 2 worker (`cohere_server.py:754-759`); `process_transcription_task:360-599`. Các bước:
1. `librosa` 16 kHz, chuẩn hoá đỉnh 0,9.
2. Giữ một bản audio trước khi tăng cường để dùng cho diarization (397).
3. Spectral gating nếu `use_enhancement` (400–403).
4. No-speech gate `co_phat_hien_tieng_noi` (`ENOTEBOOK_NO_SPEECH_GATE`, mặc định bật; 410–423).
5. `transcribe_vad_chunked` (gộp chunk ngắn, VAD lỗi thì báo `VADUnavailableError`).
6. Dual model (nếu bật và có tiếng nói).
7. `postprocess_text`, Tourmii/ViBert nếu `use_postprocess`, rồi phrase list.
8. pyannote trên audio gốc.
9. Lưu `tasks.sqlite`. Khi khởi động lại, tác vụ dở dang được đánh dấu `failed`, **không** chạy lại (`task_store.py:39-45`).

| Tham số | Realtime WS | `/transcribe_file_async` | `/transcribe_file` (sync) |
|---|---|---|---|
| VAD | Silero streaming | Silero `get_speech_timestamps`, pad 300 ms | như async |
| vad_threshold (fallback server) | 0,38 | 0,30 | 0,38 |
| chunk / min_chunk | 3,0 / 3,5 (Go gửi 0,6) | 3,0 / 3,5 | 3,0 / 3,5 |
| overlap | 0,4 (giữ trong buffer) | 0,4 (**không dùng**) | 0,4 (**không dùng**) |
| No-speech gate | Không (VAD + RMS) | Có | Có (VAD lỗi → 503) |
| Enhancement | WebRTC NS + AGC | Spectral gating | Spectral gating |
| Dedup | Streaming 2–15 | n-gram 5–15 | n-gram 5–15 |
| Dual model | `dual_*` → cohere | Cả audio | Chỉ khi 1 file |
| Diarization | Thread nền, ECAPA | pyannote (audio gốc) | pyannote (không còn bắt buộc VAD) |
| Postprocess | regex + phrase list | regex + Tourmii/ViBert + phrase list | như async |
| Persistence | Go → SQLite | `tasks.sqlite`, sau đó Go | không |

Cấu hình file mặc định trong DB (id 1): VAD 0,30, chunk 10 s, min 3,5, overlap 1,0, silence 0,3, spectral gating bật, diarization bật, postprocess **tắt**, dual **tắt**.

## 4. Model inventory (mục VI)

| Model | Mục đích | Implementation | Trạng thái (PKG/FILE/LOADED/INFERENCE) | Active realtime? | Active file? | Device | Version | Evidence |
|---|---|---|---|---|---|---|---|---|
| CohereLabs/cohere-transcribe-03-2026 | ASR chính | HF transformers, eager attention | LOADED + warmup (RUNTIME); INFERENCE confirmed (thực nghiệm 01–05/10) | **Có** | **Có** | CUDA | HF repo id; revision không pin | Log khởi động; `cohere_server.py:127` |
| Gipformer-65M RNNT int8 | ASR phụ (dual) | sherpa-onnx | FILE 70 MB + LOADED (eager, `:739`) | Không (dual tắt hoặc bị ép) | Không (mọi config `use_dual_model=0`) | NOT VERIFIED | — | Log; `realtime_adapter.py:129-143`; DB |
| Nemotron 3.5 ASR streaming 0.6B 1120 ms int8 (2026-06-11) | ASR streaming thay thế | sherpa-onnx, `NemotronStreamingAdapter` | PKG + FILE 653 MB; **không LOADED** trong container hiện tại (lazy); INFERENCE đã chạy trong thực nghiệm (meeting 342, 2026-10-03) | Không (env `cohere`, Go không gửi `asr_engine`) | Không | NOT VERIFIED | Tên thư mục model | `/models/nemotron/…`; `rt_nm-104_summary.json` |
| Silero VAD | VAD | torch hub | LOADED (lazy) | Có | Có | CPU/GPU NOT VERIFIED | — | `vad_utils.py` |
| TEN VAD | VAD thay thế | `cohere_asr/ten_vad.py` | Code có, không ai import | Không | Không | — | — | grep import |
| pyannote speaker-diarization-community-1 | Diarization | pyannote.audio | Lazy; trên container hiện tại chưa load | Có nếu cấu hình bật (7, 9) | Có (1) | CUDA nếu có | `PYANNOTE_MODEL` | `diarization.py:78` |
| SpeechBrain ECAPA spkrec-ecapa-voxceleb | Embedding người nói 192-d | speechbrain | Lazy | Có (diarization) | Qua `/speaker_embedding` | CUDA nếu có | — | `speaker_memory.py:167-199` |
| Tourmii / ViBert | Khôi phục dấu câu và viết hoa | transformers | Lazy; không active | Không | Không (mọi config `use_post_process=0`) | NOT VERIFIED | — | DB; `text_postprocess.py:687-745` |
| NLLB-200 distilled 600M | Dịch | transformers (**torch**; onnx-int8 lỗi `torch.int4`) | LOADED; INFERENCE (1 bản dịch trong DB) | — | — | CPU | — | Log translation 2026-10-05 16:16Z |
| Qwen3.5-9B-AWQ-4bit (`enotebook-local`) | LLM tóm tắt local | vLLM | FILE (manifest PASS 2026-09-27, revision `156edc4b…`); container **exited** | — | — | GPU (khi chạy) | AWQ 4-bit | `model-manifest-verify.json`; 4 summary có `provider_id=3` |
| LLM bên ngoài (tunnel, provider 13) | Tóm tắt | OpenAI-compatible | INFERENCE (5 summary) | — | — | không rõ | model name "1" | DB (chỉ host, key đã mã hoá) |
| wav2vec2-base-960h | Thử nghiệm | — | Chỉ xuất hiện trong pilot | Không | Không | — | — | script pilot |

## 5. Kiểm chứng các mục pipeline

- **A. Dual-model realtime:** UNCHANGED. Vẫn ép về `cohere` (`realtime_adapter.py:129-143`).
- **B. Gipformer:** UNCHANGED. Có load, không dùng trong production; ngoài ra mọi config đều tắt dual.
- **F. TEN VAD:** UNCHANGED. Chưa nối.
- **D. Diarization:** CHANGED. Chạy trên thread nền; diarization của file dùng audio trước khi tăng cường; nhãn rỗng là `null`. Rủi ro là phía consumer xử lý `null` chưa được xác minh.
- **E. Chroma:** CHANGED (FIXED một phần). Không còn xoá collection khi lệch chiều vector. Thay vào đó lệch 192-d/256-d làm truy vấn realtime **lặng lẽ trả về rỗng**.
- **L. Realtime và file:** xem bảng §3.
- **M. Retranscribe / "upgrading":** IMPLEMENTED. Có guard trạng thái và guard thay đổi đồng thời (409). Mức cải thiện đo được: WER 25–33% → 8–12% (B; xem `06`).
