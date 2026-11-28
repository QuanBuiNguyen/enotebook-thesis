# Học từ Modulate Velma-2 Emotion — Áp dụng cho E-Notebook

**Ngày:** 2026-08-28  
**Nguồn:** https://docs.modulate.ai/get-started/emotion  
**Mục tiêu:** Học pattern enrichment cảm xúc acoustic (không phải sentiment text) để làm `secretary_insight` sâu hơn, on-prem.  
**Trạng thái:** Tài liệu tham khảo — không gọi API ngoài production (BTL86 on-prem).

---

## 1. Modulate làm gì?

- **Acoustic, không phải text:** Phân loại *cách nói* (delivery), 2 bản ghi cùng text khác giọng → label khác. Không trả transcript/diarization.
- **2 cấp kết quả (1 call sync batch):**
  ```json
  {
    "emotion": "Happy",
    "time_series": [
      { "start_ms": 0, "duration_ms": 15000, "emotion": "Happy" },
      { "start_ms": 15000, "duration_ms": 15000, "emotion": "Neutral" }
    ]
  }
  ```
  `time_series` là các window 15s liên tiếp, bỏ remainder. File <15s → `time_series=[]` nhưng `emotion` luôn có.
- **Option:** `use_ensemble=true` chậm hơn, kỹ hơn; `training_permitted=false` để không dùng audio train lại.
- **26 label:** `Neutral, Calm, Happy, Amused, Excited, Proud, Affectionate, Interested, Hopeful, Frustrated, Angry, Contemptuous, Concerned, Afraid, Sad, Ashamed, Bored, Tired, Surprised, Anxious, Stressed, Disgusted, Disappointed, Confused, Relieved, Confident`
- **Kèm transcript:** `Multilingual Transcription?emotion_signal=true` gắn `emotion` vào mỗi utterance luôn — đỡ gọi 2 lần.

---

## 2. Học gì cho E-Note (ưu tiên chính xác, đã OK delay 800-1100ms)?

**Pattern time_series 15s:** Giống `StreamingDiarization` window 6-8s hiện tại. Học cách trả `emotion` như `speaker_id` trong `phrases`: mỗi utterance của bạn có thể thêm `emotion: Frustrated` mà không tăng first-token latency (batch sau).

**Label set cho secretary insight:** Thay vì chỉ `no_action_items / repetition`, dùng `Frustrated / Confused / Excited` để gợi ý thực: *“07:32 — Người nói 2 có dấu hiệu Frustrated, cần chốt quyết định”* — đúng pain bạn thấy *“Cuộc họp đã nhiều lượt nhưng chưa chốt”*.

**Trade-off `use_ensemble` ~ `PostRefinement` của Azure:** Modulate và Azure đều 2 pass (nhanh cho partial, kỹ cho final). Bạn vừa làm `post-refinement 15s` cho transcript — có thể làm tương tự cho emotion: chạy local model nhẹ (`wav2vec2-emotion` hoặc tương tự) mỗi 15s, chỉ patch insight, không block realtime.

---

## 3. Có nên tích hợp Modulate API luôn?

**Không cho production BTL86:** Gửi audio họp ra `platform.modulate.ai` vi phạm on-prem, lại tốn key, 100MB limit. Học pattern rồi tự host sau nếu cần. Nếu muốn thử nhanh: chỉ gọi cho file hậu xử lý (`/transcribe_file` với `training_permitted=false`), không phải realtime.

---

## 4. Roadmap cho E-Note

- **Không làm ngay:** Giữ `secretary_insight` text hiện tại, ghi pattern để sau tự host local emotion model (khi có nhu cầu phân tích cảm xúc họp).
- **Nếu làm:** Thêm enrich `emotion` vào `cohere_asr/transcription_engine.py` sau diarization, chạy mỗi `refinement_interval_s 15s` như post-refinement đã có, log `emotion` vào `MeetingAISummary`.

---

*Classification: Reference — học pattern, chưa code.*
