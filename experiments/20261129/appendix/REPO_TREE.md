# Cây thư mục kho `enotebook-thesis` (hai cấp, tại commit cuối gắn tag `thesis-20261130-r2`)

Số trong ngoặc là số tệp được theo dõi trong git. Mô tả viết theo nội dung tệp tôi đã đọc trong đợt thực nghiệm. 

| Đường dẫn | Mô tả |
|---|---|
| `backend/` (274) | Dịch vụ backend Go (Fiber): API REST, WebSocket, giao diện web, lưu trữ SQLite |
| `backend/cmd/` | Điểm vào `main.go` (khai báo route, khởi động máy chủ) và công cụ `benchmark` |
| `backend/internal/` | Mã nghiệp vụ (bản sửa D4 ở `handlers/meeting_handler.go`, `detectAudioSignature`): `handlers` (API, WebSocket, template HTML), `services` (cuộc họp, phiên bản, tóm tắt AI, mẫu giọng), `models`, `database`, `config`, `logging`, `stt` (client ASR), `benchmark` |
| `backend/public/` | Tài nguyên giao diện: `index.html`, `static/js/app.js` (ghi âm, WebSocket, trình soạn), `audio_processor_worklet.js` (AudioWorklet lấy mẫu 16 kHz), thư viện bên thứ ba (`vendor`) |
| `cohere_asr/` (22) | Lõi nhận dạng Python: backend mô hình Cohere Transcribe, VAD Silero, ghép/cắt khung (`cohere_backend.py`, `chunk_builder.py`), phiên âm thời gian thực (`realtime_transcriber.py`), phân vai (`diarization.py`), hậu xử lý văn bản, khử nhiễu |
| `server/` (12) | Máy chủ FastAPI của dịch vụ ASR (`cohere_server.py`): `/asr` (WebSocket), `/transcribe_file(_async)`, hàng đợi tác vụ, bộ chuyển phiên thời gian thực, dịch máy |
| `utils/` (2) | Ghi log dùng chung cho dịch vụ ASR |
| `web/` (2) | Trang thử nghiệm phiên âm trực tiếp độc lập (dùng khi phát triển) |
| `experiments/20261129/` | Tài sản thực nghiệm 29–30/11/2026: script đo và chấm, bộ chấm VN-EVAL-2, danh sách mẫu, văn bản hệ thống (`hyp/`), `runs.csv`, các bản tóm tắt `.md`, nhật ký chọn preset, phụ lục (diff, kiểm thử, ảnh bằng chứng). Xem `README.md` trong thư mục |
| `tests/` (58) | Kiểm thử Python (pytest) của lõi ASR và máy chủ, gồm `test_merge_short_chunks_cap.py` (D1) và `test_split_long_chunks_d3.py` (D3); `tests/ui/` kiểm thử giao diện |
| `scripts/` (36) | Script đánh giá WER/CER, benchmark, vận hành; `scripts/airgap/` đóng gói và cài đặt ngoại tuyến |
| `deploy/` (4) | Cấu hình triển khai; `deploy/nginx/enotebook-https.conf` là reverse proxy HTTPS (chuyển tiếp HTTP và WebSocket tới backend) |
| `k8s/` (1) | Manifest Kubernetes tham khảo (`deployment-v2.yaml`) |
| `monitoring/` (1) | Bảng Grafana |
| `docs/` (77) | Tài liệu: `thesis/` (bản Markdown luận văn), `thesis-audit/` (khảo sát hiện trạng), `research/` (ghi chép nghiên cứu), `assets/` |
| Tệp ở gốc | `docker-compose*.yml` (dịch vụ ASR, backend, LLM, Chroma, dịch), `Dockerfile*`, `requirements*.txt`, `README.md`, `DESIGN.md`, `GITHUB_REPORT.md`, `.env.example` (mẫu biến môi trường, không chứa bí mật) |

Lưu ý: kho có tệp `docs/thesis-audit/04_RUNTIME_DEPLOYMENT_<IP>.md` (tên tệp có địa chỉ máy chủ). Học viên đã quyết định giữ tệp này.
