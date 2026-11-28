# Trạng thái hiện hành — 28/09/2026

Code nền được rà: `ffefd64`, cộng thay đổi local LLM chưa commit. Không gọi một tính năng là production-ready chỉ vì có code.

## Cập nhật 01/10/2026 (phiên trợ lý)

| Việc | Bằng chứng |
|---|---|
| **A1** — tách người nói realtime ra luồng riêng | `latency_ms` p95 **1876ms → 250ms**, p50 198ms → 155ms; chốt câu p50 0,90–1,11s. Ghi chú: các "commit trễ ~10s" trong dữ liệu là mảnh vụn tinh chỉnh (0–1s, vài ký tự), không phải chữ tới muộn — `docs/release-giong-mau-2026-10-01.md` mục 4g |
| **Nhận diện giọng ngoài miền** — bài phát biểu tải từ mạng | Đường tệp: pyannote 0,821 → gán đúng tên; realtime: ECAPA 11/12 dòng đúng; video lời dẫn là phép thử âm hợp lệ (0,12) — mục 4h |
| **A3** — nút "Bổ sung giọng cho ghi âm trực tiếp" (hồ sơ cũ chỉ có pyannote) | E2E: vector bổ sung cosine **0,890** so với vector realtime gốc; nhánh lỗi có thông báo thân thiện — mục 4i |
| **A6** — xoay `JWT_SECRET` (token cũ từng nằm trong log nginx) | Token cũ (còn hạn 70,5 giờ) bị từ chối ở **cả hai tầng** (Go 401, Python `AUTH_FAILED`); token mới chạy đủ luồng realtime; log mới 0 dòng chứa `token=` — `docs/release-a6-xoay-token-2026-10-01.md` |
| **F-W00-05 / F-W00-07** | `.gitattributes` (`* text=auto`, không gây chuẩn hoá hồi tố); `scripts/snapshot-image-digests.sh` + `docs/image-digests-2026-10-01.md` |
| **A5 (W12) — cổng kiểm thư mục chia sẻ** | **18/18 đạt** bằng E2E sống (`scripts/e2e_w12_gate.py`): đường đọc thấy nội dung chia sẻ (gồm tìm kiếm + xuất), đường ghi bị chặn khi chỉ `view`, ngoài phạm vi không lộ tồn tại, nâng/hạ quyền và thu hồi có hiệu lực ngay — `docs/release-w12-cong-2026-10-01.md` |


## Cập nhật 03/10/2026 (phiên trợ lý) — chất lượng tách người nói (DER)

Con số DER đầu tiên của hệ thống: 20 clip VoxConverse (CC-BY-4.0), thước `pyannote.metrics` collar 0,25,
tách giọng của **đường sản phẩm thật** (tạo cuộc họp → tải tệp → chạy → đọc `transcripts.speakers`),
báo đủ ba thành phần. Doc: `docs/der-voxconverse-2026-10-03.md`.

| | DER TB | bỏ sót | báo nhầm | lẫn người |
|---|---|---|---|---|
| Trước vá | 9,6% | 2,7% | 1,7% | 4,4% |
| **Sau vá (đã deploy)** | **7,6%** | 2,7% | 1,4% | 2,5% |

- Con số **28,8%** đo hôm trước **là lỗi đo**: `transcripts.segments` là khung phiên âm ~10 giây nối liền
  phủ kín tệp, không phải lượt nói ⇒ chấm DER trên nó thì mọi khoảng lặng thành "báo nhầm".
- **Thủ phạm thật (đã vá, đã kiểm sống):** đường sản phẩm đưa cho tách giọng audio **đã qua lọc phổ**;
  lọc phổ giúp phiên âm nhưng xoá phần phổ yếu của giọng ⇒ 7,6% → 9,6% và lẫn người gần gấp đôi. Hai
  tuyến gọi tách giọng (bất đồng bộ = đường giao diện, đồng bộ `/transcribe_file`) nay nhận bản **trước**
  lọc phổ; phiên âm vẫn giữ lọc phổ. Phép đo khớp **đúng từng clip** con số của đường sản phẩm trước khi
  vá (20/20) ⇒ bộ đo đã được chứng minh, không phải "đoán rồi gán tội".
- **Chưa được công bố:** 7,6% là 20 clip VÀ có collar; muốn so với con số công bố của pyannote phải chạy
  toàn tập test, không collar. Lỗi tầng ghép chữ theo khung 10 giây (một khung một nhãn) vẫn còn nguyên.
- **Cách báo số đã sửa**: DER trung bình theo clip và ba thành phần gộp theo thời lượng nói là **hai cách
  tổng hợp khác nhau** ⇒ báo thành hai hàng riêng (trước vá: 9,6% / 8,7%; sau vá: 7,6% / 6,6%), không ghép
  lẫn như bản nháp đầu tiên.

### Hai lỗi trả kết quả của `/transcribe_file` — đã vá (`docs/release-transcribe-file-2026-10-03.md`)

| Lỗi | Bằng chứng | Trạng thái |
|---|---|---|
| Nhánh nhiều tệp gọi hàm **không tồn tại** `transcribe_batch` | Live: `POST` 2 tệp ⇒ **500**, log `'CohereASR' object has no attribute 'transcribe_batch'`; `grep "def transcribe_batch"` toàn repo: 0 | ĐÃ VÁ — nhánh nhiều tệp chạy từng tệp như đường một-tệp |
| Khối dựng kết quả nằm **ngoài vòng lặp** (`append` lại nằm trong `if return_segments`) | Máy kiểm bằng AST trên bản HEAD: `append`/`if` đều KHÔNG thuộc vòng lặp | ĐÃ VÁ — kiểm sống **19/19** (trước vá: 500 ở ca nhiều tệp, `return_segments=false` trả rỗng) |

Test chống tái phát `tests/test_transcribe_file_structure.py`: **ĐỎ trên bản cũ**, **ĐẠT 16/16** trên
bản đã vá (đã chạy cả trong container).

### Nhãn người nói BỊA — đã vá (mục 4 của `docs/release-transcribe-file-2026-10-03.md`)

| Chỗ bịa nhãn | Bằng chứng | Trạng thái |
|---|---|---|
| Python: tắt VAD ⇒ tách giọng không chạy nhưng mọi đoạn vẫn mang `SPEAKER_1` | Live: `POST /transcribe_file` (`use_vad_chunking=false`) | ĐÃ VÁ — tách giọng chạy độc lập VAD; hết dữ liệu ⇒ nhãn rỗng |
| Go `mergeSegmentsWithSpeakers`: không có lượt nói ⇒ bịa `SPEAKER_1/2/3…` cho từng đoạn | Code + test cũ khẳng định đúng hành vi bịa | ĐÃ VÁ — nhãn rỗng; test Go đổi kỳ vọng + thêm ca mới |
| Go `renderSpeakerList`: không có nhãn ⇒ bày hai dòng `SPEAKER_1/2` | Code | ĐÃ VÁ — hiện "Chưa có dữ liệu người nói" |

Kèm hai lỗi cùng họ đã sửa: `_nearest_speaker` (Python) và `nearestSpeaker` (Go) **bỏ qua span CHỨA đoạn**
nên đoạn nằm gọn trong lượt của một người vẫn không được gán cho người đó; và cắt chữ **giữa từ**
(`_word_aligned_cuts`: mọi mảnh cắt từ cùng một dãy chỉ số ⇒ ghép lại đúng văn bản gốc).
`tests/test_speaker_split.py` **23/23 ĐẠT**.
**Còn đỏ sẵn (không phải lượt này)**: `go test ./internal/handlers/` có 1 test đỏ trên cả bản HEAD
(`TestASRFormHidesTechnicalTermsUnderAdvanced`, thuộc W10 giao diện).

### Gán chữ theo lượt nói — chia khung ở ranh giới từ (`docs/gan-chu-theo-luot-noi-2026-10-03.md`)

| | Trước | Sau |
|---|---|---|
| Đoạn chứa ≥2 người nói (10 clip, 1.267 đoạn) — **thước BIÊN ĐOẠN** | 26,2% | **0,1%** |
| Thời gian trong đoạn thuộc người "thiểu số" | 9,5% | **0,1%** |
| Bảo toàn chữ (3 clip, 7.367 từ) | — | **thiếu 0,00% · thêm 0,00%** |
| **Từ gán ĐÚNG NGƯỜI** (nhãn độc lập: lượt nói tham chiếu VoxConverse + canh chỉnh CTC; 3 clip, 5.614 từ) | 81,9% (quy tắc cũ) | **94,7%** |

**PILOT canh chỉnh CTC (10 clip, 19.118 từ) — đã chạy, KHÔNG đưa vào đường ống**: nhánh CTC cho **95,9%**,
cách hiện tại cũng **95,9%**; CTC chỉ **đổi nhãn 16 từ (0,1%)**. Cải thiện +0,05 điểm trong khi phải thêm
một mô hình thứ hai (2,4 GB VRAM) ⇒ **không đáng**. Đáng giá hơn: hai cách **đồng ý 99,9%** ⇒ phần sai còn
lại (~4,1%) là do **chất lượng tách giọng**, không phải do cách chia chữ. Chi tiết mục 9 của
`docs/gan-chu-theo-luot-noi-2026-10-03.md`.

**THƯỚC ĐỘC LẬP AMI (mục 10)** — 3 cuộc họp AMI, **17.367 từ có nhãn TAY cả mốc từ lẫn người** (không dùng
bộ canh chỉnh của mình để chấm): **sản phẩm 90,0%** · quy tắc cũ 84,3% · sót 0,6% · **5,9% từ bị mốc đoạn
cắt giữa từ**. ⇒ Con số 95,9% đo trên VoxConverse là **lạc quan**; mức tham khảo cho audio họp là **90,0%**.
Nhánh CTC đo lại trên AMI: 89,3% → **89,4%** (+0,1 điểm) ⇒ **cùng kết luận: không đưa vào**.

Go nay chia khung tại ranh giới người nói, cắt chữ ở **ranh giới từ** (`splitChunkTextBySpeakerTurns` +
`wordAlignedCuts`), không phiên âm lại nên **không thêm chi phí**.
**Cách hiểu đúng:** "0,1% đoạn chứa nhiều người nói" là **thước biên đoạn**, KHÔNG phải "0,1% chữ gán sai" —
độ chính xác gán chữ phải đo riêng bằng nhãn độc lập, và đo ra **94,7%** (còn ~5,3% sai vì chữ trong khung
vẫn chia **theo tỷ lệ thời gian**; tốc độ nói hai người trong cùng khung chênh trung vị 1,26 lần, lớn nhất
6,00 lần). Mốc từ KHÔNG tồn tại ở đường ASR hiện tại (Cohere processor không hỗ trợ; `return_words=true`
trả rỗng) — đây là chỗ sửa lại kết luận của lượt trước. Hướng "cắt audio rồi phiên âm lại theo lượt" đã
**thử và loại**: mất **16,3% số từ**, 3/8 khung mất khối ≥5 từ liền (không so trực tiếp với 9,5% thời gian —
khác mẫu số). `transcripts.text` chứa nhãn `SPEAKER_xx` **là chủ ý**
(`formatSegmentsAsReadableTranscriptWithNames`); kiểm bảo toàn từ phải dùng `segments[].text`.



### Nhóm 2 — cùng audio, hai đường (realtime vs tải tệp) — ĐÃ ĐO

Doc: `docs/realtime-vs-tep-cung-audio-2026-10-03.md` (5 mẫu, phát 1× qua tuyến Go, `UPGRADE=1` để chạy lại
trên chính audio đó, thước `tests/test_metrics.py`).

| | REALTIME (1×) | ĐƯỜNG TỆP | cách nhau |
|---|---|---|---|
| WER — **đã bỏ nhãn người nói** | **24,95%** | **7,72%** | **17,2 điểm** |
| WER — khi chưa bỏ nhãn | 33,07% | 12,27% | (nhãn phồng **8,12 điểm**) |
| Kiểu lỗi | thay 3,2% · bỏ 2,5% · **thêm 16,2%** | thay 3,2% · bỏ 1,2% · thêm 2,1% | |

- **Thay từ giống hệt nhau (3,2% cả hai)** ⇒ mô hình nghe ra đúng chừng đó từ; toàn bộ chênh lệch nằm ở
  **THÊM TỪ** — mảnh lặp có biến thể và nhãn lẫn vào câu (`"kiểm thử a càng kiểm thử a"`,
  `"speaker_1 bí thư speaker_1"`).
- **Đã loại bằng số** hai giả thuyết: không mất đuôi/hàng đợi (độ phủ 5 phần đầu→cuối **phẳng**), không phải
  khử trùng lặp kém hơn (n-gram lặp trong biên bản: realtime 2,1% so với đường tệp 3,3%).
- **Còn lại của nhóm 2**: chưa có điểm ghi văn bản theo TỪNG TẦNG (thô từng khung → sau khử trùng lặp → sau
  hậu xử lý → bản chốt) ⇒ phải thêm công tắc chẩn đoán trong mã rồi mới A/B từng thay đổi được.
- Quy tắc đã kiểm lại lần nữa: **chấm WER đường realtime PHẢI bỏ nhãn người nói trước** (nếu không thì phồng
  8–11 điểm).

### Nhóm 3 — biên phiên và kết thúc — ĐÃ ĐO, KHÔNG thấy lỗi biên

Doc: `docs/bien-phien-va-ket-thuc-2026-10-03.md` · bộ kiểm `scripts/rt_bien_phien.py` (5 ca dựng từ lời nói
THẬT, phát 1×, chạy lại chính tệp đó bằng đường tệp để so hai đường trên cùng audio).

| điều cần kiểm | kết quả |
|---|---|
| Mất câu cuối / không flush khi bấm Dừng | **Không thấy**: biên bản realtime kết ở **92–100%** biên bản đường tệp ở cả 5 ca |
| Đuôi im lặng 0,5s có cần không | **Không đổi gì**: c1 so với c2 đều 194/194 từ, cùng đoạn thiếu ở 35% |
| Kích thước gói 0,02 / 0,1 / 0,5s | **Không phải đòn bẩy**: 181 so với 194 so với 267 từ — trong mức dao động giữa hai lượt |
| Câu LẶP THẬT có bị dedup xoá nhầm | **KHÔNG**: cả hai đường đều giữ lần lặp (RT 23, TP 31 lần lặp 6-gram / 101 từ) |
| Nói liên tục vượt trần khung (57s, gói 0,5s) | Không mất ở biên; phủ **cao nhất** 83,8% |

- **Điểm yếu vẫn ở GIỮA phiên**: mỗi ca có một đoạn **10–17 từ** của đường tệp không có trong biên bản
  realtime, ở vị trí 18–73% ⇒ khớp nhóm 2 (realtime **thêm từ**, không mất dữ liệu ở biên).
- **Chưa phủ**: phiên RẤT dài + gián đoạn kết nối + nhiều phiên đồng thời (nhóm 6); audio không lời (nhóm 4).
- Lưu ý cách đọc: phép "n từ cuối" khớp **chuỗi tuyệt đối** nên "KHÔNG" = nhận khác, chưa chắc mất
  (`hoang` so với `khoang`). Chuẩn đối chiếu là chính đường tệp, KHÔNG phải bản ghi tay.

### Nhóm 1 — nhận chữ tiếng Việt trên FLEURS (audio + bản chép chuẩn) — ĐÃ ĐO

Doc: `docs/nhan-chu-tieng-viet-fleurs-2026-10-03.md` · bộ chấm `scripts/fleurs_cham.py` (200 câu FLEURS
`vi_vn`, 2.562 giây, gọi thẳng dịch vụ ASR với ĐÚNG bộ tham số đường tệp; thước `tests/test_metrics.py` + CER
giữ dấu). ⚠ FLEURS là **lời đọc**, phải báo riêng, KHÔNG trộn với số trên audio họp.

| biến thể (200 câu) | WER gộp theo từ | CER (giữ dấu) | lỗi DẤU | số MẤT HẲN | tên riêng hụt |
|---|---|---|---|---|---|
| **A. cấu hình id=10** | 9,75% (thay 6,91 · bỏ 0,37 · thêm 2,46) | 5,60% | 43 | **2/131** | 91/415 |
| B. **+ lọc phổ** | **9,02%** | **5,25%** | **32** | 4/131 | 90/415 |
| C. tắt tách giọng | 9,75% (y hệt A) | 5,60% | 43 | 2/131 | 91/415 |
| D. + hậu xử lý tourmii | 9,33% | 5,43% | 41 | — | 98/415 |

- **Lỗi đáng sửa nhất**: (1) **tên riêng nước ngoài** hụt 91/415 (`Springboks`, `Catalunya`, `Dundee`) ⇒ đúng
  chỗ dùng `phrase_list`; (2) **lỗi dấu** 43 lần (7,1% tổng lỗi: `muốn → muon`, `khóa → khoa`). Từ phủ định:
  0/10 sai. **Nhóm SỐ KHÔNG phải điểm yếu**: 131 token số thì 108 khớp nguyên + 21 đọc khác cách đọc +
  **2 mất hẳn** — con số thô "23/130 sai" là **SAI** (khác định dạng đọc); quy tắc: chấm nhóm số phải chấp
  nhận mọi cách đọc, so thô là đếm oan (`scripts/fleurs_nhom_so.py`).
- **Tắt tách giọng ra số y hệt** ⇒ phép đo tất định giữa hai lượt, và tách giọng không ảnh hưởng audio 1 người.
- **Chi phí**: 6,6× thời gian thực (lô 10 tệp; 40 giây cho 200 tệp) ⇒ **chạy thường xuyên được**.
- **Đường realtime trên cùng bộ (12 câu, 1×)**: **47,54%** (bỏ nhãn) so với 10,05% TB câu của đường tệp;
  biên bản realtime **130% số từ** tham chiếu, **thêm 33,0%** · thay 8,5% · bỏ 3,4% ⇒ lần thứ hai (sau nhóm 2)
  cùng chỉ về **khâu chốt câu/khử trùng lặp**, không phải mô hình nghe kém.

### Nhóm 4 — audio khó + KHÔNG CÓ LỜI — ĐÃ ĐO (có phát hiện đáng sửa)

Doc: `docs/audio-kho-va-khong-loi-2026-10-03.md` · bộ kiểm `scripts/nhom4_audio_kho.py`. (Nhiễu/SNR/mic xa đã
đo 01/10 — sạch 6,33% → SNR5 11,58%, mic xa +0,59 điểm — không lặp lại.)

| điều kiện (60s, tham chiếu **0 từ**) | ĐƯỜNG TỆP | REALTIME (1×) |
|---|---|---|
| **im lặng hoàn toàn** | **116 từ/phút** | **0** |
| **tiếng quạt** (tổng hợp) | **64 từ/phút** | **0** |
| **nhạc không lời** (tổng hợp) | **61 từ/phút** | 27 từ/phút |

- ⚠ **Phát hiện đáng sửa: đường TỆP bịa chữ trên audio không có tiếng nói (116 từ/phút khi im lặng), biên
  bản không có dấu hiệu gì để người đọc biết đó là chữ bịa.** Đường **realtime KHÔNG bịa** trên im lặng/tiếng
  quạt ⇒ **cơ chế VAD-chốt-câu của realtime đã chặn được, đường tệp thì chưa**. Hướng sửa: đừng giải mã khung
  mà VAD không thấy tiếng nói, hoặc áp luật "không tiếng nói ⇒ không chữ" cho đường tệp.
- **Sample rate/kênh: ĐỦ 8k–48k, mono và stereo cho ra bản chép GIỐNG HỆT** (0,00% WER, 8/8 biến thể).
- **Vang gần như không ảnh hưởng**: sạch 9,78% → RT60 0,4s 9,80% → RT60 1,0s 10,28% (8 câu).
- **Bản nhỏ tiếng không suy giảm**: 0 dB 9,78% · −12 dB 9,78% · −24 dB 6,91% · −36 dB 7,70% (8 câu; chênh lệch
  nhỏ hơn ~1,5 điểm nằm trong dải nhiễu, ĐỪNG kết luận là "tốt hơn").
- Mục A **không phải WER** (tham chiếu 0 từ) — gọi đúng tên **từ bịa/phút**. Tiếng quạt/nhạc/vang ở đây là
  audio **tổng hợp**, dùng để tìm lỗi, không thay audio thật.

### Bản vá 1 + 2 + 3 (04/10/2026) — audio không lời, tham số, ghi vết tầng

- **Bản vá 1 (đã deploy)**: `transcribe_vad_chunked` KHÔNG còn tự tạo span phủ cả tệp khi VAD không thấy lời;
  VAD hỏng ⇒ `VADUnavailableError` (HTTP 503 `VAD_UNAVAILABLE`), không âm thầm giải mã. Cổng chạy TRƯỚC mọi
  nhánh sinh chữ ở cả sync/async, bật/tắt VAD, một/nhiều tệp; tắt bằng `ENOTEBOOK_NO_SPEECH_GATE=0`.
  Kết quả sống: im lặng/quạt/nhạc **116/64/61 → 0/0/0 từ mỗi phút**; qua tuyến Go: biên bản rỗng, trạng thái
  `completed`. Test: `tests/test_vad_no_speech_gate.py` (8), `tests/test_file_no_speech_api.py` (9).
- **Bản vá 2 (đã deploy)**: `/transcribe_file` nay nhận + truyền `vad_threshold`, `min_chunk_size`; ghi cấu
  hình hiệu lực ra nhật ký. ⚠ **Hệ quả đo được**: giá trị `min_chunk_size=0,6` trong cấu hình (id 7/9/10) kém
  `3,5` (mặc định tiến trình) đúng **1,91 điểm** trên 200 câu FLEURS (11,69% so với 9,78%), lặp lại giống
  hệt từng con số; trước bản vá giá trị này VÔ HẠI vì bị bỏ qua. `vad_threshold` chỉ chênh 0,19 điểm
  (0,25 so với 0,38). ⇒ Phải rà lại cấu hình người dùng sau khi vá tham số.
- **Bản vá 3 (đã deploy, công tắc TẮT)**: ghi vết từng tầng realtime — xem tài liệu
  `docs/ban-va-3-ghi-vet-tang-realtime-2026-10-04.md`; kết luận: dedup/hậu xử lý/commit **không** thêm chữ,
  chữ thừa ở **đầu ra mô hình**, và phần chênh trong CSDL là **nhãn `Người nói:`** (lỗi phép đo cần sửa).

## Tổng kết 28/09/2026 — tạm dừng công việc

Ba lát cắt đã XONG, có bằng chứng sống, đã deploy và đã push (`b5eb313`, `e0e7c20`, `11389e8`):

| Việc | Bằng chứng |
|---|---|
| Vá "vỡ bố cục" trang chủ — bảng cuộc họp mất `<tr>/<td>` vì phản hồi mở đầu bằng `<div hx-swap-oob>` (bẫy HTMX 1.9: chọn ngữ cảnh parse theo THẺ ĐẦU TIÊN) | `docs/release-dashboard-table-fix-2026-09-28.md`; DOM thật: 10 dòng × 5 ô, console sạch |
| W06 phần còn lại — banner lỗi AI hiện mã + hướng dẫn; 8 chỗ lỗi thô nối vào ma trận lỗi; lỗi OCR do thiếu năng lực ảnh = `ai_capability_unsupported`; bước sửa ASR đi qua đúng MỘT lượt sửa | `docs/release-w06c-2026-09-28.md`; `go test ./...` 5/5; live 20/20 (`evidence/w06/`) |
| W08 phần giao diện — trích dẫn bấm được tới đúng đoạn + phát audio từ mốc thời gian; cờ "cần xem lại"; dòng phiên bản/trạng thái kiểm; biên bản cũ nói rõ là cũ | `docs/release-w08-ui-2026-09-28.md`; live 22/22, gồm cross-check mọi chỉ số đoạn trong trích dẫn đều tồn tại trên trang chi tiết (`evidence/w08/`) |

**ĐÃ XONG và đã deploy — nút tự đánh dấu "đã kiểm" cho biên bản** (`df9413b`, doc
`docs/release-w08-review-toggle-2026-09-28.md`): `POST /api/meetings/:id/summary/review`, một hành
động duy nhất của người đọc (KHÔNG phải chuỗi phê duyệt). **Từ chối đánh dấu khi bản ghi đã đổi phiên
bản** (`ErrSummaryStale`) vì "đã kiểm" cho biên bản đọc bản ghi cũ là xác nhận nội dung không còn tồn
tại; quyền sửa và không tồn tại CÙNG trả 404; idempotent; nút gửi giá trị đích danh. Kiểm sống
**15/15 ĐÚNG** (`evidence/w08/live-review-toggle.txt`) gồm đọc lại CSDL để chứng minh có ghi thật và
dọn về nguyên trạng trong `finally`. Ca "bản ghi đã đổi phiên bản" **chỉ có test đơn vị** — kiểm sống
đòi sửa bản ghi thật, mà dự án cấm sửa dữ liệu thật để QA.

Máy chủ đang chạy bản có nút đánh dấu (`df9413b`): backend Up, `/health` 200. Không còn trạng thái
trung gian nào giữa mã trên đĩa và mã đã phát hành.

**W08 — HẾT VIỆC.** Năm mục còn lại đều xong và đã deploy: giao diện trích dẫn
(`release-w08-ui-2026-09-28.md`), nút đánh dấu đã kiểm (`release-w08-review-toggle-2026-09-28.md`, sống
15/15), xuất .docx kèm xuất xứ (`release-w08-export-2026-09-28.md`, sống 11/11), đối chiếu ngữ nghĩa
(`release-w08-semantic-2026-09-28.md`), và **lịch sử/so sánh phiên bản bản ghi**
(`release-w08-diff-2026-09-28.md`) — mục từng bị chặn vì bảng `transcript_revisions` không lưu nội dung;
nay mỗi phiên bản lưu ảnh chụp nội dung (không hồi tố hàng cũ), so sánh theo dòng + tô sáng mức từ.
Phép kiểm sống của mục này **tự tìm ra một lỗi thật** (sửa văn bản tài liệu chỉ đổi `Text`, ảnh chụp cũ
chỉ lấy từ đoạn nên diff báo "không đổi") — đã sửa, thêm test chặn và deploy lại.

**STT realtime — đã sửa, đã đo, đã deploy** (`86b5819`, doc `release-rt-chunk-boundaries-2026-09-28.md`):
bộ chia khung của luồng streaming cắt khung theo ĐỒNG HỒ (6,0s) bất kể chỗ cắt rơi vào đâu, còn phần
"phát hiện khoảng lặng" là **mã chết** (chỉ được gọi khi đã có tiếng nói, mà hàm duyệt từ cuối danh
sách nên luôn trả `False`). Nay chỉ cắt ở điểm an toàn (đuôi buffer đã im lặng thật, hoặc chạm trần
cứng), cửa sổ trượt chỉ bỏ phần audio đã kiểm và chắc chắn im lặng, mốc thời gian dùng trục tuyệt đối
của phiên. Đo trên máy chủ (mẫu 3 · 73,0 giây · tham chiếu 287 từ): độ phủ **57,1% → 92,0%**, lặp lại
y hệt ba lần chạy; đường tệp giữ 97,2%; test **31/31** và bộ test mới **đỏ 5/6 trên mã cũ**. Cấu hình
realtime id=9 đã tắt `use_postprocess` (đo được tốn ~3,5 điểm WER) — **có sự cố khi áp và đã khôi phục**:
lượt ghi đầu tiên gửi sai kiểu thân request nên dịch vụ áp giá trị mặc định, làm hỏng 8 ô; phép đọc
lại bắt được ngay và đã trả về đúng giá trị gốc (8/8 ô), không ô nào khác bị đổi.

**Bộ đo 30 mẫu đã được sửa cho gửi ĐÚNG cấu hình production** (`scripts/stt_quality_bench.py`): bỏ
các preset cũ/sai, và ghi rõ `use_enhancement` là giá trị SUY RA
(`EffectiveFileEnhancement() = UseEnhancement || UseSpectralGating`), **không** phải cột CSDL. Chép
sai đúng một trường này làm phép đo báo WER **10,10%** và tưởng hệ thống suy giảm 2,5 điểm; sửa đúng
thì đo được **7,85%** (22.594 từ) — ngang mốc 7,59% (22.580 từ). A/B `min_chunk_size` trên 30 mẫu
(mở/gộp khung): **30/30 bản ghi giống hệt từng byte**, nhật ký 0 lần gộp ⇒ trung tính, giữ lại vì
sửa một tham số chết. Bài học: khi phép đo báo chất lượng tụt, **kiểm bộ tham số của bộ đo TRƯỚC**
khi kết luận về sản phẩm.

**Đo nốt hai mảnh còn trống (28/09 tối)**: bật nhường VRAM (tạm dừng ASR + LLM tóm tắt local):
(1) **WER realtime trên cả 30 mẫu** — bản CŨ **37,76%** → bản MỚI **24,56%**, tốt hơn ở **30/30 mẫu**
(số tuyệt đối là cận trên bi quan vì bộ đo chưa áp khử trùng lặp như adapter thật);
(2) **đường tệp trên bản ghi dài hơn 350s** — nối bản ghi thành 673,2s và 907,6s: WER **5,00%** và
**4,17%**, nội dung hai bên mối nối nguyên vẹn ⇒ không suy giảm khi dài gấp 2–2,6 lần;
(3) **số của ĐƯỜNG PRODUCTION thật (bất đồng bộ) cả 30 mẫu: 7,59%** (22.580 từ) — khớp mốc, xác nhận
mốc được đo trên đúng đường hệ thống dùng (bộ đo chuẩn đi đường đồng bộ, lệch 0,25 điểm, trừ mẫu 30
đồng bộ 10,8% vs bất đồng bộ 2,4%).

**Sửa lỗi MẤT AUDIO ở trần khung + số realtime thật + cấu hình người dùng (29/09)** — doc
`release-tran-khung-2026-09-29.md`: (1) quét tham số realtime thấy bất thường ⇒ truy ra **lỗi mất
audio âm thầm** ở bộ chia khung: thời lượng khung tính ra `10.800000000000004` lớn hơn trần
`10.800000000000001` (lệch **3,6e-15** — sai số số thực nhị phân) ⇒ khung ĐÚNG BẰNG trần bị **từ chối
247 lần** ⇒ van an toàn xoá buffer **19 lần, mất ~228s/347,8s** (chỉ phủ 36,5%) mà **không báo gì**;
đã vá (hằng dung sai + chốt thời lượng theo SỐ MẪU + van an toàn log mức `warning`), test **đỏ-trước /
đạt-sau**, chẩn đoán lại mẫu 30: **37 khung · phủ 109,8% · 0 lần bỏ audio**, đã deploy và chạy thử 1 mẫu
qua dịch vụ = 603 từ (đúng bằng tham chiếu); (2) **số realtime thật khi mô phỏng ĐÚNG khử trùng lặp:
11,4–13,1%** — bộ đo cũ ghép thô nên từ chèn thổi phồng gần gấp đôi (24,56% → 13,08%); cấu hình
realtime user `test` đang dùng (1,2s/0,4s) = **12,56%**, sát nhóm tốt nhất và độ trễ thấp nhất ⇒ giữ
nguyên; (3) **cấu hình xử lý tệp của user `test` gần gấp đôi tỷ lệ lỗi** — 14,58% so với production
7,59% (tắt lọc phổ + bật phục hồi dấu câu ≈ 5,9 điểm; khung 1,2s chỉ ≈ 1,1 điểm) — đã sửa về bộ giá
trị production (sao lưu CSDL + đọc lại 8/8 ô); cấu hình id=6 "Chất lượng cao + Speaker" **đã sửa nốt**
về cùng bộ giá trị (giữ tách người nói) — cả ba cấu hình dùng được của user `test` nay ở nhóm tốt nhất.

**Đo độ trễ realtime + bộ nhớ theo phiên (01/10 — hai mục P1 luận văn)** — doc
`release-do-tre-2026-10-01.md`: client WebSocket THẬT phát audio theo **nhịp thực** (không mô phỏng),
541 giây audio · 68 lần chốt câu ⇒ **độ trễ chốt câu p50 0,83s · p95 1,75s · p99 2,08s** (máy chủ báo
riêng phần giải mã: p50 146ms · p95 247ms); nhịp chốt ~8s trên các mẫu không có lặng (cắt ở trần 9,0s),
còn bản ghi có lặng thì cắt sớm 1,5–2,5s. Bộ nhớ: mở dần **1 → 12 phiên** — VRAM (18.009 MB) và RSS
(5.512,5 MB) **không đổi**, phiên thứ 13 bị từ chối `SESSION_LIMIT` ⇒ **giới hạn mở rộng phiên là trần
cứng 12 phiên, không phải bộ nhớ**. Cạm bẫy ghi lại: bộ dữ liệu có **file 48 kHz** (phải hạ tần số
trước khi xử lý — mẫu 29 làm hỏng cả một lượt đo).

**W00 tồn đọng:** F-W00-03 **đã xử lý** (kiểm sống 16/16 — máy chủ tự khai bản mã + mức lược đồ CSDL).
F-W00-04 **đã xử lý** (ba dịch vụ nay có healthcheck, kiểm sống 15/15). F-W00-05 và F-W00-07 **đã xử lý
01/10** (`.gitattributes` `* text=auto` không gây chuẩn hoá hồi tố; script ghim mã ảnh + digest mỗi lần
phát hành). Cùng ngày: **xoay `JWT_SECRET`** vì token cũ từng nằm trong log nginx (token cũ bị từ chối ở
cả tầng Go lẫn Python) — xem `release-a6-xoay-token-2026-10-01.md`. F-W00-02 giữ nguyên theo ràng buộc.

**W05 chi tiết:** `limit_req` ở nginx **đã làm** (`release-w05b-health-limits-2026-09-28.md` — trần chống
quấy phá khoá theo địa chỉ kết nối, ngưỡng rộng vì nhiều người có thể dùng chung một NAT; dội đồng thời
600 yêu cầu thấy 429 của nginx, 30 lượt bình thường không bị chặn, tự hồi phục sau 15 giây). **Cố ý
KHÔNG làm, có lý do ghi rõ trong doc:** Redis (một bản sao — điều kiện phải làm ghi kèm) và hạn mức
riêng theo đơn vị (việc cô lập đã có nhờ khoá theo người dùng + đơn vị; ngưỡng riêng là tính năng sản
phẩm chưa có yêu cầu).

**Cần người/thiết bị (không xong bằng mã nguồn):** W10 hai việc bàn phím/zoom 200% — **hiện chặn vì
trình duyệt/CDP đã tắt**, cần `/browser connect` hoặc người ngồi trước màn hình; W11 phiên dài +
mất mạng/crash/đổi mic; W13 corpus có nhãn + 20 ca biên bản đáp án; W14 cài trên máy sạch đã chặn Internet.

## Mức bằng chứng

**Live:** kiểm tra server theo ngày/phạm vi. **Code:** có implementation. **Historical test:** phép thử trong báo cáo trước. **Unverified/Proposed:** chưa kiểm chứng hoặc mới đề xuất.

| Nhóm | Trạng thái | Bằng chứng và phần còn thiếu |
|---|---|---|
| Workspace teal | Live | 7 màn hình desktop/mobile mở được; không page error/tràn ngang toàn trang; còn deep link, filter và nút nhỏ |
| Chi tiết / Play | Live + historical test | Không còn lỗi format; hàm Play có định nghĩa; kiểm thử phát/seek trước đó trong web smoke |
| ASR hoàn thành nền | Code + historical test | Worker reconcile, task persistence và retry đã có; chưa load test |
| Pause/resume, phục hồi | Code | Đã có; cần test dài, crash/sleep/quota/browser matrix |
| Note timestamp, templates | Code + historical test | Đã có models/services/routes/UI, không còn là mục chưa triển khai |
| Summary/correction/citation | Live ngắn + Code | Summary local thành công; còn schema contract và quote/revision validation |
| FTS/chat nhiều cuộc họp | Code + historical test | Có backfill và chat có căn cứ; chưa benchmark corpus lớn |
| Action items | Code + Live | Có Done; **người phụ trách/hạn nay CÓ KIỂU** (`assignee_id`, `due_at` + múi giờ, `*_source` ai/human/legacy/unknown; chuỗi cũ chỉ hiển thị `legacy`, không đoán ngày) — test đơn vị trong `action_item_typed_test.go`/`action_item_ui_test.go`; còn: đồng bộ xóa/tạo lại |
| Thư mục chia sẻ & phạm vi (W12) | Live + gate | `view` = đọc (danh sách/chi tiết/biên bản/tìm kiếm/chat/xuất); `edit` = ghi vào cuộc họp bên trong; đổi tên thư mục chỉ chủ sở hữu; thu hồi hiệu lực ngay; **cổng E2E 18/18** — `docs/release-w12-cong-2026-10-01.md` |
| User/org/role | Code + Live | Bulk-delete thiếu kiểm tra từng meeting; mật khẩu bootstrap cần thay trước bàn giao |
| Local LLM Ubuntu | Live | Pin image/model; health/test provider sau khoảng 36 giờ; QA221/222 đã dọn |
| Air-gap toàn hệ thống | Unverified | Chỉ LLM được thử restart không mạng; chưa diễn tập bundle/cold start/restore toàn stack |
| Kubernetes | Sample | Manifest ASR chưa là bộ triển khai toàn sản phẩm |
| Docker cache | Code | Không thấy ép Docker build no-cache; pip no-cache-dir không tắt cache layer |
| SLO/chất lượng ASR | Target/Unverified | Chưa có số đo mới đủ để cam kết SLA |

## Ưu tiên và nguồn

**Community Standard:** sửa authorization/bootstrap, delete lifecycle và action-item transaction trước schema/citation/fallback và UX. Chưa đánh dấu các cải tiến hoàn tất.

- [Audit và finding IDs](product-review-2026-09-27.md)
- [Bằng chứng live](product-review-2026-09-27-evidence.json)
- [So sánh Notta/NoteX](competitor-comparison-2026-09-27.md)
- [Roadmap và acceptance](improvement-roadmap-2026-09-27.md)
- [Local LLM và rollback](ubuntu-local-llm-2026-09-26.md)
- [Web smoke 25/09](deployment-web-check-2026-09-25.md)
- [SLO](SLO.md), [mục lục](README.md)

Báo cáo cũ giữ kết luận tại thời điểm viết. Câu “chưa deploy” trong hardening 25/09 không phủ định evidence deploy sau đó.
