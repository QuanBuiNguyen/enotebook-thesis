# Dữ liệu dùng trong thực nghiệm (Giao việc B, 29/11/2026)

Danh sách mẫu của từng tập: `manifests/lists/<tập>.txt` (một `sample_id` mỗi dòng). Manifest đầy đủ (đường dẫn âm thanh, văn bản chuẩn, thời lượng): `manifests/<tập>.jsonl`.

## Nguồn, giấy phép, quy mô

| Mã | Nguồn | Giấy phép | Tách/bản | Số mẫu | Thời lượng | Văn bản chuẩn |
|---|---|---|---|---:|---:|---|
| A01 | Bản ghi hội nghị (học viên cung cấp), 15 phút đầu của cửa sổ nghiên cứu (210,996–1110,996 s của tệp gốc) | Tư liệu của học viên | `audio/test2_eval_0_900.wav`, sha256 `ec5d5f4f…` | 1 | 900,005 s | `reference_approved_0_900.txt` (sha256 `b6ba1a8f…`, 408 dòng, 3.058 từ), **đã được người duyệt** (D18B-001, 27/11/2026) |
| B06 | Humyn Labs, Asian High Fidelity ASR Dataset, `viet_3` | CC BY 4.0 | rev `9d640c7c…`, cắt 18,35–618,10 s | 1 | 599,75 s | Lấy nguyên từ nguồn (`timestamps.json`), **chưa có người nghe duyệt** |
| B07 | Như trên, `viet_1` | CC BY 4.0 | như trên | 1 | 599,97 s | Như trên, **chưa duyệt** |
| B09 | G-Group AI Lab, vi-asr-tech-test (thuật ngữ CNTT) | CC BY-NC 4.0 | rev `f2ac5be1…`, tách `test` | 84 | 4,97 phút | Lấy nguyên từ nguồn, **chưa duyệt** |
| C01–C05 | Tự tạo (Phase 18B.1): C01 im lặng số 30 s; C02 hợp âm sin 12 s; C03 clip B09 `114209` + 25 s lặng + clip; C04 clip ngắn nhất 1,644 s; C05 20 s lặng + clip | C01–C02 tự sinh; C03–C05 kế thừa CC BY-NC 4.0 | — | 5 | 93,6 s | C01, C02 rỗng; C03–C05 từ B09 |
| VIVOS | AILAB-VNUHCM, VIVOS v1.0 (Luong & Vu 2016) | CC BY-NC-SA 4.0 | HF `AILAB-VNUHCM/vivos`, `data/vivos.tar.gz` | test 760; train (lấy 152) | test 44,76 phút | Đi kèm bộ dữ liệu (chữ HOA, không dấu câu) |
| FLEURS `vi_vn` | Google, FLEURS | CC BY 4.0 | HF `google/fleurs`, `data/vi_vn/{dev,test}.tsv` + `audio/*.tar.gz` | dev 361; test 857 | dev 71,66 phút; test 180,23 phút | Cột `raw_transcription` (có hoa/dấu câu; bộ chấm tự chuẩn hóa) |
| Nhiễu E3 | DEMAND, môi trường `OMEETING` (phòng họp), kênh `ch01`, 16 kHz, 300 s | CC BY 4.0 (Zenodo 1227121) | `OMEETING_16k.zip` sha256 `512016ca…` | — | 300 s | — |

Checksum các tệp đã tải: `/home/ptpm/thesis_transfer/datasets_dl/SHA256_downloads.txt` (chép vào `logs/SHA256_downloads.txt`).

## Chia tập hiệu chỉnh / kiểm thử

Quy tắc: tham số chỉ được chọn trên tập hiệu chỉnh; kết quả cuối báo trên tập kiểm thử. Không mẫu nào có mặt ở cả hai.

| Tập hiệu chỉnh (`split=tune`) | Số mẫu | Thời lượng | Ghi chú |
|---|---:|---:|---|
| A01, 0–312,724 s | 1 | 312,724 s (5,21 phút) | Cắt tại điểm giữa khoảng trống giữa cue `E900-0125` (kết thúc 311,884 s) và `E900-0126` (bắt đầu 313,564 s); không cue nào vắt qua điểm cắt. Văn bản chuẩn = 125 dòng đầu (894 từ). "5 phút đầu" được nới thành 5,21 phút để cắt đúng ranh giới câu. |
| FLEURS `dev` (toàn bộ) | 361 | 71,66 phút | Tách dev chính thức |
| VIVOS: 152 câu lấy ngẫu nhiên từ **train** | 152 | 11,07 phút | VIVOS không có dev. Lấy 152 câu (= 20% cỡ tập test 760) từ train bằng `random.Random(20261129).sample`, để **giữ nguyên 760 câu test** và so được với kết quả đã công bố. Người nói train và test của VIVOS không trùng nhau. Đây là cách hiểu của tôi về "lấy ngẫu nhiên 20%" trong brief. |

| Tập kiểm thử (`split=test`) | Số mẫu | Thời lượng |
|---|---:|---:|
| A01, 312,724–900,005 s (283 dòng chuẩn còn lại) | 1 | 587,28 s |
| B06, B07 | 2 | 20,0 phút |
| B09 | 84 | 4,97 phút |
| C01–C05 | 5 | 93,6 s |
| VIVOS test | 760 | 44,76 phút |
| FLEURS test | 857 | 180,23 phút |

E0 và E4 dùng **toàn bộ** 15 phút A01 (`split=full`) để so được với đợt đo 27/11 và vì đường thời gian thực không có tham số được hiệu chỉnh.

E3 dùng 100 câu VIVOS test (`random.Random(20261129).sample` trên 760 câu; danh sách trong `manifests/lists/E3_clean.txt`) và A01 0–312,724 s (phần hiệu chỉnh).

## Chuẩn bị âm thanh

- A01: cắt bằng `ffmpeg -af atrim`, PCM16 16 kHz mono.
- B06/B07/B09/C: dùng nguyên tệp đã xử lý trong `Phase18B_Experiment_Assets/Public_Datasets` (PCM16 16 kHz mono).
- VIVOS: WAV 16 kHz gốc. FLEURS: WAV gốc (float32, 16 kHz).
- E3: xem `scripts/mix_noise.py` và `logs/E3_mix_log.json` (SNR thực đạt được, vị trí cắt nhiễu, seed của từng tệp).
