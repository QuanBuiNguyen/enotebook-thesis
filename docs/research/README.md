# Research Documents

## Legend

| Tag | Meaning |
|-----|---------|
| ✅ **IMPLEMENTED** | Nghiên cứu đã được code hoá, chạy production |
| ⚠️ **PARTIAL** | Một phần đã làm, một phần chưa |
| ❌ **NOT IMPLEMENTED** | Mới dừng ở research, chưa có code |
| 📖 **REFERENCE** | Thông tin tham khảo, không phải spec |
| 🗄️ **HISTORICAL** | Quyết định đã thay đổi, giữ để trace |

---

## Implemented

| Doc | Status | Ghi chú |
|-----|--------|---------|
| [`streaming-optimization.html`](streaming-optimization.html) | ✅ | VAD tuning, chunking, config defaults đã áp dụng hết |
| [`vad-buffering-vietnamese.md`](vad-buffering-vietnamese.md) | ✅ | VAD buffer params theo chuẩn VN: silence 0.5, pad 300ms |
| [`asr-quality-dual-model.html`](asr-quality-dual-model.html) | ✅ | Dual model engine đã code, vừa wire cho file endpoint |
| [`diarization-speaker-memory.html`](diarization-speaker-memory.html) | ✅ | pyannote 4.x + community-1 + ChromaDB speaker memory |
| [`vietnamese-text-post-processing.html`](vietnamese-text-post-processing.html) | ✅ | Tourmii + ViBert + number norm + fuzzy match |
| [`offline-mode-postproc.html`](offline-mode-postproc.html) | ⚠️ | Gipformer loaded nhưng chỉ dùng khi dual model enabled |

## Not Implemented

| Doc | Status | Ghi chú |
|-----|--------|---------|
| [`active-learning-pipeline.html`](active-learning-pipeline.html) | ❌ | Cần research ROI trước khi làm |
| [`asr-models-custom-vocab.html`](asr-models-custom-vocab.html) | ❌ | Deepgram/Google/Azure custom vocab chưa tích hợp |
| [`audio-preprocessing-custom-vocab.html`](audio-preprocessing-custom-vocab.html) | ❌ | Enhancement có, custom vocab chưa |
| [`openasr-custom-vocab.html`](openasr-custom-vocab.html) | ❌ | sherpa-onnx hotwords chưa wire |

## Reference

| Doc | Status | Ghi chú |
|-----|--------|---------|
| [`asr-landscape-2026.html`](asr-landscape-2026.html) | 📖 | Tổng quan model ASR 2026, cập nhật định kỳ |
| [`deep-research-june-2026.html`](deep-research-june-2026.html) | 📖 | Deep research 4 chủ đề tổng hợp |
| [`ui-ux-patterns.html`](ui-ux-patterns.html) | 📖 | UI patterns từ Otter.ai, Granola, etc. |
| [`asr-benchmarking.html`](asr-benchmarking.html) | ⚠️ | Scripts có, dataset `my_dataset/` missing |

---

> File này là index cho `docs/research/`. Cập nhật khi có research mới hoặc feature status thay đổi.
