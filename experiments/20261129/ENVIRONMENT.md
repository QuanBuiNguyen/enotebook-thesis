# Môi trường đo (29/11/2026)

Bản thô: `logs/environment_raw.txt`.

## Máy chủ

| Mục | Giá trị |
|---|---|
| Máy | <ten-may-chu> (<may-chu-noi-bo>), Ubuntu 20.04.6 LTS, kernel 5.15.0-139 |
| CPU / RAM | Intel Core i7-14700K (28 luồng) / 31 GiB |
| GPU | NVIDIA GeForce RTX 4090, 24 564 MiB, driver 580.126.09, CUDA 13.0 |
| GPU dùng chung | Lúc bắt đầu đo đã có 19 596 MiB bị chiếm bởi 3 tiến trình: vLLM `enotebook-llm` 11 114 MiB, ASR `cohere-asr-v2` 6 826 MiB, một tiến trình conda `chatbot` 1 630 MiB. Không dừng dịch vụ nào. |
| Docker | 28.1.1 |

## Mã nguồn

| Mục | Giá trị |
|---|---|
| Kho | `github.com/QuanBuiNguyen/enotebook-thesis` (private), git-dir `/mnt/usb/huong/enotebook-thesis.git`, work-tree `/mnt/usb/huong/cohere_streaming_web` |
| Tag | `thesis-20261130` → `06179e6f114470b112ef260c5313a2c5d29647f3` |
| Commit dùng cho mọi lượt đo | **`a759c313ed591bbb8005328e9de0fd95ec6921f8`** (29/11/2026 05:59). So với tag, commit này chỉ thêm `GITHUB_REPORT.md` và 5 tệp giao diện backend: `main.go`, `meeting_handler.go`, 2 template, `app.js`. Đây là các sửa lỗi giao diện học viên làm lúc 04:05 ngày 29/11 và đã build vào `enotebook-backend` lúc 04:09. Theo yêu cầu của học viên, tôi đã commit và push lên `main`. **Phần dịch vụ ASR (`cohere_asr/`, `server/`) trùng hoàn toàn với tag.** Cây làm việc sạch: `git status` cho 0 dòng. |
| Nhãn `/health` của backend | `1baccd6-ime-guard`. Nhãn này lấy từ biến `ENOTEBOOK_APP_VERSION` trong `.env`, không phải mã commit git. |

## Container

| Container | Image | Tạo lúc (UTC) | Khởi động lúc (UTC) |
|---|---|---|---|
| `cohere-asr-v2` | `cohere-asr:v2.0.0` `sha256:def115d5…` | 2026-11-11 00:46 | 2026-11-28 13:06 (sau lần máy khởi động lại 20:05 giờ VN) |
| `enotebook-backend` | `enotebook-backend:v3.0.0` `sha256:af7ad178…` | 2026-11-28 21:09 | 2026-11-28 21:09 |
| `enotebook-llm` | `vllm/vllm-openai@sha256:8a69ffad…` | 2026-11-10 | 2026-11-28 13:08 |
| `enotebook-https` | `nginx:1.27-alpine` | 2026-10-01 | 2026-11-28 13:06 |

Trong suốt đợt đo không có container nào bị restart hay rebuild.

## Mô hình và thư viện của dịch vụ ASR

| Mục | Giá trị |
|---|---|
| ASR | `CohereLabs/cohere-transcribe-03-2026`. Snapshot `refs/main` = `d552dadc2922ba6f6c1f994f8db904d52dcaf942`; cache còn snapshot cũ `b1eacc26…` |
| Phân vai | `pyannote/speaker-diarization-community-1`, snapshot `3533c8cf8e369892e6b79ff1bf80f7b0286a54ee` |
| VAD | silero-vad 6.2.1 |
| Thư viện | torch 2.11.0+cu130, transformers 5.16.1, librosa 0.11.0, numpy 2.2.6, pyannote-audio 4.0.7, onnxruntime 1.23.2, fastapi 0.115.9, uvicorn 0.38.0 |
| Biến môi trường ASR | `ENOTEBOOK_ASR_ENGINE=cohere`, `ENOTEBOOK_LA=0`, `ENOTEBOOK_RT_TRACE=0`, `FEATURE_USE_NEW_REALTIME=true` (100%), `MIN_CHUNK_SIZE=2.0`, `VAD_THRESHOLD=0.25`, `USE_DIARIZATION=true`, `LANGUAGE=vi`. Hai giá trị `MIN_CHUNK_SIZE` và `VAD_THRESHOLD` chỉ là mặc định của máy chủ; đường tệp luôn nhận giá trị của preset do backend gửi (xem bằng chứng bên dưới). |

## Phía client đo (chạy trên máy chủ, ngoài container)

Python 3.11.5 (venv `/home/ptpm/thesis_transfer/venv`): rapidfuzz 3.14.6, jiwer 4.0.0, numpy 2.4.6, soundfile 0.14.0, websockets 17.4, requests 2.34.2, dpkt 1.9.8, pyannote.metrics 4.2.0, playwright (dùng Google Chrome 141 của hệ thống), ffmpeg 4.2.7.

Bộ chấm: `scoring/vn_eval2.py` + `scoring/score_cli.py`, chép nguyên từ `Phase18B_Experiment_Assets/scoring` (chính sách VN-EVAL-2 đã khóa). Kiểm chéo jiwer chạy trong mọi lượt chấm.

## Bằng chứng tham số có hiệu lực

1. **Trường backend thật sự gửi ASR**: bắt gói trên `<cau-docker>`, đích <dia-chi-docker>:2001, bằng tcpdump trong các lượt E0 qua sản phẩm. Phần thân multipart (HTTP chunked) được ghép lại bằng `scripts/pcap_form.py`. Kết quả: 25 trường đúng bằng bản chép `go_form_fields()` của `asrConfigFormFields()`; `captured_equals_go_form_fields = true` trong `logs/E0_A01_id1_r2.json`, `logs/E0_A01_id1_r3.json`, `logs/E0_pcap_check_C04_id1.json`.
2. **Gọi thẳng ASR** (lượt `via=direct`): gửi đúng `go_form_fields(preset)` tới cùng điểm cuối `/transcribe_file_async`. Mỗi `logs/<run_id>.json` lưu `sent_fields`. Kiểm tương đương: A01 15 phút qua sản phẩm (`E0_A01_id1_r1`) và gọi thẳng (`E0_A01_id1_direct`) cho văn bản chuẩn hóa giống hệt nhau (3 092 âm tiết). Hai bản chỉ khác ngắt dòng, vì backend tách segment theo người nói.
3. **Log ASR của từng tác vụ** (`asr_log` trong `logs/<run_id>.json`):
   - Có dòng `Task <id>: Applying audio enhancement...` khi và chỉ khi khử nhiễu bật (cột `gating_log`).
   - Dòng `VAD detected N speech segments, built M chunks` cho số khung, thay đổi theo `min_chunk_size` (cột `n_vad_segments`, `n_chunks`).
   - Dòng `Merged chunks shorter than X s` ghi giá trị `min_chunk_size` có hiệu lực.
4. Preset: ảnh chụp JSON lúc đo `logs/presets/preset_<id>_snapshot.json`; preset mới tạo kèm payload, phản hồi API và bản đọc lại `logs/presets/<tên>.json`.
