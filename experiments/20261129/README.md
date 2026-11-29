# Thực nghiệm 29–30/11/2026 — "Thư ký ảo" (E-Notebook)

Tài sản thực nghiệm cho luận văn "Xây dựng giải pháp chuyển đổi voice-to-text phục vụ chuyển đổi số". Đo trên máy chủ thử nghiệm của đơn vị, GPU RTX 4090 dùng chung.

## Đọc gì trước

| Tệp | Nội dung |
|---|---|
| `summary.md` | Kết quả E0–E7, ba vòng đo, giải thích và đề xuất |
| `DEFECTS.md` | Lỗi phần mềm D1–D8: vị trí, hiện tượng đo được, cách sửa, commit |
| `NOT_DONE.md` | Phần chưa làm hoặc không làm, kèm lý do |
| `ENVIRONMENT.md`, `DATASETS.md` | Môi trường đo; nguồn dữ liệu, cách chia tập hiệu chỉnh và tập kiểm thử |
| `runs.csv` | Mỗi lượt một dòng: commit, preset, tham số, S/D/I, WER, CER, RTF, độ trễ, giờ chạy, mã tác vụ ASR |
| `E1_ERROR_EXAMPLES.md` | Ví dụ lỗi nhận dạng |

## Phiên bản mã được đo

Mỗi vòng có tiền tố `run_id` riêng. Mọi lượt ghi commit vào `runs.csv`.

| Vòng | Commit | Thay đổi | Tiền tố |
|---|---|---|---|
| 1 | `a759c31` | Bản gốc | `E0_`, `E1_`, `E2_`, `E2test_`, `E3_` |
| 2 | `dc4f4dc` | Sửa D1: gộp lùi khung cuối tôn trọng trần độ dài | `E0f_`, `E1f_`, `E2f_`, `E2ftest_`, `E3f_`, `E4_`, `E7` |
| 3 (bản báo cáo) | `a685406` | Sửa D3: cắt đoạn VAD dài hơn `chunk_size` tại điểm xác suất tiếng nói thấp nhất | `E0g_`, `E1g_`, `E2g_`, `E2gtest_`, `E3g_` |
| Backend | `894f37b` | Sửa D4: nhận MP3 có thẻ ID3 | Kiểm thử phần mềm N2.4 |
| Backend | `afa677f` | Sửa D5: hiển thị và xuất giờ theo +07 | Kiểm thử phần mềm N3.3 |
| ASR | `220522c` | Sửa D8: tuần tự hóa lời gọi Silero VAD dùng chung | `E0h_` (kiểm md5), `logs/D8_concurrency_check.json` |

## Thư mục

| Thư mục | Nội dung |
|---|---|
| `scripts/` | Script chạy và phân tích. Gồm: `run_one.py`, `run_batch.py` (đường tệp, qua API sản phẩm hoặc gọi thẳng ASR); `pcap_form.py` (chứng minh tham số đã gửi tới ASR); `select_best.py` (quy tắc chọn preset); `tables.py`, `agg.py`; `rt_client.py`, `rt_analyze.py`, `e4_score.py` (thời gian thực); `e5_*.py`; `e7_perf.py`; `driver_*.sh` (thứ tự chạy thực tế của từng vòng) |
| `scoring/` | Bộ chấm VN-EVAL-2 (`vn_eval2.py`, bản khóa: âm tiết, giữ dấu, giữ chữ số) và `num2words_vi.py` (chỉ dùng cho phép chấm phụ đổi số thành chữ) |
| `manifests/lists/` | Danh sách mã mẫu của từng tập. Không kèm văn bản chuẩn của bộ công khai. |
| `hyp/` | Văn bản hệ thống của mọi lượt, đặt tên theo `run_id` |
| `logs/` | `*_selection.json` (xếp hạng preset từng vòng), `E5_*.json`, `E6_*.json`, `E7_perf.json`, kết quả kiểm thử đơn vị D1/D3, `presets/` (tham số các preset) |
| `reference/` | Văn bản chuẩn đã duyệt của A01 (hội nghị công khai, 0–900 s) |
| `appendix/` | `REPO_TREE.md`; diff các bản sửa (D1: `a759c31..dc4f4dc`, D3, D4, D5, D8); tệp kiểm thử; trích cấu hình nginx (đã che địa chỉ); `evidence/` gồm 4 ảnh bằng chứng (lệnh đo và kết quả, cuộc họp tương ứng trong ứng dụng, kiểm thử đơn vị 3/3, nhật ký ghép khung C03 qua ba vòng) |

## Không đưa lên

Các thứ sau không có trong thư mục này:
- Mọi tệp âm thanh.
- Văn bản chuẩn của VIVOS, FLEURS, B06/B07/B09.
- Tệp bắt gói (pcap), dữ liệu thô từng lượt.
- Khóa, mật khẩu, token, địa chỉ nội bộ. Các tệp văn bản đã được thay địa chỉ bằng nhãn và quét lại trước khi đưa lên.

## Kiểm tra dữ liệu A01

| Tệp | SHA-256 |
|---|---|
| Âm thanh A01 0–900 s (`test2_eval_0_900.wav`, không đưa lên) | `ec5d5f4f916836c22bb388693e0ab7495af1c457ea6855e4b95e078b13f897ef` |
| Văn bản chuẩn A01 (`reference/A01_reference_approved_0_900.txt`) | `b6ba1a8f0e720488112bd7117baaa49fc78caf61b87b937a5a2b6aeb85173994` |

## Chấm lại một lượt

```bash
python -c "import sys; sys.path.insert(0,'scoring'); import vn_eval2 as S; \
r=open('reference/A01_reference_approved_0_900.txt').read(); h=open('hyp/E0g_A01_id1_r1.txt').read(); \
e,_=S.wer(r,h); print(e.as_dict())"
```

Lệnh trên in ra S=59, D=37, I=71 trên 3.058 từ, tức WER 5,4611%. Số này khớp dòng `E0g_A01_id1_r1` trong `runs.csv`.
