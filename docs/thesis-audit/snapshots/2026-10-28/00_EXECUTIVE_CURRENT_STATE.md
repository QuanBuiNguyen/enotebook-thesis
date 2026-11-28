# 00 — Hiện trạng tổng quan (re-audit 2026-10-28)

| Trường | Giá trị |
|---|---|
| Survey timestamp (UTC) | 2026-10-28T10:30Z – 10:45Z |
| Survey host | `192.168.200.35` (PTPM-V486) — khảo sát on-host, read-only |
| Current Git HEAD | `ffefd644511b8235ba4499d81f8ea54783eacc00` (branch `master`), **không phải** trạng thái đang chạy |
| Runtime source | **Working tree chưa commit** (70 file sửa, 1 file xoá, 130 file untracked) |
| Previous baseline SHA | `5b2574b4921f2c5c82e8f5ffc969c38774799213` (audit 2026-09-13), là ancestor của HEAD |
| Runtime version | backend `enotebook-backend:v3.0.0` (image `sha256:01b5374f1813…`, `app_version=dev`, `schema_version=w12_folders_shares_v1`, start 2026-10-06T01:52Z); ASR `cohere-asr:v2.0.0` (image `sha256:b6ed7224e249…`, build 2026-10-04T06:32Z, start 2026-10-05T16:15Z) |
| Evidence classification | CODE-CONFIRMED / RUNTIME-CONFIRMED / DOCUMENT-ONLY; OBSERVED / INFERRED / NOT VERIFIED; benchmark A/B/C/D (xem `06`) |
| Limitations | Đối chiếu nguồn và image mới gần đúng, chưa byte-for-byte cho backend Go. Không chạy benchmark hay test. Không đọc nội dung cá nhân trong DB. Log container chỉ có từ lần khởi động 05–06/10. |

---

## 1. Kết luận một đoạn

Kể từ baseline 13/09, hệ thống thay đổi lớn: khoảng 12,8 nghìn dòng thêm và 2,0 nghìn dòng xoá trên 100 file (`git diff --ignore-cr-at-eol --shortstat 5b2574b`). Phần lớn thay đổi **chưa được commit**, nhưng **đang chạy production**. Vì vậy Git HEAD `ffefd64` không đại diện cho hệ thống đang vận hành; luận văn phải trích dẫn "working tree tại 2026-10-28" kèm image ID.

Lõi ASR **không đổi bản chất**:
- Realtime vẫn là **Cohere đơn mô hình**; các chiến lược `dual_*` vẫn bị ép về `cohere`.
- Gipformer vẫn được load nhưng không chạy realtime.
- `max_sessions` vẫn là 12.
- TEN VAD vẫn chưa nối.
- NLLB onnx-int8 vẫn fallback về torch.

Thay đổi chính:
- Chunker VAD viết lại, chỉ cắt ở chỗ im lặng an toàn.
- "Cổng không lời" (no-speech gate) trên đường file.
- Diarization realtime chạy trên thread nền.
- Xử lý lệch chiều vector trong Chroma, không còn xoá collection.
- Tourmii xử lý theo cửa sổ.
- Task store SQLite (bản ghi tác vụ async file).
- Engine **Nemotron streaming** (sherpa-onnx) dạng tuỳ chọn, **không bật** ở production.
- Backend bổ sung nhiều tính năng nghiệp vụ: thùng rác, thư mục/chia sẻ, phiên bản transcript, AI router với map-reduce summary và kiểm chứng trích dẫn, mã hoá API key, rate limit, endpoint version/metrics.

## 2. Snapshot runtime (RUNTIME-CONFIRMED, 2026-10-28)

| Container | Image | Trạng thái |
|---|---|---|
| `enotebook-https` | `nginx:1.27-alpine` | Up 3 tuần, healthy |
| `enotebook-backend` | `enotebook-backend:v3.0.0` | Up 3 tuần, healthy; `/health` → `version:"dev"`, `schema_version:"w12_folders_shares_v1"` |
| `cohere-asr-v2` | `cohere-asr:v2.0.0` | Up 3 tuần, healthy; `/metrics` → `active_sessions:0`, `memory_mb≈2650` |
| `enotebook-translation` | `enotebook-translation:v1.0.0` | healthy; health báo `onnx-int8`, nhưng log cho thấy **fallback torch** |
| `enotebook-chroma` | `chromadb/chroma:1.4.0` | healthy (chỉ mạng nội bộ) |
| `enotebook-llm` (vLLM local) | `vllm/vllm-openai` | **Exited (0)** lúc 2026-10-05T09:16Z |
| `chatbot-vllm` | `vllm/vllm-openai:v0.30.0` | Up; **không thuộc E-Notebook**, dùng chung GPU |

GPU RTX 4090 đang dùng 18.804/24.564 MiB:
- `chatbot-vllm` khoảng 12,4 GiB;
- một process khoảng 1,6 GiB;
- ASR khoảng 4,7 GiB.

GPU utilization 0%.

**Thực tế sử dụng:**
- Từ 2026-10-06 đến thời điểm khảo sát: **0 phiên** realtime hoặc file trên ASR, và 0 request `ws/transcribe` qua nginx.
- Các phiên ngày 28/09–05/10 chủ yếu do script thực nghiệm gọi thẳng `:8080` hoặc `:2001`.

## 3. Phát hiện quan trọng mới

1. **Source ≠ HEAD.** Runtime ASR khớp hash với working tree, không khớp HEAD. Backend Go được build lúc 2026-10-06 08:52 +07 từ working tree; public assets bị hot-patch sau build (`docker diff`). Mức xác minh: OBSERVED; NOT byte-verified cho binary Go.
2. **Nemotron:** đã có code, có model file 653 MB, và có **một lần suy luận thực nghiệm** trên ref nội bộ ngày 2026-10-03 (WER 17,29%; xem `06`). Ở production: Go không bao giờ gửi `asr_engine` và env `ENOTEBOOK_ASR_ENGINE=cohere`. Kết luận: **không active**.
3. **Biến env ASR vẫn không được bind:** `MAX_SESSIONS=50`, `VAD_THRESHOLD=0.25`, `MIN_CHUNK_SIZE=2.0`, `USE_DIARIZATION`, `MODEL_NAME` đều bị argparse bỏ qua (CODE-CONFIRMED). Log khởi động vẫn ghi `max_sessions=12`.
4. **AI summary:** provider lưu trong DB quyết định endpoint, env chỉ seed. Hai provider trỏ tới `enotebook-llm` (container đã dừng), trong đó một provider là mặc định của một user. Provider mặc định còn lại là **endpoint tunnel bên ngoài** (`*.abc-tunnel.us`). Hệ quả: dữ liệu transcript có thể rời mạng nội bộ khi tóm tắt (RUNTIME-CONFIRMED qua DB, read-only).
5. **DB phình to:** 1,17 GB, trong đó khoảng **912 MB là `transcript_revisions.snapshot_text`**. Nguyên nhân là `UpdateTranscript` ghi một revision ở **mỗi lần flush realtime** (`meeting_service.go:747,772,814`), với 11.120 revision nguồn `asr`, phần lớn trong 01–03/10. Đây là vấn đề khả năng mở rộng của mô hình dữ liệu.
6. **Thực nghiệm đã có số liệu raw mức B**, nhưng không gắn SHA hay image và một phần nằm trong `/tmp`:
   - FLEURS vi_vn 200 câu, đường file: WER gộp 9,75%, CER 5,60%.
   - Realtime trên ref nội bộ: 25–33% WER; sau "nâng cấp" (retranscribe) còn 8–12%.
   - Các headline cũ (P95 380 ms, 0,43%, RTF 0,04x, 50–80 phiên) **vẫn không có raw evidence**. RTF đường file đo được là **≈0,19** (5,3× thời gian thực, theo lô 10 tệp), không phải 0,04.
7. **Bảo mật/vận hành:**
   - Cổng 8080, 2001, 2002 vẫn publish `0.0.0.0`; `ALLOWED_ORIGINS=*`.
   - JWT xuất hiện trong log STT client (`stt_client.go:36`).
   - `/api/system/version` không yêu cầu admin.
   - User chỉ có quyền xem vẫn có thể ghi đè AI summary bằng `GET …/summary?refresh=1`.

## 4. Mức sẵn sàng cho luận văn

| Hạng mục | Mức | Lý do |
|---|---|---|
| Kiến trúc | **READY** (sau khi cập nhật) | Có bằng chứng container, route, model và luồng dữ liệu; cần thay sơ đồ tháng 9 bằng sơ đồ trong `01`. |
| Pipeline | **PARTIAL** | Code đã trace đầy đủ, nhưng thay đổi realtime (chunker mới, thread diarization) chưa có phiên production sau deploy; chỉ có phiên do script tạo. |
| Triển khai | **PARTIAL** | Runtime đã xác minh, nhưng source chưa commit, version "dev", và còn rủi ro cổng/CORS/LLM. |
| Bằng chứng thực nghiệm | **PARTIAL** | Có số FLEURS và ref nội bộ mức B; thiếu manifest/SHA, latency P50/P95, đo năng lực đồng thời và DER có nhãn. |

Chi tiết xem `02`, `04`, `06`, `09` và `10`.
