# 04 — Runtime và triển khai trên 192.168.200.35 (re-audit 2026-10-28)

| Trường | Giá trị |
|---|---|
| Survey timestamp (UTC) | 2026-10-28T10:30Z – 10:45Z (`date -u` = 10:37:47Z lúc lấy snapshot GPU) |
| Current Git HEAD | `ffefd644511b8235ba4499d81f8ea54783eacc00`; runtime = working tree chưa commit |
| Previous baseline SHA | `5b2574b4921f2c5c82e8f5ffc969c38774799213` |
| Runtime version | Xem bảng §1 (image ID); `app_version=dev` |
| Evidence classification | RUNTIME-CONFIRMED (`docker ps/inspect/logs`, `ss`, `nvidia-smi`, GET `/health`); chỉ dùng GET, timeout 5 s |
| Limitations | Không đọc giá trị env bí mật (chỉ tên biến và giá trị kỹ thuật an toàn). Log container chỉ có từ lần khởi động cuối (05–06/10). Không kiểm tra từ máy khác trong LAN. Không restart hay deploy. |

---

## 1. Container và image

| Container | Image (tag / ID) | Tạo | Khởi động | Trạng thái |
|---|---|---|---|---|
| `enotebook-https` | `nginx:1.27-alpine` / `sha256:6769dc3a703c…` | 2026-10-01T03:52Z | 2026-10-05T16:15Z | Up, healthy |
| `enotebook-backend` | `enotebook-backend:v3.0.0` / `sha256:01b5374f1813…` | 2026-10-06T01:52Z | 2026-10-06T01:52Z | Up, healthy |
| `cohere-asr-v2` | `cohere-asr:v2.0.0` / `sha256:b6ed7224e249…` | 2026-10-04T06:32Z | 2026-10-05T16:15Z | Up, healthy |
| `enotebook-translation` | `enotebook-translation:v1.0.0` / `sha256:580f3431c9f9…` | 2026-10-04T05:42Z | 2026-10-05T16:15Z | Up, healthy |
| `enotebook-chroma` | `chromadb/chroma:1.4.0` / `sha256:0c13506d744f…` | 2026-09-28T10:23Z | 2026-10-05T16:15Z | Up, healthy |
| `enotebook-llm` | `vllm/vllm-openai` | — | — | **Exited (0)** 2026-10-05T09:16Z (log cho thấy shutdown có chủ đích) |
| `chatbot-vllm` (ngoài dự án) | `vllm/vllm-openai:v0.30.0` | — | — | Up; cổng `127.0.0.1:8434`; dùng chung GPU |

Ghi chú:
- Tag image **giữ nguyên** (`v3.0.0`, `v2.0.0`) dù nội dung đã thay đổi, nên tag không phải định danh tin cậy. Phải dùng image ID.
- Healthcheck mới trong compose đang hoạt động (các container ở trạng thái "healthy").

## 2. Health (GET, RUNTIME-CONFIRMED)

| Endpoint | Kết quả |
|---|---|
| `https://127.0.0.1:8443/health` | `{"message":"Go backend running","schema_version":"w12_folders_shares_v1","status":"ok","version":"dev"}` |
| `http://127.0.0.1:2001/health` | `{"status":"ok","model":"CohereLabs/cohere-transcribe-03-2026"}`. Giá trị hard-code, không phản ánh engine hay task store. |
| `http://127.0.0.1:2001/metrics` | `{"status":"ok","active_sessions":0,"memory_mb":2650.6,…}` (JSON psutil, không phải Prometheus) |
| `http://127.0.0.1:2002/health` | `{"backend":"onnx-int8","device":"cpu","ready":true,…}`. **Sai lệch:** log ghi `ONNX int8 load failed (module 'torch' has no attribute 'int4'). Falling back to torch.` (2026-10-04 05:43Z và 2026-10-05 16:16Z) |

## 3. Cổng đang lắng nghe (`ss -ltn`)

| Cổng | Bind | Dịch vụ | Đánh giá |
|---|---|---|---|
| 8443 | 0.0.0.0, [::] | nginx TLS | Đúng thiết kế |
| 8080 | 0.0.0.0, [::] | Go backend (HTTP, không TLS) | **Vẫn public**. Các script thực nghiệm đi trực tiếp vào cổng này, bỏ qua nginx. |
| 2001 | 0.0.0.0, [::] | ASR (WS `/asr`, `/feature-flags/*/toggle` không cần xác thực, trang demo legacy `/`) | **Vẫn public** |
| 2002 | 0.0.0.0, [::] | Translation | **Vẫn public** |
| 8000 | 0.0.0.0 | Process không thuộc compose E-Notebook (Chroma không publish) | Không thuộc phạm vi; chủ sở hữu NOT VERIFIED |

## 4. GPU (`nvidia-smi`, 2026-10-28T10:37Z)

- RTX 4090: 18.804 / 24.564 MiB đã dùng, utilization 0%.
- Process: 12.378 MiB (chatbot-vllm), 1.638 MiB, 4.768 MiB (ASR; trùng con số với lượt 1).
- Hệ quả:
  - Khoảng 5,7 GiB còn trống, giới hạn khả năng chạy thêm `enotebook-llm` (Qwen 9B AWQ) cùng lúc.
  - Mọi phép đo năng lực hay độ trễ phải ghi rõ GPU đang dùng chung.

## 5. Cấu hình compose (working tree, chỉ trường an toàn)

| Service | Biến/thiết lập mới | Có tác dụng? |
|---|---|---|
| ASR | `ENOTEBOOK_ASR_ENGINE=cohere`, `ENOTEBOOK_LA=0`, `ENOTEBOOK_RT_TRACE=0`, `SHERPA_MODEL_DIR`, `ASR_TASK_DB=/app/transcripts/tasks.sqlite`, mount `/models/nemotron` | Có (đọc qua `os.environ`) |
| ASR | `MAX_SESSIONS=50`, `VAD_THRESHOLD=0.25`, `MIN_CHUNK_SIZE=2.0`, `USE_DIARIZATION`, `MODEL_NAME`, `LANGUAGE` | **Không**: argparse không bind (`cohere_server.py:127-139`, `Dockerfile:64` chỉ truyền host/port) |
| Backend | `ENOTE_SECRET_KEY_FILE` (file secret mount ro), `AI_BASE_URL=http://enotebook-llm:8000/v1`, `AI_MODEL=enotebook-local`, `ALLOWED_ORIGINS=*` | Secret: có (key DB đã mã hoá). AI env chỉ seed provider. CORS `*`. |
| Backend | `ENOTEBOOK_APP_VERSION` | Không đặt, nên version là `dev` |
| Nginx | Log format `$uri` (không ghi query/token); `limit_req` login 120 r/m, api 1200 r/m, trả 429; WS timeout 3600 s | Có (file bind-mount, mtime 2026-09-28) |

## 6. AI / LLM runtime (DB read-only)

| Provider id | Host | Model | Enabled | Default | Key |
|---|---|---|---|---|---|
| 3 | `enotebook-llm` | `enotebook-local` | 1 | 0 | mã hoá `enc:v1:` |
| 4 | `enotebook-llm` | `enotebook-local` | 1 | **1** | mã hoá |
| 13 | `*.abc-tunnel.us` (endpoint ngoài qua tunnel) | `1` | 1 | **1** | mã hoá |

Giải thích:
- AI router dùng policy `hybrid` mặc định (`ai_router.go:64-71`) và coi `enotebook-llm` là endpoint **cloud**, vì tên này không nằm trong danh sách local (`:138-155`).
- Với user có provider 4: `enotebook-llm` đã exited nên DNS lỗi, router fallback sang provider khác cùng user nếu có, không thì trả `ErrAllAIEndpointsFailed`. Mức: INFERRED từ code, chưa gọi thử.
- Với user có provider 13: tóm tắt đi ra **endpoint bên ngoài**. Đây là vấn đề chủ quyền dữ liệu cần nêu trong luận văn.

## 7. Log và mức sử dụng

| Nguồn | Quan sát |
|---|---|
| ASR (từ 2026-10-05T16:15Z) | 0 dòng `websocket` / `/asr` / `transcribe_file`; không có dòng `nemotron`/`sherpa` |
| Nginx (từ 2026-10-06) | 0 request `ws/transcribe`. Log nginx của container hiện tại có 11 lỗi 502 và 1 lỗi 500 (đếm ở đầu đợt khảo sát này); nguyên nhân chưa điều tra. |
| Backend | Dòng "panic" duy nhất là bộ đếm `panic 0` của hàng đợi nền: **không có panic thật** |
| Translation | onnx-int8 lỗi, fallback torch ở mỗi lần boot |
| DB | Hoạt động cuối có dữ liệu là 05/10; 92/96 meeting tháng 10 là meeting thử nghiệm đã xoá mềm |

**Kết luận vận hành:** hệ thống *đang chạy và healthy* nhưng *không có người dùng thực* trong khoảng 3 tuần trước khảo sát. Các tính năng mới chủ yếu được chạy qua script thực nghiệm đầu tháng 10.

## 8. Rủi ro triển khai (không tự sửa)

1. Source chưa commit, version `dev`, tag image không đổi: không tái lập được bản triển khai từ Git.
2. Cổng 8080, 2001, 2002 public; `ALLOWED_ORIGINS=*`; endpoint toggle feature-flag của ASR không cần xác thực.
3. JWT nằm trong URL WS: `stt_client.go:36` log URL kèm token (log nginx đã che bằng `$uri`).
4. `/api/system/version` thiếu kiểm tra admin; user quyền xem có thể ghi đè summary (`GET …/summary?refresh=1`).
5. LLM local đã dừng nhưng vẫn là provider mặc định của một user. Provider còn lại là endpoint ngoài.
6. DB 1,17 GB do `transcript_revisions`, cộng thêm một bản sao 1,17 GB nằm trong volume dữ liệu.
7. GPU dùng chung với chatbot-vllm.
