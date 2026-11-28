# 06 — Bằng chứng kiểm thử và benchmark (re-audit 2026-10-28)

| Trường | Giá trị |
|---|---|
| Survey timestamp (UTC) | 2026-10-28T10:30Z – 10:45Z |
| Current Git HEAD | `ffefd644511b8235ba4499d81f8ea54783eacc00`; runtime = working tree chưa commit |
| Previous baseline SHA | `5b2574b4921f2c5c82e8f5ffc969c38774799213` |
| Runtime version | ASR `sha256:b6ed7224e249…` (build **2026-10-04T06:32Z**). **Phần lớn số liệu dưới đây được đo trên các bản build trước đó** (01–04/10, trước 06:32Z ngày 04/10). |
| Evidence classification | **A** = raw output + script + SHA/image + cấu hình đầy đủ, tái lập được; **B** = raw output + script, thiếu SHA/image hoặc manifest; **C** = chỉ có trong tài liệu hay log tóm tắt, không có raw; **D** = khẳng định không có nguồn hoặc mâu thuẫn với bằng chứng |
| Limitations | **Không chạy** test, benchmark hay suy luận GPU nào trong đợt này. Các số liệu được đọc lại từ file có sẵn. File trong `/tmp` dễ mất (volatile). Không có số nào ở mức A. Một số tập ref nội bộ chưa rõ giấy phép. |

---

## 1. Kiểm thử tự động (chỉ kiểm kê, không chạy)

| Loại | Số lượng | Ghi chú |
|---|---|---|
| Python `tests/*.py` | 52 file. 11 file mới untracked: `test_chunk_builder_no_audio_loss`, `test_chunk_config_invariants`, `test_file_no_speech_api`, `test_nemotron_transcriber`, `test_phrase_list_scale`, `test_postprocess_windowing`, `test_realtime_trace`, `test_speaker_memory_dim`, `test_transcribe_file_structure`, `test_vad_no_speech_gate`, `test_vad_prob_max`. `test_task_store.py` đã commit (`ffefd64`). | Không có `.pytest_cache` hay junit, nên **không có bằng chứng kết quả chạy**. Tài liệu `ban-va-3…` ghi "3/3 ĐẠT" cho `test_realtime_trace` (mức C). |
| UI tests | `tests/ui/recording_state.test.cjs`, `tests/ui/test_workspace.py` | Không có output |
| Go `*_test.go` | 80 file; 59 file là mới hoặc đã sửa (untracked/modified) | Không có output |
| Go benchmark harness | `backend/cmd/benchmark`, `internal/benchmark` (WER/CER/DER/summary/latency) | Corpus `scripts/bench/*.json` **không tồn tại**, không có output: `NOT-FOUND` |

## 2. Thước đo được dùng trong các script thực nghiệm

- **WER:** `tests/test_metrics.py::calculate_wer` cùng `normalize_text`. Đây là "thước dự án", dùng chung cho `scripts/fleurs_cham.py:27` và `scripts/rt_wer_eval.py:52`.
- **CER:** giữ dấu, tính trên văn bản đã chuẩn hoá (`fleurs_cham.py:cer:83`).
- **Lỗi dấu:** cùng chữ khi bỏ dấu nhưng khác dấu (`khong_dau:42`).
- **Số và ngày tháng; tên riêng:** proxy là các từ viết hoa trong ref gốc.
- **"Chi phí ×thời gian thực":** `tổng giây audio / tổng giây xử lý` (`fleurs_cham.py:273`), gọi thẳng `http://127.0.0.1:2001/transcribe_file` theo lô 10 tệp. **RTF = nghịch đảo**: 5,3× tương đương RTF ≈ 0,19.
- **Realtime:** `rt_wer_eval.py` phát WAV qua WS `ws://127.0.0.1:8080/api/ws/transcribe` (bỏ qua nginx) theo thời gian thực (`SPEED`), đọc transcript từ DB. Tuỳ chọn retranscribe để đo bản "nâng cấp".
- **Tác động phụ đã xảy ra trên production** (ghi nhận là hạn chế, không phải hành động của đợt khảo sát này): script tạo meeting thử, tạm sửa `phrase_list` của config 10 rồi khôi phục, và tạo bản sao DB trong volume.

## 3. Bảng bằng chứng

| ID | Thí nghiệm | Dữ liệu | Kết quả chính | Raw evidence | Mức |
|---|---|---|---|---|---|
| E1 | ASR đường file, cấu hình 10 | FLEURS vi_vn test, 200 câu, 2.562 s, 6.175 từ | **WER gộp 9,75%** (S 6,91 / D 0,37 / I 2,46); CER 5,60%; lỗi dấu 43; số sai 23/130; tên riêng hụt 91/415; 5,3× thời gian thực. WER trung bình theo câu bị méo (1004,62%) do một câu ảo giác. | `/tmp/fleurs.log` (2026-10-04 08:54 +07), `/tmp/fleurs_out/fleurs_hyp*.json`; script `scripts/fleurs_cham.py` | **B** |
| E2 | Biến thể E1 | như E1 | B enhancement (spectral gating) **9,02%** / CER 5,25% / 4,7×; C không diarization 9,75%; D Tourmii **9,33%** | `/tmp/fleurs_bien.log` | B |
| E3 | Ngưỡng VAD | như E1 | 0,25 → 11,50%; 0,30 → 11,34%; 0,38 + min 2,0 → 10,59% | `/tmp/fleurs_ab.log` | B |
| E4 | min_chunk và khả năng lặp lại | như E1 | 0,6 → 11,69% (2 lần giống hệt); 3,5 → 9,78% (2 lần giống hệt) | `/tmp/fleurs_lap.log` | B (có lặp lại) |
| E5 | Đường sản phẩm "GP" (upload → async → meeting `completed`; suy ra từ định dạng log) | FLEURS 200 | WER trọng số **7,89%**, trung bình 8,17%, độ phủ 101,9% | `/tmp/gp_fleurs200.log` (03/10) | B (script nguồn không xác định: INFERRED) |
| E6 | Như E5 | VietMed 200 mẫu, 4.530 từ (`licensed-eval/vietmed`) | WER trọng số **18,68%**, trung bình 19,07% | `/tmp/gp_vietmed200.log` | B |
| E7 | Realtime FLEURS | 12 câu FLEURS, config 10 | WER trung bình **49,97%** (câu ngắn 7–23 s) | `/tmp/fleurs_rt.log` | B |
| E8 | Realtime và nâng cấp | Ref nội bộ (`refs30`), 5 mẫu (meeting 990–994) | Realtime **33,07%**, sau nâng cấp **12,27%**; tên riêng 61/70 | `/tmp/rt_nhom2.log` | B |
| E9 | Như E8 | 2 mẫu (meeting 308, 309) | 25,70 → 10,64%; 26,05 → 7,94% | `rt_off_summary.json` | B |
| E10 | So sánh engine realtime trên audio dài ghép (mẫu 31) | Ref nội bộ ghép; số từ ref không ghi trong summary (hyp: Nemotron 20.791 từ, Cohere 27.671 từ) | **Nemotron 17,29%** (tên 245/310) và Cohere trượt 29,40% (253/310); concat104 30,03%. Một lần chạy, chưa lặp lại. | `rt_nm-104_summary.json` (2026-10-03T01:11Z), `rt_cohere-truot-104_summary.json`, `rt_concat104_summary.json` | B |
| E11 | LocalAgreement-2 | Ref nội bộ, 3 mẫu | 62,01% (`la`), 26,21% (`la2`), 40,89%/31,31% (`lad-30p`/`lad-45p`) | `rt_la*_summary.json` | B |
| E12 | Gán người nói | AMI ES2002b, 6.993 từ có nhãn tay | **89,3%** từ đúng người nói (quy tắc cũ 82,9%) | `/tmp/do_ami.log` | B (1 cuộc họp) |
| E13 | Ảo giác trên đoạn không có lời | Audio tổng hợp: im lặng, tiếng quạt, nhạc | Trước vá, đường file: 116 / 64 / 61 từ/phút; realtime: 0 / 0 / 27 từ/phút. Pilot sau vá (04/10 12:53): im lặng và nhạc không có span VAD, hyp rỗng | `/tmp/nhom4.log`, `/tmp/pilot_gateoff/nhom4_nhac_ket_qua.json` | B |
| E14 | Sample rate và kênh | 1 câu | 8k/16k, mono/stereo cho kết quả giống hệt | `/tmp/nhom4.log` | B (mẫu rất nhỏ) |
| E15 | Headline cũ: P95 380 ms, P50 200 ms, lỗi 0,43%, RTF 0,04x, 394 MB/phiên, 50–80 phiên/GPU | — | Không tìm thấy raw. RTF đo được ở E1 ≈ 0,19. Năng lực bị giới hạn ở 12 phiên. | README/tài liệu cũ | **D** |
| E16 | Trace theo tầng realtime | 3 phiên FLEURS | Dedup bỏ đúng 3 từ chồng lấn (ví dụ) | `docs/ban-va-3-ghi-vet-tang-realtime-2026-10-04.md` | C |

**Chưa có:**
- Latency realtime P50/P95/P99 theo định nghĩa thống nhất. `lat_events.json` có sự kiện nhưng chưa có phân tích tổng hợp: NOT READY.
- Đo năng lực đồng thời (1..12 phiên).
- DER trên tập có nhãn.
- Đánh giá chất lượng summary.
- WER có gắn SHA/image.

## 4. Diễn giải an toàn cho luận văn

- **Được phép (mức B, kèm hạn chế):**
  - "Trên FLEURS vi_vn (200 câu đọc), đường xử lý file đạt WER khoảng 9,75% (khoảng 7,9% qua luồng sản phẩm đầy đủ) và CER khoảng 5,6% với RTF ≈ 0,19 trên RTX 4090 dùng chung."
  - "Bản realtime có WER cao hơn đáng kể (25–33% trên ref nội bộ, khoảng 50% trên câu FLEURS ngắn); bước nâng cấp sau phiên đưa về 8–12%."
- **Bắt buộc ghi kèm:**
  - Không có SHA hay image ID gắn với từng lần chạy, và code đã thay đổi sau các lần đo.
  - FLEURS là giọng đọc, không phải hội thoại họp.
  - Ref nội bộ chưa có manifest hay giấy phép.
  - Mẫu realtime nhỏ (2–12 mẫu).
- **Không được dùng:** E15 (mức D) và bất kỳ số latency nào.

## 5. Phương án đo đề xuất (không thực hiện trong đợt này)

| Chỉ số | Phương pháp | Dữ liệu cần | Trạng thái |
|---|---|---|---|
| WER/CER, S/D/I | `tests/test_metrics.py` + `fleurs_cham.py`, công bố bộ chuẩn hoá | FLEURS vi (CC-BY), VietMed (theo giấy phép), tập họp nội bộ có đồng ý | FLEURS: READY. Họp nội bộ: **NOT READY** (chưa có ground truth đã duyệt) |
| Tên riêng, số, dấu câu | Proxy từ viết hoa (hiện có). Đề xuất danh sách thực thể có nhãn; F1 dấu câu trên văn bản chưa chuẩn hoá. | Ref có dấu câu gốc | PARTIAL |
| Latency realtime | `t_emit − t_audio_end` của từng từ, lấy từ `realtime_trace` (`ENOTEBOOK_RT_TRACE=1`) cộng mốc gửi; P50/P95/P99 | Phát lại WAV ở 1× | NOT READY (cần bật trace trên môi trường thử, không phải production) |
| RTF | Tổng xử lý / tổng audio, tách theo engine; ghi GPU dùng chung | E1 | PARTIAL |
| Năng lực đồng thời | 1, 2, 4, 8, 12 phiên phát lại; đo VRAM, latency, lỗi `SESSION_LIMIT` | Môi trường staging | NOT READY (cấm load test production) |
| Diarization | DER (`internal/benchmark/harness/der.go`) trên AMI/VoxConverse | `licensed-eval/ami`, `voxconverse-test.parquet` | PARTIAL (có dữ liệu, chưa có output DER) |
| Tái lập | Mỗi lần chạy ghi `git rev-parse HEAD` + `git diff` hash + image ID + config JSON | — | Bắt buộc trước khi đưa số vào luận văn |
