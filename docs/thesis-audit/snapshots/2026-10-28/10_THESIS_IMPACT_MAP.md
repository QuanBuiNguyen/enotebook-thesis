# 10 — Bản đồ tác động lên luận văn (re-audit 2026-10-28)

| Trường | Giá trị |
|---|---|
| Survey timestamp (UTC) | 2026-10-28T10:30Z – 10:45Z |
| Current Git HEAD | `ffefd644511b8235ba4499d81f8ea54783eacc00`; runtime = working tree chưa commit |
| Previous baseline SHA | `5b2574b4921f2c5c82e8f5ffc969c38774799213` |
| Runtime version | backend `sha256:01b5374f1813…` (`dev`, `w12_folders_shares_v1`); ASR `sha256:b6ed7224e249…` |
| Evidence classification | Mỗi dòng dẫn chiếu `02`–`09`; mức benchmark theo `06` |
| Limitations | Audit không đọc bản thảo luận văn hiện tại. Cột "Claim" là các claim điển hình rút từ tài liệu dự án và audit tháng 9. Không gán quyền tác giả dựa trên git log. |

Đề tài: *Xây dựng giải pháp chuyển đổi voice-to-text phục vụ chuyển đổi số*. Bố cục theo GVHD gồm 5 chương.

---

## Chương 1 — Đặt vấn đề, tình hình nghiên cứu

| Claim | New finding | Evidence | Update required? |
|---|---|---|---|
| Nhu cầu chuyển cuộc họp thành văn bản và tóm tắt | Hệ thống có thêm AI summary kèm kiểm chứng trích dẫn, action items, tìm kiếm FTS | `03`, `05` | **Có**: bổ sung mục tiêu "biên bản có trích dẫn kiểm chứng được" |
| Tình hình nghiên cứu ASR streaming | Đã thử nghiệm Nemotron streaming (RNN-T, sherpa-onnx) và LocalAgreement-2 | `06` E10/E11 | **Có**: bổ sung tổng quan streaming RNN-T và LocalAgreement |
| Yêu cầu xử lý nội bộ / chủ quyền dữ liệu | Có LLM local nhưng đang dừng; có provider bên ngoài | `04 §6` | **Có**: trình bày như mục tiêu, kèm hiện trạng thực tế |

## Chương 2 — Cơ sở lý thuyết, giải thuật

| Claim | New finding | Evidence | Update required? |
|---|---|---|---|
| Dual-model Cohere + Gipformer cho realtime | Realtime đơn mô hình; dual chỉ có ở đường file và đang tắt trong mọi config | `02 §1` stage 8 | **Có**: chuyển dual sang "phương án đã khảo sát, không dùng" |
| VAD Silero / TEN | Silero là duy nhất; thuật toán tính xác suất đã đổi | `vad_utils.py:201-230` | **Có**: bỏ TEN khỏi pipeline, có thể nêu là phương án |
| Chunking theo thời gian | Cắt theo im lặng an toàn có trần độ dài; ràng buộc cấu hình | `chunk_builder.py:56-84, 418-550` | **Có**: mô tả giải thuật mới |
| Dedup n-gram và TokenCommitter | Không đổi | `token_committer.py:96-149` | Không |
| LocalAgreement-2 | Đã cài đặt, có kết quả A/B (kém hơn ở cấu hình đã thử) | E11 | Tuỳ chọn: lý thuyết và kết quả âm tính |
| Diarization pyannote + ECAPA | Chạy nền; ECAPA 192-d; lệch chiều Chroma | `02` stage 11–12 | **Có**: cập nhật cơ chế bất đồng bộ |
| Hậu xử lý tiếng Việt | Tourmii theo cửa sổ; phrase list ngưỡng mới | `text_postprocess.py` | **Có** |
| No-speech gate | Mới (đường file) | E13 | **Có**: cơ sở chống ảo giác của mô hình seq2seq |
| Map-reduce summary, kiểm chứng trích dẫn | Mới | `ai_summary_mapreduce.go`, `citation_verify.go` | **Có** (nếu luận văn bao gồm phần AI) |

## Chương 3 — Phân tích, thiết kế, xây dựng, triển khai

| Claim | New finding | Evidence | Update required? |
|---|---|---|---|
| Sơ đồ kiến trúc tháng 9 | Thêm LLM local (dừng), task store, Nemotron (tuỳ chọn), metrics JSON | `01 §2` | **Có**: thay sơ đồ |
| Sequence realtime | Thêm diarization nền, flush kèm revision, nâng cấp sau phiên | `02 §2` | **Có** |
| ERD | Thêm 6 bảng và nhiều cột | `03 §2` | **Có** |
| API | Khoảng 40 route mới (trash, folders, revisions, speakers, metrics, version) | `03 §1` | **Có**: phụ lục API |
| Bảo mật | Mã hoá key, rate limit, session_version, bootstrap admin; còn tồn tại cổng public, CORS `*`, JWT trong log | `04 §8`, `09` | **Có**: vừa nêu đã làm, vừa nêu hạn chế |
| Triển khai Docker Compose, RTX 4090 | Image cùng tag nhưng nội dung khác; version `dev`; GPU dùng chung | `04` | **Có**: dùng image ID; nêu tài nguyên dùng chung |
| Phiên bản mã nguồn | Production = working tree chưa commit | `01 §4` | **Có** (sau khi commit hoặc tag, cập nhật lại SHA) |
| Năng lực 50–80 phiên | 12 phiên (code) | `02` stage 3 | **Có**: sửa thành 12, chưa đo thực tế |

## Chương 4 — Kết quả, kiểm thử, đối chiếu audio–văn bản, độ chính xác, hạn chế

| Claim | New finding | Evidence | Update required? |
|---|---|---|---|
| P95 380 ms, lỗi 0,43%, RTF 0,04x | Mức D, không có raw | `06` E15 | **Có**: xoá |
| WER đường file | FLEURS 9,75% (CER 5,60%); luồng sản phẩm 7,89%; VietMed 18,68% | E1, E5, E6 | **Có**: thêm bảng mức B kèm hạn chế |
| WER realtime | 25–33% (ref nội bộ); khoảng 50% (câu FLEURS ngắn); nâng cấp còn 8–12% | E7–E9 | **Có**: điểm mạnh của thiết kế 2 pha cần trình bày trung thực |
| Ablation | VAD threshold, min_chunk, enhancement, Tourmii | E2–E4 | **Có** |
| So sánh engine | Nemotron 17,29% so với Cohere 29,40% (1 lần chạy) | E10 | Tuỳ chọn: ghi là kết quả sơ bộ |
| Người nói | 89,3% từ gán đúng (AMI ES2002b) | E12 | **Có**: ghi rõ chỉ 1 cuộc họp, không phải DER |
| Ảo giác ở đoạn không lời | File: đã khắc phục; realtime còn 27 từ/phút trên nhạc | E13 | **Có**: vào phần hạn chế |
| Latency, năng lực đồng thời | Chưa đo | `06 §5` | **Có**: ghi NOT READY hoặc đo bổ sung |
| Đối chiếu audio–văn bản | Có `refs30`, FLEURS, VietMed, AMI; thiếu manifest cho ref nội bộ | `06` | **Có**: nêu nguồn dữ liệu và giấy phép |
| Vận hành thực tế | 0 phiên người dùng kể từ 06/10; dữ liệu tháng 10 chủ yếu là thử nghiệm | `04 §7`, `03 §3` | **Có**: không dùng làm bằng chứng "đang được sử dụng rộng rãi" |

## Chương 5 — Kết luận, hướng phát triển

| Claim | New finding | Evidence | Update required? |
|---|---|---|---|
| Hướng phát triển: dual realtime | Hướng nghiên cứu đã chuyển sang Nemotron và LocalAgreement | E10, E11 | **Có** |
| Monitoring Grafana | Vẫn chỉ là design; có metrics JSON | `05` | **Có**: đưa vào hướng phát triển |
| Mở rộng năng lực | Bind env, đo đồng thời | `08` | **Có** |
| Chống ảo giác realtime, resume WS, revision theo diff, LLM local ổn định | Mới phát hiện | `08 P3` | **Có** |

## Tóm tắt mức sẵn sàng

| Hạng mục | Mức |
|---|---|
| Architecture | **READY** (dùng `01`/`02`/`03` của snapshot này) |
| Pipeline | **PARTIAL** (code đã trace đầy đủ; bản hiện tại chưa có phiên runtime sau deploy) |
| Deployment | **PARTIAL** (runtime đã xác minh; source chưa commit, version `dev`, rủi ro bảo mật) |
| Experimental Evidence | **PARTIAL** (mức B cho WER/CER/ablation/speaker; NOT READY cho latency, năng lực, DER) |
