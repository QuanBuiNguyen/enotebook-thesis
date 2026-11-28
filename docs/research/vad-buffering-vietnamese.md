# VAD Buffering for Vietnamese — Research

**Date**: 2026-07-31
**Status**: ✅ IMPLEMENTED (param đã áp dụng: `silence_threshold 0.6→0.5`, `VAD_SPEECH_PAD_MS 400→300`)
**Classification**: Community Standard (nhiều implementation độc lập hội tụ cùng giá trị)

---

## Câu hỏi nghiên cứu

Đối với tiếng Việt, người ta thường buffer VAD như thế nào? Cụ thể: threshold, min speech/silence duration, prefill padding, max buffer, cơ chế commit.

## Phương pháp

Phân tích code thật của 2 dự án streaming ASR tiếng Việt + guide Silero VAD v6 + paper survey ACL 2026:

1. [`welcomyou/sherpa-vietnamese-asr`](https://github.com/welcomyou/sherpa-vietnamese-asr) — sherpa-onnx transducer + Silero ONNX, `streaming_asr.py`
2. [`dinhduongnguyen/Streaming-ASR-Vietnamese`](https://github.com/dinhduongnguyen/Streaming-ASR-Vietnamese) — Whisper CT2 finetuned cho VN, LiveKit-style adapter, `streaming/vad_streaming.py`
3. Soniqo Silero VAD v6 guide — state machine 4 trạng thái (silence/pendingSpeech/speech/pendingSilence)
4. ACL 2026 Findings "Vietnamese Automatic Speech Recognition: A Revisit" (2026.findings-eacl.345)

---

## Kết quả: Params từ các nguồn

| Tham số | sherpa-vietnamese-asr | Streaming-ASR-Vietnamese (LiveKit-style) | Soniqo Silero v6 guide | Khoảng hội tụ |
|---|---|---|---|---|
| VAD threshold | 0.3 | 0.5 (+ExpFilter α=0.35 smoothing) | onset 0.5 / offset 0.35 | **0.3–0.5** |
| Min speech (trigger) | 0.3s | 0.05s | 0.25s | **0.05–0.3s** |
| Min silence (commit) | 0.6s (12 chunks × 50ms) | 0.4s | 0.1s | **0.4–0.6s** |
| Prefill/pad | 0.3s (giảm từ 0.5s) | 0.2s | — | **0.2–0.3s** |
| Max buffered speech | 12s | 12s | — | **12s** |
| Partial decode | mỗi ~1s, throttle + backpressure | mỗi +1s speech | — | **~1s** |
| Tail padding | 300ms trước final decode | — | — | 300ms |

### Cơ chế streaming chung (cả 2 repo)

- **Silero VAD chạy liên tục window 512 mẫu (32ms @16kHz)**, giữ LSTM state (h/c) xuyên suốt luồng — không reset giữa chừng.
- **Trigger**: prob > threshold đủ `min_speech_duration` → chuyển sang trạng thái speech, tạo stream mới.
- **Prefill ring buffer** 0.2–0.3s trước onset (context cho ASR bắt câu sớm).
- **Commit** khi silence liên tục > `min_silence_duration` → feed tail padding 300ms → final decode → reset.
- **Force flush** khi speech > max (12s) — soft reset (giữ LSTM warm), chỉ full reset khi silence thật.
- **Partial**: decode mỗi ~1s, skip nếu queue lag > ~0.5s (backpressure).

### Điểm quan trọng riêng cho tiếng Việt

1. **Prefill ngắn tránh hallucination**: sherpa-vietnamese-asr chủ động giảm context 0.5s→0.3s (Issue A1) — noise/im lặng đầu stream quá dài đưa nhiễu vào ASR. → Pad 0.2–0.3s là đủ, không nên quá 0.4s.
2. **Tiếng Việt đơn âm tiết** → khoảng lặng giữa âm tiết ngắn; trigger phải nhanh (min speech thấp 0.05–0.3s) nhưng commit không được quá nhạy (0.4–0.6s) nếu không sẽ cắt câu giữa chừng.
3. **LSTM state phải liên tục**: window nhảy cóc/corrupt state → VAD miss speech. (Đã fix trong project này: `get_speech_probability` multi-window + `reset_states` trước mỗi sample.)

---

## Đối chiếu với config hiện tại (project)

| Param | Trước | Sau (đã áp dụng) | Khoảng hội tụ | Nhận xét |
|---|---|---|---|---|
| `vad_threshold` | 0.38 | 0.38 (giữ) | 0.3–0.5 | ✅ |
| `VAD_MIN_SPEECH_DURATION_S` | 0.2 | 0.2 (giữ) | 0.05–0.3 | ✅ |
| `silence_threshold` / `VAD_MIN_SILENCE_DURATION_S` | 0.6 | **0.5** | 0.4–0.6 | ⚠️→✅ đầu range, commit nhanh hơn |
| `VAD_SPEECH_PAD_MS` | 400 | **300** | 0.2–0.3s | ⚠️→✅ giảm hallucination đầu chunk |
| `buffer_max_duration` | 6.0 | 6.0 (giữ) | 12s (các repo) | ✅ dưới 12s, khớp giới hạn chunk Cohere |

### Files đã sửa

| File | Thay đổi |
|---|---|
| `cohere_asr/vad_utils.py` | `VAD_MIN_SILENCE_DURATION_S` 0.6→0.5, `VAD_SPEECH_PAD_MS` 400→300 |
| `cohere_asr/realtime_transcriber.py` | `RealtimeConfig.silence_threshold` 0.6→0.5 |
| `server/realtime_adapter.py` | `silence_threshold` default 0.6→0.5 (2 chỗ) |
| `backend/internal/models/asr_config.go` | `SilenceThreshold` gorm default 0.6→0.5 |
| `backend/internal/handlers/asr_config_handler.go` | recommended preset + form input 0.6→0.5 |

> Lưu ý: `test_vad_utils.py::test_vad_min_silence_duration` mong đợi 0.5 — trước đây fail vì code 0.6, giờ khớp. (Hai test khác trong file — `test_vad_default_threshold` 0.25 và `test_vad_min_speech_duration` 0.3 — vẫn fail pre-existing vì giá trị đã được điều chỉnh trong code: threshold 0.38, min_speech 0.2.)

---

## Khuyến nghị tiếp theo (chưa làm)

1. **Hysteresis 2 ngưỡng** (onset/offset như Soniqo: 0.5/0.35) — nếu vẫn bị cắt câu giữa chừng, đáng thử.
2. **ExpFilter smoothing** (α≈0.35) trên prob VAD (LiveKit-style) — giảm flapping gần ngưỡng.
3. **Tail padding 300ms** trước final decode — hiện project chưa có.
4. **Backpressure partial decode** — nếu CPU không theo kịp realtime.
5. Test thực tế trên server: nói liên tục 2–3 phút, kiểm tra `has_speech` + độ trễ commit.

## Trade-offs

- `silence 0.5` so với 0.6: commit nhanh hơn ~100ms, rủi ro cắt câu cao hơn chút ở người nói ngắt nghỉ dài. Giữ 0.5 vì tiếng Việt đơn âm tiết, người dùng kỳ vọng phản hồi nhanh.
- `pad 300` so với 400: ít nhiễu đầu chunk hơn (chống hallucination), mất chút context âm tiết đầu. 300ms vẫn đủ cho tiếng Việt.

## Nguồn

- https://github.com/welcomyou/sherpa-vietnamese-asr/blob/main/streaming_asr.py
- https://github.com/dinhduongnguyen/Streaming-ASR-Vietnamese/blob/master/streaming/vad_streaming.py
- https://github.com/snakers4/silero-vad (Soniqo guide, Silero v6 stateful)
- ACL 2026 Findings: "Vietnamese Automatic Speech Recognition: A Revisit" (2026.findings-eacl.345)
