# 08 — Khoảng trống và hành động tiếp theo (re-audit 2026-10-28)

| Trường | Giá trị |
|---|---|
| Survey timestamp (UTC) | 2026-10-28T10:30Z – 10:45Z |
| Current Git HEAD | `ffefd644511b8235ba4499d81f8ea54783eacc00`; runtime = working tree chưa commit |
| Previous baseline SHA | `5b2574b4921f2c5c82e8f5ffc969c38774799213` |
| Runtime version | backend `dev` / `w12_folders_shares_v1`; ASR `sha256:b6ed7224e249…` |
| Evidence classification | Mỗi mục tham chiếu bằng chứng trong `02`–`06` |
| Limitations | Đây là đề xuất; đợt khảo sát **không** thực hiện bất kỳ sửa đổi nào. Độ phức tạp: S nhỏ / M vừa / L lớn. |

---

## Trạng thái các mục P0–P3 của tháng 9

| ID cũ | Nội dung | Trạng thái 28/10 |
|---|---|---|
| P0-1 | Wording realtime đơn mô hình | Vẫn cần (code không đổi) |
| P0-2 | Phân biệt load/use Gipformer | Vẫn cần; bổ sung Nemotron (FILE có, không LOADED) |
| P0-3 | GPU 4090 vs 3060 | Vẫn cần |
| P0-4 | Đánh dấu headline cũ là D | Vẫn cần; nay có số B thay thế (`06`) |
| P0-5 | max_sessions 12 | UNCHANGED |
| P0-6 | Translation fallback torch | UNCHANGED |
| P0-7 | Đúng repo/HEAD | **CHANGED**: phải trích dẫn working tree cùng image ID, không chỉ HEAD |
| P1-1 | Dataset cố định | PARTIAL: có FLEURS, VietMed, AMI, VoxConverse trong `licensed-eval`; ref nội bộ chưa có manifest |
| P1-2 | Chạy benchmark WER | PARTIAL: có E1–E12 mức B |
| P1-3 | Latency P50/P95 | Chưa làm |
| P1-4 | Đo bộ nhớ và năng lực | Chưa làm |
| P1-5 | Ablation | PARTIAL: VAD threshold, min_chunk, enhancement, Tourmii, LA, engine |
| P1-6 | Dual so với Cohere | Chưa làm |
| P1-7 | DER | PARTIAL: có 89,3% gán từ trên 1 cuộc họp AMI, chưa có DER |
| P3-1 | Bind env vào argparse | Chưa làm |
| P3-2 | Sửa onnx hoặc sửa health | Chưa làm |
| P3-3 | Feature flags | Chưa làm |
| P3-4 | Prometheus | Chưa làm (backend có metrics JSON) |
| P3-5 | Đóng cổng 8080/2001/2002 | Chưa làm |
| P3-6 | Dual realtime | Chưa làm; hướng nghiên cứu chuyển sang Nemotron và LocalAgreement |
| P3-7 | TEN VAD | Chưa làm |

## P0 — trước khi viết luận văn

| ID | Mô tả | Lý do | Ước lượng | Tiêu chí chấp nhận |
|---|---|---|---|---|
| N-P0-1 | Commit (hoặc tag/snapshot) working tree đang chạy; đặt `ENOTEBOOK_APP_VERSION` | Luận văn phải trỏ được đến đúng phiên bản | S | `git rev-parse` + image ID trùng với `/health.version` |
| N-P0-2 | Sao lưu artifact thực nghiệm trong `/tmp` và gắn metadata (image, ngày, config) | Tránh mất bằng chứng mức B | S | Thư mục evidence có checksum |
| N-P0-3 | Cập nhật Ch3: pipeline realtime và file theo `02`; ERD theo `03` | Tài liệu tháng 9 đã lỗi thời | M | Sơ đồ khớp file:line |
| N-P0-4 | Ghi rõ trạng thái AI: LLM local dừng; provider ngoài | Tính trung thực về chủ quyền dữ liệu | S | Ch3/Ch4 có đoạn mô tả |
| N-P0-5 | Thay headline D bằng số B kèm hạn chế | Tính đúng đắn | S | Không còn số D trong luận văn |

## P1 — thực nghiệm (thực hiện trên môi trường thử, không phải production)

| ID | Mô tả | Ước lượng | Tiêu chí chấp nhận |
|---|---|---|---|
| N-P1-1 | Chạy lại E1, E5, E8 trên **đúng** image hiện tại, ghi SHA và image | M | Đạt mức A cho ít nhất FLEURS |
| N-P1-2 | Latency realtime P50/P95/P99 qua `realtime_trace` | M | Bảng latency kèm định nghĩa |
| N-P1-3 | Năng lực 1..12 phiên đồng thời | M | VRAM, latency, lỗi theo số phiên |
| N-P1-4 | DER trên AMI/VoxConverse bằng harness có sẵn | M | DER kèm collar công bố |
| N-P1-5 | Nemotron và Cohere realtime trên ≥10 mẫu và ≥2 tập | M | Bảng WER, tên riêng, latency |
| N-P1-6 | Ground truth họp nội bộ (có đồng ý, ẩn danh) | L | Manifest kèm giấy phép |

## P2 — vận hành và bảo mật (nêu trong mục hạn chế; không tự sửa)

| ID | Mô tả | Bằng chứng |
|---|---|---|
| N-P2-1 | `transcript_revisions` snapshot mỗi lần flush (khoảng 912 MB) | `meeting_service.go:747-814`; DB |
| N-P2-2 | Client không gửi `seq`/`start_ms`, nên kiểm tra gói không có tác dụng | `app.js:1371-1372, 1731` |
| N-P2-3 | JWT trong log STT client | `stt_client.go:36` |
| N-P2-4 | `/api/system/version` thiếu `requireAdmin` | `main.go:322` |
| N-P2-5 | User quyền xem ghi đè summary qua GET refresh | `meeting_handler.go:3956-3998` |
| N-P2-6 | Backfill speaker đọc transcript mọi org | `speaker_memory_service.go:~333` |
| N-P2-7 | `enotebook-llm` bị coi là cloud trong router | `ai_router.go:138-155` |
| N-P2-8 | Nhãn speaker `null`: consumer phía Go/UI chưa được xác minh | `cohere_server.py:2244` |
| N-P2-9 | Lệch chiều Chroma 192/256 làm truy vấn realtime trả rỗng | `speaker_memory.py:264-295` |
| N-P2-10 | Cổng 8080/2001/2002 public; CORS `*`; toggle feature-flag không cần xác thực | `ss`; compose |
| N-P2-11 | Bản sao DB 1,17 GB và các `.bak` nằm trong volume dữ liệu | `ls` volume |

## P3 — hướng phát triển (Ch5)

1. Nemotron streaming làm engine realtime mặc định (sau N-P1-5), kèm cơ chế chọn engine từ UI/Go.
2. No-speech gate cho realtime (E13: 27 từ/phút trên nhạc).
3. Resume phiên WS (seq, đệm phía client, seed context).
4. Prometheus exporter; bind env; health báo đúng backend.
5. Revision theo diff thay cho snapshot toàn văn.
6. LLM local chạy ổn định cùng policy `local_only` (thêm `enotebook-llm` vào danh sách local).
