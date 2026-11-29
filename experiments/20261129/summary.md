# Tóm tắt thực nghiệm — Giao việc B (đợt 2) và Giao việc E

Cập nhật: 30/11/2026, 02:45 (giờ VN).
- **Đã xong:** E0, E1, E2 (ba vòng), E3, E4, E5; chấm phụ đổi số thành chữ.
- **Một phần:** E7. Phần tải đồng thời dừng do lỗi D8.
- Kiểm thử phần mềm (E6) chuyển sang thư mục Giao việc D. Phần còn lại ở `NOT_DONE.md`.

**Quy ước chung**
- Bộ chấm VN-EVAL-2 (`scoring/vn_eval2.py`, bản khóa): đếm theo âm tiết, giữ dấu thanh, giữ chữ số.
- Mọi WER/CER theo bộ dữ liệu là **WER gộp** = Σ(S+D+I) / Σ số từ chuẩn. Trung bình WER từng câu chỉ báo khi ghi rõ tên.
- RTF = thời gian xử lý của tác vụ ASR (`completed_at − created_at`) / thời lượng âm thanh.
- **[đo]** là số liệu đo trực tiếp; **[suy luận]** là diễn giải chưa kiểm chứng riêng.

**Ba phiên bản mã được đo**

| Phiên bản | Commit | Thời gian đo | Tiền tố `run_id` |
|---|---|---|---|
| Trước sửa D1 | `a759c31` | 06:00–07:51 | `E0_`, `E1_`, `E2_`, `E2test_`, `E3_` |
| Sau sửa D1 | `dc4f4dc` | 29/11 07:52 – 30/11 01:04 | `E0f_`, `E1f_`, `E2f_`, `E2ftest_`, `E3f_`; E4, E7 |
| **Sau sửa D1 và D3** (bản chuẩn để báo cáo) | `a685406` | 30/11 01:05–02:27 | `E0g_`, `E1g_`, `E2g_`, `E2gtest_`, `E3g_` |

- Lỗi D1 và cách sửa: xem `DEFECTS.md`. Học viên đồng ý sửa lúc khoảng 07:45.
- Ngoài C03, bản sửa chỉ đổi kết quả ở 3/857 câu FLEURS test (preset id1) và 5/361 câu FLEURS dev (các preset `min_chunk` 5,0).
- **Mọi mẫu khác cho văn bản trùng hệt giữa hai phiên bản.**

**Lưu ý về RTF:** từ 07:40, một tiến trình `rg` của Cursor quét toàn bộ ổ đĩa, chiếm khoảng 12 lõi CPU (load 13–26). Vì vậy RTF của các lượt sau 07:40 bị nhiễu tải. RTF trong báo cáo lấy từ các lượt E1 đo lúc 06:44–07:00, khi máy chưa bị tải này. WER không bị ảnh hưởng: E0 và E0f cho văn bản trùng từng byte.

---

## E0 — Kết quả có tất định không?

Preset id1, A01 đủ 15 phút (3.058 từ).

| run_id | Phiên bản | Đường | WER | CER | S | D | I | RTF | md5 văn bản |
|---|---|---|---:|---:|---:|---:|---:|---:|---|
| E0_A01_id1_r1, r2, r3 | a759c31 | API sản phẩm | 5,46 | 5,00 | 59 | 37 | 71 | 0,0348–0,0434 | `4277a35b22` (3/3) |
| E0_A01_id1_direct | a759c31 | gọi thẳng ASR | 5,46 | 5,00 | 59 | 37 | 71 | 0,0309 | khác ngắt dòng; sau chuẩn hóa trùng |
| E0f_A01_id1_r1, r2 | dc4f4dc, sau khởi động lại ASR | API sản phẩm | 5,46 | 5,00 | 59 | 37 | 71 | (nhiễu tải) | `4277a35b22` (2/2) |
| Cuộc họp 1209 (đo 27/11) | — | API sản phẩm | 5,43 | — | 59 | 38 | 69 | — | `725460d58c` |

Nhận xét:
- [đo] Có 6 lượt sản phẩm (kể cả một lượt mà client lỗi khi trích pcap), trải qua một lần build lại và khởi động lại dịch vụ ASR. Cả 6 lượt cho **cùng một văn bản, trùng từng byte**.
- [đo] Lượt ngày 27/11 khác hôm nay ở 5 vị trí. Nguyên nhân chưa xác định. Lần khởi động lại do tôi thực hiện không làm đổi kết quả, nên giả thuyết "khởi động lại gây dao động" không đứng vững.
- Hệ quả: **đường tệp tất định**, nên các lượt đường tệp chỉ chạy một lần.
- [đo] Bằng chứng tham số có hiệu lực:
  - Các trường backend gửi ASR, bắt bằng tcpdump, trùng 25/25 với preset.
  - Log ASR có dòng `Applying audio enhancement` khi khử nhiễu bật.
  - Số khung thay đổi theo `min_chunk_size`.
  - Gọi thẳng ASR và đi qua API sản phẩm cho văn bản chuẩn hóa trùng nhau: A01 1/1, B09 10/10.

---

## E1 — Kết quả cơ sở của đường tệp (Mục tiêu 2): preset id1, tập kiểm thử, commit `dc4f4dc`

| Bộ | Số mẫu | Số từ chuẩn | WER | CER | S | D | I | Âm thanh (s) | RTF (máy rảnh, 06:44–07:00) |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| A01 (312,7–900 s) | 1 | 2.164 | 5,82 | 5,31 | 49 | 21 | 56 | 587,3 | 0,0331 |
| B06 | 1 | 1.311 | 56,83 | 46,19 | 500 | 166 | 79 | 599,8 | 0,0531 |
| B07 | 1 | 1.307 | 56,92 | 45,47 | 434 | 151 | 159 | 600,0 | 0,0421 |
| B09 | 84 | 977 | 38,69 | 27,37 | 236 | 84 | 58 | 298,2 | 0,0780 |
| VIVOS test (đủ 760 câu) | 760 | 7.722 | **6,81** | 3,85 | 470 | 36 | 20 | 2.685,5 | 0,0609 |
| FLEURS `vi_vn` test | 857 | 26.018 | 9,44 | 6,84 | 1.589 | 176 | 691 | 10.813,7 | 0,0393 |
| Gộp 6 bộ | 1.704 | 39.499 | 12,60 | 9,15 | | | | | |

- Trung bình WER từng câu (chỉ để tham khảo): VIVOS 7,40%, FLEURS 9,90%, B09 38,76%.
- 10 ví dụ lỗi mỗi bộ: `E1_ERROR_EXAMPLES.md` (sinh từ bản `a759c31`; ngoài C03 và 3 câu FLEURS, văn bản trùng với bản `dc4f4dc`).

Trường hợp biên:

| Mẫu | Chuẩn | `a759c31` | **`dc4f4dc`** |
|---|---|---|---|
| C01 (30 s im lặng) | rỗng | 0 từ | 0 từ — đạt |
| C02 (nhạc hợp âm 12 s) | rỗng | 0 từ | 0 từ — đạt |
| C03 (clip + 25 s lặng + clip) | 20 âm tiết | mất một câu (D=12), do lỗi D1 | đủ 2 câu: "Vùng này nó hiện ra ba biểu đồ này. / Vùng này nó hiện ra ba biểu đồ nào." |
| C04 (1,644 s) | 10 | WER 20% | WER 20% |
| C05 (20 s lặng + clip) | 10 | WER 20% | WER 20% |

Nhận xét:
- [đo] WER theo loại lời nói:
  - Lời nói trang trọng (A01) và lời đọc (VIVOS, FLEURS): 5,8–9,4%.
  - Câu ngắn có thuật ngữ CNTT tiếng Anh (B09): 38,7%.
  - Hội thoại chơi game, nói nhanh, nhiều tiếng lóng (B06/B07): khoảng 57%.
- [đo] Ở A01, 18/40 cụm lỗi liên quan đến số. Bản chuẩn ghi chữ số, còn hệ thống ghi bằng chữ, đôi khi sai ("một mươi năm" cho 15). Bộ chấm đã khóa không quy đổi số ra chữ. Hậu xử lý `postprocess_text` chạy cục bộ không tạo ra dạng "một mươi năm"; [suy luận] nhiều khả năng do mô hình sinh ra.
- [đo] Đầu ra B06/B07 có chữ Hán (2–3 dòng), tức mô hình chuyển ngôn ngữ trên đoạn khó.
- [đo] Ở A01, 14/21 lỗi xóa nằm trong ±2 âm tiết quanh ranh giới segment.
- Văn bản chuẩn của B06/B07/B09 **chưa được người nghe duyệt**. Tôi không đưa số của công trình khác về VIVOS; học viên trích từ bài gốc, kèm lưu ý chuẩn hóa: tính theo âm tiết, giữ chữ số.

---

## E2 — Hiệu chỉnh tham số xử lý tín hiệu (Mục tiêu 1): chạy → kết quả → giải thích → hiệu chỉnh → chạy lại

**Thiết lập.**
- Tập hiệu chỉnh: A01 0–312,7 s, VIVOS 152 câu (lấy từ train), FLEURS dev 361 câu; tổng 514 mẫu, 13.281 từ.
- Giai đoạn 1: khử nhiễu {bật, tắt} × `min_chunk_size` {2,0; 3,5; 5,0}.
- Giai đoạn 2: quanh cấu hình tốt nhất, đổi từng tham số một: `vad_threshold` {0,20; 0,40} (mặc định 0,30), `silence_threshold` {0,2; 0,5} s (mặc định 0,3). Thêm `min_chunk_size` 7,0 s để thăm dò ngoài lưới.
- Preset tạo qua `POST /api/user-configs` (bằng chứng ở `logs/presets/`).
- **Quy tắc chọn** (cố định trong `scripts/select_best.py` trước giai đoạn 2): WER gộp nhỏ nhất trên tập hiệu chỉnh. Tiêu chí này được chốt khi tôi đã thấy kết quả id1 và id10 của giai đoạn 1.

### Tập hiệu chỉnh, commit `dc4f4dc`

| Preset | Khử nhiễu | min_chunk (s) | vad_thr | silence (s) | WER A01 | WER VIVOS | WER FLEURS | **WER gộp** | S | D | I |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| id1 (mặc định) | bật | 3,5 | 0,30 | 0,3 | 3,69 | 4,22 | 8,67 | **7,680** | 700 | 75 | 245 |
| id10 | tắt | 3,5 | 0,30 | 0,3 | 3,58 | 4,48 | 8,48 | **7,560** | 703 | 88 | 213 |
| id11 | bật | 2,0 | 0,30 | 0,3 | 3,69 | 4,22 | 8,91 | **7,868** | 715 | 78 | 252 |
| id12 | bật | 5,0 | 0,30 | 0,3 | 3,69 | 4,22 | 8,44 | **7,499** | 685 | 71 | 240 |
| id13 | tắt | 2,0 | 0,30 | 0,3 | 3,58 | 4,48 | 8,73 | **7,755** | 714 | 88 | 228 |
| id14 | tắt | 5,0 | 0,30 | 0,3 | 3,36 | 4,48 | 8,23 | **7,349** | 699 | 87 | 190 |
| **id15** | tắt | 5,0 | **0,20** | 0,3 | 3,36 | 4,48 | 8,12 | **7,258** ← chọn | 698 | 83 | 183 |
| id16 | tắt | 5,0 | 0,40 | 0,3 | 3,36 | 4,48 | 8,18 | **7,311** | 687 | 89 | 195 |
| id17 | tắt | 5,0 | 0,30 | **0,2** | 4,36 | 4,48 | 8,06 | **7,281** | 694 | 96 | 177 |
| id18 | tắt | 5,0 | 0,30 | 0,5 | 3,36 | 4,48 | 8,25 | **7,364** | 700 | 85 | 193 |
| id19 (ngoài lưới) | tắt | 7,0 | 0,30 | 0,3 | 5,48 | 4,48 | 8,11 | **7,394** | 687 | 105 | 190 |

Trên bản `a759c31`, cùng quy tắc chọn **id17** (7,221%); id15 xếp thứ hai (7,281%). Bảng đầy đủ: `logs/E2_selection.json` và `logs/E2f_selection.json`. Hai bản chỉ khác nhau ở 5 câu FLEURS.

Nhận xét về tập hiệu chỉnh:
- [đo] Tắt khử nhiễu: lỗi chèn giảm (I 245→213) nhưng lỗi xóa tăng (D 75→88). WER giảm trên FLEURS và A01, tăng trên VIVOS.
- [đo] Tăng `min_chunk_size` 2,0→3,5→5,0 s làm số khung A01_tune giảm (36→35→33) và WER gộp giảm ở cả hai trạng thái khử nhiễu. Ở 7,0 s, lỗi xóa tăng mạnh (D 87→105).
- [đo] Ba tham số `min_chunk_size`, `silence_threshold`, `vad_threshold` không đổi kết quả VIVOS (câu khoảng 4 s, chỉ một khung).
- [đo] Năm cấu hình đứng đầu chỉ cách nhau khoảng 0,1 điểm, tức chừng 13 lỗi trên 13.281 từ.

### Vòng 1 (`a759c31`): id1 so với id17 trên tập kiểm thử

| Bộ | WER id1 | WER id17 | Δ | D | I | Bootstrap 95% Δ |
|---|---:|---:|---:|---|---|---|
| A01 | 5,82 | **5,08** | −0,74 | 21→7 | 56→57 | — |
| B06 | 56,83 | 57,21 | +0,38 | 166→167 | 79→74 | — |
| B07 | 56,92 | 59,60 | +2,68 | 151→204 | 159→124 | — |
| B09 | 38,69 | 35,82 | −2,87 | 84→56 | 58→74 | [−6,73; +0,96] |
| VIVOS | 6,81 | 6,42 | −0,39 | 36→36 | 20→15 | [−0,79; +0,01] |
| FLEURS | 9,43 | 8,47 | −0,96 | 174→176 | 692→505 | [−1,33; −0,59] |
| Gộp | 12,59 | 11,87 | −0,72 | | | |

### Vòng 2 (`dc4f4dc`, sau sửa D1): id1 so với id15 trên tập kiểm thử

| Bộ | Số mẫu | Số từ | WER id1 | WER id15 | Δ | S | D | I | Bootstrap 95% Δ | P(Δ<0) |
|---|---:|---:|---:|---:|---:|---|---|---|---|---:|
| A01 | 1 | 2.164 | 5,82 | **12,80** | **+6,98** | 49→49 | **21→167** | 56→61 | — | — |
| B06 | 1 | 1.311 | 56,83 | 57,36 | +0,53 | 500→512 | 166→173 | 79→67 | — | — |
| B07 | 1 | 1.307 | 56,92 | 60,21 | +3,29 | 434→458 | 151→187 | 159→142 | — | — |
| B09 | 84 | 977 | 38,69 | 36,54 | −2,15 | 236→226 | 84→56 | 58→75 | [−6,07; +1,55] | 0,859 |
| VIVOS | 760 | 7.722 | 6,81 | 6,35 | −0,47 | 470→438 | 36→36 | 20→16 | [−0,87; −0,05] | 0,986 |
| FLEURS | 857 | 26.018 | 9,44 | **8,42** | −1,02 | 1.589→1.517 | 176→177 | 691→497 | [−1,43; −0,65] | 1,000 |
| Gộp | 1.704 | 39.499 | 12,60 | 12,29 | −0,31 | | | | | |

Bootstrap ghép cặp theo mẫu: 2.000 lần, seed 20261129. Ba bộ chỉ có một tệp dài không đủ mẫu để bootstrap.

**Giải thích** (bằng số đếm):
- [đo] Trên **lời đọc** (FLEURS, VIVOS), cả id15 và id17 đều tốt hơn cơ sở, với khoảng tin cậy không chứa 0 (VIVOS ở vòng 2). Phần lớn mức giảm đến từ **lỗi chèn**: FLEURS I 691→497.
- [đo] Trên **A01** (hội nghị), hai vòng cho kết quả ngược nhau:
  - id17 (`vad_threshold` 0,30) giảm WER xuống 5,08%, chủ yếu nhờ giảm lỗi xóa (21→7). Lỗi gần ranh giới segment giảm từ 31 xuống 16.
  - id15 (`vad_threshold` 0,20) làm WER tăng lên 12,80% (D 21→167).
- [đo] Nguyên nhân với id15 (lỗi D3 trong `DEFECTS.md`):
  - Ngưỡng VAD thấp làm VAD trả ít đoạn hơn và dài hơn: 68 đoạn, so với 233 ở id1.
  - Bộ ghép khung không cắt một đoạn VAD dài hơn `chunk_size`, nên có 26 khung dài hơn 10 s; khung dài nhất 35,9 s.
  - Mô hình bỏ trọn các câu 18–56 âm tiết bên trong khung dài. Hiện tượng này không xuất hiện ở A01_tune, nên tập hiệu chỉnh không phát hiện được.
- [đo] Trên B07 (hội thoại đổi lượt nhanh), cả hai cấu hình hiệu chỉnh đều tệ hơn cơ sở, chủ yếu do lỗi xóa tăng.

**Bình luận và đề xuất:**
- Hiệu chỉnh theo WER gộp có lợi rõ cho lời đọc. Với hội nghị, kết quả **nhạy với `vad_threshold`**. Mức chênh 0,02 điểm WER trên tập hiệu chỉnh (id15 so với id17) đổi lựa chọn, và trên tập kiểm thử dẫn tới chênh 7,7 điểm ở A01.
- [suy luận] Có hai nguyên nhân:
  - Tập hiệu chỉnh có quá ít dữ liệu cùng miền hội nghị: 894 từ, chỉ 6,7% tập hiệu chỉnh.
  - Lỗi D3 làm hệ thống không bền khi đổi ngưỡng VAD.
- Đề xuất cho luận văn:
  - (a) Báo cả hai vòng như trên.
  - (b) Coi việc sửa D3 (đặt trần độ dài khung thật) là bước "hiệu chỉnh" tiếp theo. Đã làm ở vòng 3 bên dưới.
  - (c) Khi chọn tham số cho hội nghị, nên thêm dữ liệu hội nghị vào tập hiệu chỉnh, hoặc dùng tiêu chí riêng theo miền.

### Vòng 3 (`a685406`, sau sửa D3): tập hiệu chỉnh, chọn, kiểm thử

Tập hiệu chỉnh và quy tắc chọn giữ nguyên. 11 preset, 0 lượt lỗi. Quy tắc chọn **id17** (`logs/E2g_selection.json`).

| Hạng | Preset | WER gộp tập hiệu chỉnh | WER A01_tune |
|---|---|---|---|
| 1 | **17** | 7,281% | 4,36% |
| 2 | 16 | 7,311% | 3,36% |
| 3 | 14 | 7,349% | 3,36% |
| 6 | 15 | 7,462% | 3,36% |

Tập kiểm thử. Cơ sở id1 lấy từ `E1g`. Bootstrap ghép cặp 2.000 lần, seed 20261129.

| Bộ | id1 | **id17 (được chọn)** | id14 | id15 |
|---|---|---|---|---|
| A01 (2.164 từ) | 5,82 | **5,08** (D 21→7) | 5,08 | 5,82 (vòng 2: 12,80) |
| B06 | 56,83 | 57,21 | 57,06 | 57,21 |
| B07 | 56,92 | 58,99 | 58,68 | 60,83 |
| B09 | 38,69 | 35,82 [−6,73; +0,96] | 35,82 | 36,54 |
| VIVOS | 6,81 | 6,42 [−0,79; +0,01] | 6,42 | 6,35 [−0,87; −0,05] |
| FLEURS | 9,45 | 8,56 [−1,23; −0,51] | 8,57 | 8,45 [−1,39; −0,63] |
| **Gộp (39.499 từ)** | **12,60** | **11,91** | 11,90 | 11,94 (vòng 2: 12,29) |

- Khoảng trong ngoặc là khoảng tin cậy 95% của Δ so với id1.

**id15 trên A01 test, trước và sau sửa D3 [đo]**
- Nguồn: nhật ký ASR, `logs/E2ftest_p15_…json` và `logs/E2gtest_p15_…json`. Độ dài lấy từ các đoạn của cuộc họp 1255 (trước) và 1298 (sau).

| | Đoạn VAD | Khung | Đoạn dài nhất | Đoạn > 10 s | Đoạn > 15 s | WER | D |
|---|---|---|---|---|---|---|---|
| Trước (`dc4f4dc`) | 68 | 44 (gộp 48→44) | 35,9 s | 26 | 11 | 12,80% | 167 |
| Sau (`a685406`) | 68 | 73 (cắt 32 chỗ, gộp 80→73) | 13,0 s | 5 | 0 | 5,82% | 16 |

- Nhật ký sau sửa: `Split chunks longer than 10.0s at lowest speech prob: 32 cut(s)`.
- Đoạn còn trên 10 s là do bước gộp khung ngắn cho phép tới 1,5 × `chunk_size` = 15 s (`cohere_backend.py:755`), đúng thiết kế.
- Ghi chú về con số: bản trước ghi "12 khung > 15 s" theo danh sách khung của ASR. Bảng này đếm theo đoạn của cuộc họp, nên được 11. Cả hai cột trước/sau đều đếm cùng một cách.

**Ảnh hưởng của D3 lên các kết quả khác [đo]:**
- E0: id1 trên A01 15 phút cho md5 `4277a35b22` ở 2/2 lượt, trùng vòng 1–2. Vì vậy không cần phiên âm lại bản ghi E4.
- E1 (id1): văn bản trùng vòng 2 ở A01, B06, B07, mọi câu B09 (84), VIVOS (760) và C01–C05. FLEURS khác 2/857 câu, WER 9,44 → 9,45.
- E3: văn bản bản sạch của id1 và id10 trùng vòng 2 ở mọi tệp (`E3g … khác vòng 2: 0 tệp`), nên theo giao việc không chạy lại lưới nhiễu.

**Giải thích:**
- Sau khi sửa D3, id15 không còn tụt trên A01. Bốn preset đứng đầu tập hiệu chỉnh cách nhau chưa tới 0,2 điểm.
- id17 được chọn lần nữa, như vòng 1. Ở vòng 2 id15 vượt lên chỉ vì D3 làm hỏng khung dài trên A01 test; lỗi đó không lộ ra trên A01_tune.
- Trên tập kiểm thử, id17 giảm WER gộp 0,69 điểm so với id1, chủ yếu nhờ lời đọc (FLEURS, VIVOS) và giảm lỗi xóa trên A01. B06/B07 (hội thoại đổi lượt nhanh) vẫn kém hơn cơ sở.

### Chấm phụ: đổi số thành chữ (A01 test, không thay bộ chấm chính)

Quy tắc ở `scoring/num2words_vi.py`, áp cho cả văn bản chuẩn lẫn văn bản hệ thống trước khi chuẩn hóa VN-EVAL-2:
1. Bỏ dấu chấm ngăn nghìn. Dấu phẩy thập phân đọc là "phẩy".
2. `%` đọc là "phần trăm".
3. Đọc theo nhóm nghìn / triệu / tỷ: "không trăm" và "linh" ở các nhóm sau; mười/mươi; mốt/tư/lăm.
4. Có 12 ca tự kiểm.

| Preset (vòng 3) | WER chính (giữ chữ số) | WER phụ (số thành chữ) | S/D/I phụ |
|---|---|---|---|
| id1 | 5,82% | 3,80% | 35/30/19 |
| **id17 (được chọn)** | 5,08% | 3,08% | 34/15/19 |
| id15 | 5,82% | 3,67% | 38/23/20 |

- Kết quả lưu ở `logs/num2words_A01_test_r3.json`.
- Văn bản id1 trên A01 trùng vòng 2. Văn bản id17 khác vòng 1 nhưng cho cùng WER.
- [suy luận] Khoảng 2 điểm WER trên A01 là do khác biệt cách viết số (chữ số so với chữ), không phải lỗi nhận dạng.

---

## E3 — Ảnh hưởng của nhiễu, khử nhiễu bật (id1) so với tắt (id10), commit `dc4f4dc`

**Cách trộn** (`scripts/mix_noise.py`, `logs/E3_mix_log.json`):
- SNR tính theo công suất trung bình toàn tệp. Đoạn nhiễu lấy từ vị trí ngẫu nhiên, seed 20261129 XOR crc32(sample_id). Không cắt đỉnh.
- SNR thực đạt đúng mục tiêu 20,000/10,000/5,000 dB ở mọi tệp.
- Nhiễu: DEMAND `OMEETING` ch01 (phòng họp thật, CC BY 4.0) và nhiễu trắng Gauss.
- Mẫu: 100 câu VIVOS test và A01 0–312,7 s.
- Kết quả trên bản `a759c31` trùng hệt (`E3_…`).

| Bộ | Nhiễu | SNR (dB) | WER bật | S/D/I | WER tắt | S/D/I | Δ (tắt − bật) |
|---|---|---:|---:|---|---:|---|---:|
| VIVOS 100 câu (1.033 từ) | sạch | — | 6,87 | 67/4/0 | 6,39 | 59/6/1 | −0,48 |
| | DEMAND OMEETING | 20 | 6,78 | 66/4/0 | 6,39 | 60/6/0 | −0,39 |
| | DEMAND OMEETING | 10 | 7,55 | 73/4/1 | 6,97 | 66/6/0 | −0,58 |
| | DEMAND OMEETING | 5 | 8,62 | 84/4/1 | 7,94 | 75/6/1 | −0,68 |
| | trắng | 20 | 7,36 | 70/4/2 | 7,45 | 68/6/3 | +0,10 |
| | trắng | 10 | 8,33 | 80/5/1 | 8,13 | 79/5/0 | −0,19 |
| | trắng | 5 | 10,75 | 105/5/1 | 9,68 | 95/5/0 | −1,06 |
| A01 0–312,7 s (894 từ) | sạch | — | 3,69 | 14/4/15 | 3,58 | 14/3/15 | −0,11 |
| | DEMAND OMEETING | 20 | 3,80 | 14/4/16 | 3,24 | 12/2/15 | −0,56 |
| | DEMAND OMEETING | 10 | 4,25 | 16/4/18 | 3,13 | 12/1/15 | −1,12 |
| | DEMAND OMEETING | 5 | **6,82** | 32/6/23 | **9,06** | 34/**28**/19 | **+2,24** |
| | trắng | 20 | 4,59 | 14/12/15 | 3,58 | 12/3/17 | −1,01 |
| | trắng | 10 | 3,58 | 14/2/16 | 3,13 | 11/2/15 | −0,45 |
| | trắng | 5 | 4,47 | 15/8/17 | 3,36 | 13/2/15 | −1,12 |

Nhận xét:
- [đo] Trong 14 điều kiện, khử nhiễu (mặt nạ phổ) chỉ có lợi rõ ở **một** điều kiện: A01 với nhiễu phòng họp ở 5 dB. Ở đó WER là 6,82% khi bật so với 9,06% khi tắt, vì khi tắt lỗi xóa tăng lên 28.
- [đo] Các điều kiện còn lại: tắt khử nhiễu tốt hơn hoặc ngang bằng; riêng VIVOS nhiễu trắng 20 dB thì bật tốt hơn 0,10 điểm (1 lỗi).
- [đo] Trên âm thanh sạch, khử nhiễu làm WER tăng 0,11–0,48 điểm.
- Mỗi ô chỉ dựa trên khoảng 900–1.000 từ, nên chênh 1 lỗi tương đương khoảng 0,1 điểm. Một vài ô biến thiên không đơn điệu, ví dụ A01 trắng: 20 dB 4,59% > 10 dB 3,58%.
- [suy luận] Khử nhiễu chỉ đáng bật khi nhiễu nền rất mạnh (khoảng 5 dB) trên lời nói dài. Mặc định nên tắt, phù hợp kết quả E2.

---

## E4 — Đường thời gian thực, commit `dc4f4dc`, preset id9 → phiên âm lại id1

Đo trên máy rảnh. Phiên đầu bắt đầu 29/11 23:03:27, phiên cuối bắt đầu 30/11 00:43:38.
- Trước mỗi phiên ghi tải và các tiến trình chiếm CPU nhiều nhất (`logs/E4_load_<run>.txt`). Load 1 phút từ 0,79 đến 2,05; không có tiến trình `rg` nào (9/9 tệp).
- Mỗi phiên dùng client `scripts/rt_client.py`, theo đúng giao thức của `app.js`:
  - phát nhịp 1× bằng khung 128 mẫu (8 ms);
  - `finalized`, rồi đóng WS sau 750 ms;
  - tải bản ghi webm/opus lên, rồi `/retranscribe` (bộ mặc định đường tệp = id1).
- Thứ tự: A01 ×3, B06 ×3, B07 ×3. Cả 9 phiên chạy trọn, không bị ngắt. D2 **không** xuất hiện khi máy rảnh.

**WER gộp qua 3 lượt [đo]**

| Bộ | Số từ chuẩn ×3 | Bản nháp (trực tiếp) | WER từng lượt | Sau phiên âm lại | Chờ từ lúc dừng đến khi xong |
|---|---|---|---|---|---|
| A01 (15 phút) | 9.174 | **10,28%** | 10,17 / 10,01 / 10,66 | **5,82%** (3 lượt trùng nhau) | 37,4 / 35,3 / 35,8 s (máy chủ 31,5 / 29,4 / 30,0 s) |
| B06 (10 phút) | 3.933 | 70,84% | 69,34 / 73,38 / 69,79 | 58,58% | 23,8 / 21,9 / 20,7 s |
| B07 (10 phút) | 3.921 | 74,11% | 76,13 / 73,99 / 72,23 | 59,45% | 20,7 / 23,6 / 20,7 s |

- Bản nháp đổi nhẹ giữa các lượt. Phiên âm lại cho văn bản giống hệt nhau ở cả 3 lượt.
- [đo] Phiên âm lại A01 từ webm/opus được 5,82%, còn cùng âm thanh dạng WAV (E0) được 5,46%. [suy luận] Chênh lệch do nén opus 128 kb/s.

**Độ trễ chốt dòng [đo]** (`scripts/rt_analyze.py`)

| Bộ | P50 (3 lượt) | P95 (3 lượt) |
|---|---|---|
| A01 | 1,00 / 1,01 / 0,95 s | 7,65 / 7,64 / 7,74 s |
| B06 | 0,85 / 0,98 / 1,03 s | 8,03 / 8,05 / 8,12 s |
| B07 | 0,98 / 1,04 / 1,05 s | 8,13 / 7,99 / 7,91 s |

- **Định nghĩa:** thời điểm nhận dòng trừ thời điểm âm thanh đã gửi tới mốc `end` của dòng.
- **Cận trên, kèm hai điều kiện:** máy chủ làm tròn `end` xuống giây nguyên (`format_time`), và một dòng có thể gồm nhiều câu.
- **Đo thêm bằng nội suy vị trí từng câu trong văn bản chuẩn:**
  - A01: P50 0,30–0,34 s, P95 5,9–6,2 s.
  - B06/B07: P95 dao động 7,7–94 s vì khớp sai khi WER khoảng 70%. Không dùng cho B06/B07.
- **Không có văn bản tạm:** `buffer_transcription` rỗng ở mọi sự kiện, nên không đo được độ trễ chữ tạm.
  - Với bộ id9, văn bản chỉ hiện theo từng dòng đã chốt, khoảng 8 s một dòng (`chunk_size` 8, `overlap` 2).
  - Chế độ có văn bản chờ ("local agreement") bị tắt ở bản triển khai (`ENOTEBOOK_LA=0`). Xem COVERAGE c8 của Giao việc D.

**Ảnh chụp [đo]** (máy rảnh, 30/11 01:02, Chrome headless, micro giả phát 60 s đầu A01, preset id9):
- `screenshots/E4_phien_truc_tiep_A01_30s.png` và `…_55s.png`: văn bản đã chốt hiện trong lúc ghi.
- `E4_sau_khi_dung_dang_nang_cap.png`, `E4_sau_phien_am_lai.png`: sau khi dừng.
- `E4_trang_mau_giong.png`: trang mẫu giọng.
- Ảnh `04a…04d` cũ (29/11, CPU bận) không có chữ. Giữ lại làm bằng chứng cho D2.

**Bằng chứng:**
- Dữ liệu thô: `raw/realtime/E4_*_id9_r*.json` (mọi sự kiện WS, bản nháp, kết quả phiên âm lại).
- `hyp/E4_*_{realtime,upgrade}.txt`.
- Các dòng `E4_*` trong `runs.csv`.
- Cuộc họp 1262–1264 (A01), 1278–1280 (B06), 1281–1283 (B07).

---

## E5 — Tổ chức và khai thác (Mục tiêu 3)

**Phân vai người nói** (B06/B07, đường tệp, preset id1; `logs/E5_diarization.json`, `pyannote.metrics` 4.2.0):

| Mẫu | Số người nói chuẩn / hệ thống | DER collar 0 | DER collar 0,25 s | Miss / FA / Confusion (s, collar 0,25) | Âm tiết gán đúng người nói |
|---|---|---:|---:|---|---:|
| B06 | 2 / 2 | 120,6% | 121,5% | 121,5 / 134,1 / 73,9 (tổng chuẩn 271,3 s) | 51,1% (1.145 cặp) |
| B07 | 2 / 2 | 104,5% | 103,3% | 99,0 / 120,0 / 97,9 (tổng chuẩn 306,7 s) | 50,3% (1.156 cặp) |

- [đo] Hệ thống đếm đúng số người nói (2/2).
- [đo] Phần lớn DER đến từ phát hiện tiếng nói lệch so với mốc chuẩn: chuẩn và hệ thống chỉ trùng 167,6/304,3 s ở B06. Tỉ lệ âm tiết gán đúng xấp xỉ 50%, tức mức đoán ngẫu nhiên với hai người nói.
- [suy luận] Mốc thời gian chuẩn lấy từ nguồn, chưa được kiểm, và có các đoạn chồng nhau, nên một phần DER có thể do bản chuẩn. Dù vậy, tỉ lệ gán người nói khoảng 50% cho thấy phân vai gần như không dùng được trên hội thoại game này.

**Xuất và lưu** (`logs/E5_export_summary_checks.json`; các cuộc họp 1252, 1253, 1254):
- JSON: `/api/transcription/:id` trùng hệt hàng `transcripts` trong CSDL, 3/3.
- DOCX: tải 3/3 tệp; mọi segment đã lưu đều có trong DOCX, đúng thứ tự: 73/73, 249/249, 237/237. Nhãn người nói có mặt trong DOCX.
- Giao diện **chỉ có "Xuất Word"**. JSON chỉ lấy được qua API.

**Tóm tắt** (không chấm chất lượng; chỉ kiểm tóm tắt có tồn tại và trích dẫn hợp lệ):
- Cả 3 cuộc họp đều có tóm tắt (mô hình `enotebook-local`, trạng thái `unverified`).
- Tổng 51 trích dẫn: **51/51** có `segment_index` nằm trong phạm vi; **45/51** có câu trích khớp nguyên văn với segment được trỏ tới; 48/51 khớp mờ ≥ 90.
- Hệ thống tự đánh dấu 1 `unverified_quote` và 2 `rejected_citations`.

---

## E6 — Kiểm thử phần mềm (Chương 4): đang làm

| Mã | Nội dung | Kết quả | Bằng chứng |
|---|---|---|---|
| N1.1 | Giải mã, chuẩn hóa tín hiệu | Đạt | Nhận và xử lý được WAV PCM16, WAV float32 (FLEURS), webm/opus (phiên âm lại), MP3 không ID3 (cuộc họp 1258) |
| N1.2 | VAD, ghép/cắt khung | **Đạt có lỗi** | Log `VAD detected N…, built M chunks` thay đổi theo tham số. Lỗi D1 (đã sửa) và D3 (chưa sửa) |
| N1.3 | Khử nhiễu bật/tắt theo cấu hình | Đạt | Dòng log `Applying audio enhancement` xuất hiện khi và chỉ khi preset bật (cột `gating_log`, mọi lượt) |
| N1.4 | Cổng không lời | Đạt | C01 và C02 cho 0 từ, cả hai phiên bản mã |
| N2.1 | Thời gian thực, chốt bản nháp | **Không đạt** trong điều kiện CPU bận | D2; ảnh 04a/04b |
| N2.2 | Tác vụ tệp bất đồng bộ | Đạt | Hơn 30 lượt qua `/api/meetings/transcribe-async`, chuyển `processing → completed`; ảnh 03a/03b/03c |
| N2.3 | Phiên âm lại sau phiên | Đạt | Cuộc họp 1260 (trình duyệt thật): bản ghi webm được tải lên, `/retranscribe` cho văn bản đầy đủ; ảnh 04c/04d |
| N2.4 | Tiếp nhận và báo lỗi | **Một phần** | Định dạng không hỗ trợ: HTTP 415 kèm thông báo tiếng Việt (đạt). Tệp 211 MB: nginx trả 413 bằng trang HTML, không phải JSON (đạt chặn, thông báo chưa thân thiện). **MP3 có ID3: bị từ chối 415 (không đạt; lỗi D4)**. Log: `logs/E6_N2.4_intake.json` |
| N3.1 | Tổ chức, lưu vết | Đạt | Thư mục tạo, gán, lọc được; lịch sử phiên bản asr→asr→correction. Lỗi nhỏ: sai khóa JSON trả HTTP 500 thay vì 400. `logs/E6_N3.1_N3.4.json` |
| N3.2 | Chỉnh sửa segment | Đạt | Sửa đoạn 0 của cuộc họp 1253: giữ người nói và mốc thời gian, sinh phiên bản #3 (`correction`); DOCX và bản so sánh phiên bản đều phản ánh chỉnh sửa. `logs/E6_N2.4b_N3.2.json` |
| N3.3 | Xuất JSON và DOCX | Đạt (JSON chỉ qua API) | E5 |
| N3.4 | Tìm kiếm toàn văn | Đạt | `/api/search/transcripts?q=Garen` trả đoạn trích kèm mốc thời gian |

Lỗi nhỏ về giao diện: danh sách cuộc họp và lịch sử phiên bản hiển thị giờ **UTC** (sửa lúc 20:05 hiện thành 13:05).

Ảnh chụp (`screenshots/`, 1440×900, Chrome 141 headless, chỉ dữ liệu thử): `01_dang_nhap`, `02_danh_sach_cuoc_hop_thu_muc_EXPB`, `03a/03b/03c_tai_tep_…`, `04a/04b_phien_thoi_gian_thuc_…`, `04c/04d_…phien_am_lai`, `05_trinh_soan_ban_phien_am_nhan_nguoi_noi`, `06_lich_su_phien_ban`, `07_xuat_word_…` (kèm tệp .docx đã tải), `08_tom_tat_co_trich_dan`, `08b_tom_tat_trich_dan_nguon`, `09_cau_hinh_preset_ASR`.

---

## E7 — Thời gian xử lý và tải đồng thời, commit `dc4f4dc`, preset id1, gọi thẳng ASR

Đo ngày 30/11, các dòng kết quả ghi từ 00:54:14 đến 00:57:01, máy rảnh (load 1 phút 1,23–1,75). Dùng đoạn đầu A01 dài 60/300/900 s. Script `scripts/e7_perf.py`, kết quả `logs/E7_perf.json`.

**A. Theo độ dài, một tác vụ mỗi lúc [đo]**

| Độ dài | Thời gian xử lý (3 lượt) | RTF |
|---|---|---|
| 60 s | 3,00 / 2,13 / 1,46 s | 0,050 / 0,035 / 0,024 |
| 300 s | 7,15 / 7,16 / 7,16 s | 0,0238 – 0,0239 |
| 900 s | 25,32 / 25,49 / 25,40 s | 0,0281 – 0,0283 |

- Lượt 60 s đầu chậm hơn hai lượt sau. [suy luận] Do làm nóng sau khi tiến trình ASR vừa xử lý E4.
- Bộ nhớ GPU của tiến trình ASR (`nvidia-smi`, lấy mẫu 0,25 s) giữ **7.282 MiB** ở mọi lượt, lúc rảnh cũng vậy.
  - Đây là bộ nhớ PyTorch đã giữ sẵn. Không thấy tăng theo độ dài tệp hay số tác vụ.
  - [suy luận] Phần tensor dùng thật nằm gọn trong vùng đã giữ.

**B. Tác vụ đồng thời trên tệp 300 s [đo] — DỪNG SỚM DO LỖI D8**

| Số tác vụ đồng thời | Lượt | Kết quả |
|---|---|---|
| 1 | 1, 2 | 7,13 s; 7,19 s; 42 s âm thanh/s |
| 2 | 1 | **1/2 tác vụ lỗi** sau 1,09 s (`Silero VAD lỗi khi chạy … select(): index 1 out of range`). Tác vụ còn lại xong sau 10,91 s. |
| 2 | 2 | **Tiến trình ASR sập** (`malloc(): unsorted double linked list corrupted`). Docker tự khởi động lại lúc 00:57:08. Mất cả 2 tác vụ. |
| 4 | — | Không chạy, để không làm sập dịch vụ dùng chung thêm lần nữa |

- Nguyên nhân [đọc mã]: mọi bộ dò Silero VAD dùng chung **một** mô hình TorchScript có trạng thái (`cohere_asr/vad_utils.py:77`). Hai luồng xử lý (`NUM_WORKERS=2`) gọi nó cùng lúc.
- Chi tiết ở `DEFECTS.md` D8, nhật ký ở `logs/D8_concurrent_vad_crash.txt`.
- **Không có số đo thông lượng hợp lệ cho N ≥ 2.**
- Ghi chú vận hành, không dùng trong luận văn: D8 đã sửa sau đó (`220522c`). Một lần thử 2 và 4 tác vụ đồng thời không còn sập (`DEFECTS.md` D8).
