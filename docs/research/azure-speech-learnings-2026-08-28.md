# Học từ Azure AI Speech Service — Áp dụng cho E-Notebook (Accuracy First)

**Ngày:** 2026-08-28  
**Nguồn:** https://learn.microsoft.com/en-us/azure/ai-services/speech-service/  
**Mục tiêu:** Ưu tiên chính xác > tốc độ — học cách Azure cân bằng realtime vs file để áp dụng cho pipeline Cohere + Gipformer + pyannote hiện tại.  
**Trạng thái:** Tài liệu nghiên cứu — đã đối chiếu code thực tế `cohere_asr/*`, `server/*`, `backend/internal/services/asr_config_service.go`.

---

## 1. Tổng quan Azure phân tách 3 API rõ ràng

| Azure API | Đặc tính | E-Note tương ứng |
|-----------|----------|-----------------|
| **Real-time** (WS, 15s max, `recognizing`/`recognized`) | Partial low-latency + final | `WS /asr` |
| **Fast Transcription** (sync, <5h, display form) | Trả ngay, display punctuated | `POST /transcribe_file` (sync) |
| **Batch Transcription** (async, lexical + display, 24h) | Lưu blob, poll, hỗ trợ diarization + LID | `POST /transcribe_file_async` |

**Học:** Giữ tách như hiện tại, nhưng **phân biệt `display` vs `lexical`** như Azure. Hiện cả 2 endpoint của bạn đều trả `lexical` thô. Nên: Fast → `display` (đã qua `PostProcessor tourmii`), Batch → cả 2.

---

## 2. Semantic Segmentation (bài học lớn nhất cho vụ `Ki.`)

**Vấn đề bạn gặp:** `SilenceThreshold 0.6s` cắt giữa từ `"ngh. | Ĩa là."` vì pause 0.3s giữa âm tiết tiếng Việt.

**Azure:**
```python
speech_config.set_property(PropertyId.Speech_SegmentationStrategy, "Semantic")
# Cắt khi gặp . ? ! chứ không phải khi im lặng
```
Giải quyết `over-segmentation` (pause ngắn cắt nhầm) và `under-segmentation` (nói 20s không nghỉ → wall of text).

**Áp dụng cho E-Note:**
- Trong `cohere_asr/token_committer.py` đã có 4 strategy: `high-confidence`, `context-agreement`, `sentence-boundary`, `force-timeout`. Hiện `force_commit_timeout 2.5s` (đã nâng 6.0s) vẫn cắt trước khi gặp `.!?`.
- **Đề xuất thiết thực:** Đợi `sentence-boundary` trước khi flush, chỉ `force` khi quá `BufferMaxDuration 12s`. Tăng `SilenceThreshold 1.0s` (đã làm) + để `TokenCommitter` ưu tiên `sentence-boundary`.

**Phân loại:** Community Standard (Azure GA từ SDK 1.41) — áp dụng ngay, cost <10ms.

---

## 3. Post-stream Refinement (vừa nhanh vừa chuẩn)

**Azure:**
```python
speech_config.set_property(PropertyId.SpeechServiceResponse_PostProcessingOption, "PostRefinement")
# 2 pass song song: pass1 streaming low-latency (partial), pass2 full-context refine → chỉ thay final result
# Monolingual GA, Multilingual preview (25 lang, AutoDetectSourceLanguageConfig)
```
Intermediate vẫn `~380ms`, final được sửa bằng ngữ cảnh rộng, không tính vào first-token latency.

**E-Note hiện có 50%:** `backend/public/static/js/app.js:1032` sau `Kết thúc & Lưu` tự `POST /retranscribe` = pass2 batch ghi đè streaming vụn.

**Học:** Thêm pass2 **ngay trong phiên**, không đợi bấm Lưu. Mỗi `DiarizationInterval 6s`, chạy `CohereASR.transcribe_vad_chunked(buffer 30s)` async, so WER với streaming, nếu khác thì `appendTurnSummary` patch. Đúng trade-off bạn OK delay: giữ partial nhanh, final chuẩn.

**Phân loại:** Community Standard (Azure GA) — làm được với 1 job nền.

---

## 4. Diarization với Intermediate Results

**Azure:**
```python
speech_config.set_property(PropertyId.SpeechServiceResponse_DiarizeIntermediateResults, 'true')
# TRANSCRIBING: Speaker Unknown → Guest-1 → Guest-2 (dần chính xác)
# TRANSCRIBED:  Speaker Guest-1 (final)
```
`ConversationTranscriber` trả `transcribing` (partial, Unknown) và `transcribed` (final, Guest-1/2). Tách bạch để UI không nhấp nháy.

**E-Note:** `StreamingDiarization` chạy mỗi 8s (đã về 6s), nhưng `heuristic energy` tạo `5 người` vì thiếu embedding. `SpeakerMemory` in-memory → không cross-session. Đã fix `chromadb 1.0.8 + HttpClient http://chroma:8000` + `HF_TOKEN` cache `pyannote/speaker-diarization-community-1`.

**Học:** Copy Azure: bật `DiarizeIntermediateResults=true` thì UI hiện `Unknown` cho partial, chỉ chốt `Guest-X` khi final. Tránh vụ `SPEAKER_1 0:00:00 Chỉ riêng c.` nhấp nháy đổi ID.

**Phân loại:** Community Standard — chỉ là UX, không tốn model.

---

## 5. Custom Speech vs Phrase List (liên quan dual model)

**Azure:**

| Capability | `vi-VN` | Ghi chú |
|------------|---------|---------|
| `vi-VN` STT | ✅ Fast, ❌ PostRefinement, Plain text + Phrase list | Chỉ `Plain text` + `Phrase list`, không có `Audio + transcript` training |
| `Phrase list` | Runtime, không cần train | Dùng cho tên đơn vị, địa danh |
| `Custom speech` | Cần audio + transcript, deploy endpoint | Dành cho domain lớn (Olympic) |

**E-Note:** `dual_cohere` luôn ra Cohere, hotwords Gipformer vô dụng (`ROADMAP-ROI.md:43`). Giữ `UseDualModel=false` là đúng như bạn quyết. Thay vì dual, dùng **phrase list** kiểu Azure: truyền `ASR hotwords` là tên BTL86, địa danh vào `CohereASR` context biasing hoặc `PostProcessor` sau. Rẻ hơn dual mà đúng bệnh “tên riêng” hay sai.

**Phân loại:** Emerging Practice cho `vi-VN` — Phrase list có, Custom speech training chưa cần.

---

## 6. Language Support & Containers

- `vi-VN` trong Azure: chỉ `Fast` và `Phrase list`, không có `PostRefinement` monolingual/multilingual. Nên nếu bạn cân nhắc hybrid Azure + Cohere, `vi-VN` sẽ thiệt.
- Azure Speech containers (`speech-container-howto`) cho phép host on-prem với WS endpoint `http://host:5000` — tương tự bạn đang `cohere-asr:2001`. Học được cách healthcheck `curl -f http://localhost:2001/health` bạn đã có là chuẩn.

---

## 7. Roadmap áp dụng cho E-Note (Accuracy First, bạn OK delay 800-1100ms)

**Đã làm (commit `bb9c1db` + `606f1f3` + `ac55327` + lần này):**
- `MinChunkSize 0.6→5.0`, `Overlap 0.4→2.0`, `Silence 0.6→1.0`, `Buffer 6→12`, `Force 2.5→6s` (Go `asr_config_service.go`)
- Dedup NFKD tiếng Việt, `DedupMinNgram 2→3`, lightweight postprocess `restore_basic_sentence_punctuation`
- `chromadb 1.0.8` + `CHROMA_URL` HttpClient
- **Mới 2026-08-28:** `TokenCommitter` semantic flush (boundary trước high_confidence) — Azure Semantic Segmentation
- **Mới 2026-08-28:** Post-refinement song song mỗi 15s (`StreamingConfig.enable_post_refinement`) — Azure PostRefinement, 4 param mới, chạy `asyncio.to_thread` không block
- **Mới 2026-08-28:** Phrase list runtime cho `BTL86/Bộ Tư lệnh 86` (`UserAsrConfig.PhraseList` CSV → metadata JSON → `apply_phrase_list` fuzzy) — **cập nhật 2026-08-28 8 điểm**: window 1..5 (bắt `be te lo 86` → `BTL86`), RapidFuzz thay SequenceMatcher, normalize `-_/`→space, index theo chữ cái đầu `O(n*k)`, chọn best score rồi mới thay, ngưỡng theo độ dài `1 tok 0.90 / 2 tok 0.87 / ≥3 0.80`, alias `BTL86: [be te lo 86, b t l 86]`, `TA-21: [ta 21]`
- **Mới 2026-08-28:** Diarization UX `Unknown` cho `transcribing`, `Guest-X` chỉ cho `transcribed` (app.js)

**Không làm:** Bật `dual_auto` — tốn GPU, WER không giảm như đã đo.

---

## 8. Known Limitations & Next Steps

- `vi-VN` không có `PostRefinement` multilinguial trên Azure — nếu hybrid, phải tự làm post-refinement như mục 2.
- `GORM model default 0.6` vẫn lệch runtime `5.0` — đã thêm `Ensure` auto-migrate, nhưng code trực tiếp `First(&config)` sẽ lại lấy 0.6. Cần xóa GORM default.
- Cần benchmark WER thực tế: chạy 20 file VIVOS qua `scripts/asr_benchmark.py` so `cohere` vs `gipformer` vs `dual` để có số liệu thay vì đồn.

---

*Classification: Community Standard (Azure GA) cho 1-4, Emerging Practice cho 5.*
