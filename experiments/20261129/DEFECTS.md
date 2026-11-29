# Lỗi phần mềm phát hiện trong lúc đo (chưa sửa trên bản đang đo)

Bản đang đo: commit `a759c31` (phần ASR trùng tag `thesis-20261130` = `06179e6`). Không sửa mã nào của dịch vụ: sửa phần ASR cần build lại và khởi động lại `cohere-asr-v2`, việc này cần học viên đồng ý.

## D1 — Gộp lùi khung cuối bỏ qua trần độ dài và khoảng lặng (đường tệp)

- Vị trí: `cohere_asr/cohere_backend.py:700-703`, hàm `_merge_short_chunks`.
- Hiện tượng [đã đo]: C03 (clip 1,644 s + 25 s lặng + clip 1,644 s), preset id1 (`min_chunk_size` 3,5 s). Log ASR: `Saved last chunk: 26.4s - 28.3s (1.9s)`, `Merged chunks shorter than 3.5s: 2 -> 1`. Kết quả chỉ có một câu: "Này nó hiện ra ba biểu đồ này." (chuẩn có 2 câu, 20 âm tiết; H=8, D=12). Bằng chứng: `logs/E1_id1_C_C03.json`, `hyp/E1_id1_C_C03.txt`.
- Nguyên nhân [đọc mã]: vòng gộp xuôi có kiểm `next_end - start > cap` (cap = 1,5 × `chunk_size` = 15 s) nên không gộp hai khung 0–1,6 s và 26,4–28,3 s. Sau vòng lặp, khung cuối vẫn ngắn hơn `min_chunk_s` nên bị gộp lùi vô điều kiện: `merged[-2] = (merged[-2][0], merged[-1][1])`. Bước này không kiểm `cap` và không kiểm khoảng lặng giữa hai khung. Kết quả là một khung 0–28,3 s, trong đó có 25 s im lặng, được đưa vào mô hình.
- Phạm vi ảnh hưởng [suy luận]: chỉ xảy ra với khung **cuối** của mỗi tệp. Khung này phải ngắn hơn `min_chunk_size`, và khung trước nó phải nằm xa. Vòng gộp xuôi cũng không kiểm khoảng lặng, nhưng có trần 15 s nên một khung tối đa chứa được 15 s âm thanh có khoảng lặng dài bên trong.
- Hướng sửa đề xuất (chưa làm): ở bước gộp lùi, chỉ gộp khi `merged[-1][1] - merged[-2][0] <= cap`. Có thể thêm điều kiện khoảng lặng giữa hai khung không vượt một ngưỡng (ví dụ `silence_threshold`×k).

**Trạng thái D1 (cập nhật 29/11 07:52):** ĐÃ SỬA theo đồng ý của học viên.
- Commit `dc4f4dc` (đã push). Thêm kiểm `(merged[-1][1] - merged[-2][0]) <= cap` ở bước gộp lùi.
- Thêm `tests/test_merge_short_chunks_cap.py`: đạt 3/3 với mã mới; ca C03 trượt với mã cũ, cho ra `[(0.0, 28.3)]`.
- Image cũ giữ lại với tag `cohere-asr:v2.0.0-pre-d1-a759c31` để quay lui. Image mới `sha256:5e012ba2…`.
- Chỉ tạo lại `cohere-asr-v2` (`docker compose up -d --no-deps cohere-asr`), lúc 07:51:36–07:52:24. Log ở `logs/d1_restart.log`.
- Kiểm lại: C03 nay có 2 khung, ra đủ 2 câu (`hyp/E1f_id1_C_C03.txt`).
- Mọi lượt đường tệp đang được chạy lại trên bản này với tiền tố `E0f_`, `E1f_`, `E2f_`, `E2ftest_`, `E3f_`.

## D2 — Đường thời gian thực: VAD chạy trên CPU, đồng bộ trong vòng sự kiện; khi CPU bận, phiên bị ngắt

- Hiện tượng [đã đo, 29/11 07:53–07:58]. Client E4 gửi A01 60 s ở tốc độ 1×, preset id9. Python STT tạo khung chậm hơn thời gian thực: khung 2–10 s được tạo sau 29–38 s; sau 60 s âm thanh mới tới khung 32–40 s. Hai phiên dùng khung 128 mẫu (đúng như trình duyệt) bị backend ghi `Python STT closed: websocket: close 1011 (internal server error): keepalive ping timeout` sau khoảng 42–47 s. Bản nháp rỗng.
- Hồ sơ [đã đo, `logs/E4_pyspy_dump.txt`]: luồng chính của ASR nằm ở `check_speech` → `get_speech_probability` → `speech_prob_series` (`cohere_asr/vad_utils.py:234`). Đây là Silero VAD chạy trên CPU, mỗi khung 512 mẫu một lần gọi torch, được gọi đồng bộ từ `insert_audio` trong vòng sự kiện. Tiến trình ASR dùng khoảng 1.400% CPU trong khi GPU 0%. torch dùng 20 luồng.
- Điều kiện lúc đo [đã đo]: từ 07:40, một tiến trình `rg --files` của Cursor server (PID 363068, không thuộc thực nghiệm) quét toàn bộ `/`, chiếm khoảng 1.170% CPU, load average khoảng 22–26.
- [suy luận] Vòng sự kiện bị VAD chặn nên không đọc kịp khung pong. Kết nối Go↔Python vì thế bị đóng do timeout ping. Lỗi lộ ra khi CPU bị tranh chấp; chưa xác định khi máy rảnh có xảy ra không. Hướng sửa (chưa làm): chạy VAD trong `asyncio.to_thread`, hoặc giới hạn `torch.set_num_threads` cho VAD, hoặc dùng Silero theo kiểu streaming thay vì chạy lại cả cửa sổ 1,5 s.

## D3 — Bộ ghép khung đường tệp không cắt đoạn VAD dài hơn `chunk_size`

- Vị trí [đọc mã]: `cohere_asr/cohere_backend.py`, `_build_chunks_from_vad`. Hàm chỉ tách khung **giữa** các đoạn VAD (khi `gap > silence_threshold` hoặc `potential_duration >= chunk_size`). Một đoạn VAD đơn lẻ dài hơn `chunk_size` trở nguyên thành một khung, nên `chunk_size` không phải trần thật.
- Hiện tượng [đã đo, commit `dc4f4dc`]. Preset id15 (`vad_threshold` 0,20; khử nhiễu tắt; `min_chunk_size` 5,0) trên A01 312,7–900 s: VAD chỉ trả 68 đoạn (id1: 233), tạo 44 khung. 26 khung dài hơn 10 s, 12 khung dài hơn 15 s, khung dài nhất 35,9 s chỉ ra 82 âm tiết. WER 12,80% (id1: 5,82%), D=167 (id1: 21). Các câu 18–56 âm tiết bị bỏ trọn bên trong khung dài. Bằng chứng: `logs/E2ftest_p15_A01_A01_312.724_900.json`, `hyp/…`, kết quả tác vụ ASR.
- [suy luận] Mô hình nhận dạng bỏ sót nội dung khi khung dài vượt xa độ dài mô hình được dùng tốt (khoảng 10 s). Ngưỡng VAD thấp làm VAD nối các câu liền nhau thành đoạn dài, nên lộ ra lỗi này.
- **Đã sửa: commit `a685406`** (đã push).
  - Thêm `_split_long_chunks` trong `cohere_asr/cohere_backend.py`. Hàm cắt mỗi khung dài hơn `chunk_size` thành `ceil(L/chunk_size)` mảnh, tại khung 512 mẫu có xác suất tiếng nói thấp nhất (`SileroVAD.speech_prob_series`), trong cửa sổ đảm bảo mọi mảnh ≤ `chunk_size`.
  - Hàm được gọi trước `_merge_short_chunks`.
  - Kiểm thử: `tests/test_split_long_chunks_d3.py` (5 ca, gồm ca id15/A01). Bộ kiểm thử ASR liên quan đạt 16/16 (`logs/D3_unit_tests.txt`).
- Triển khai: 30/11 01:04 (+07).
  - Image cũ giữ ở tag `cohere-asr:v2.0.0-pre-d3-dc4f4dc` (5e012ba22212). Image mới `cohere-asr:v2.0.0` = 5580202104ee.
  - Chỉ khởi động lại `cohere-asr-v2` (`logs/D3_restart.txt`).
- Chạy lại: vòng 3 (tiền tố `E0g`, `E1g`, `E2g`, `E2gtest`, `E3g`), xem summary.md.

## D4 — Tải lên MP3 có thẻ ID3 bị từ chối (HTTP 415)

- Vị trí [đọc mã]: `backend/internal/handlers/meeting_handler.go:2914`, `detectAudioSignature`. Hàm nhận MP3 chỉ khi byte đầu là khung đồng bộ `0xFF 0xE?`. Nó không có nhánh cho tiêu đề `ID3`, trong khi phần lớn MP3 từ điện thoại hay phần mềm ghi âm đều bắt đầu bằng `ID3`.
- Hiện tượng [đã đo]:
  - `id3_114209.mp3` (bắt đầu bằng `49 44 33` = "ID3") → `415 {"error":"Định dạng tệp không nhận diện được âm thanh (wav/mp3/ogg/flac/m4a/webm)"}`.
  - Cùng âm thanh, MP3 không có ID3 (`ff f3 …`) → chấp nhận và phiên âm đúng (cuộc họp 1258).
  - Bằng chứng: `logs/E6_N2.4_intake.json`, `logs/E6_N2.4b_N3.2.json`.
- **Đã sửa trong mã: commit `894f37b`** (đã push). Thêm nhánh `ID3` + phiên bản hợp lệ → "mp3", và 4 ca kiểm thử trong `TestDetectAudioSignature` (11/11 đạt, `logs/D4_unit_tests.txt`).
  - Đính chính thông điệp commit: hàm được gọi ở `POST /api/meetings/transcribe`, `POST /api/meetings/transcribe-async` và `POST /api/v1/transcribe`, **không** ở `/api/files/upload` như thông điệp ghi.
- **Đã triển khai lúc 30/11 02:33.**
  - Image cũ giữ ở tag `enotebook-backend:v3.0.0-pre-d4-a759c31` (af7ad178a043). Image mới `enotebook-backend:v3.0.0` = 5db2342bd4c8.
  - Chỉ khởi động lại `enotebook-backend` (`logs/D4_restart.txt`).
- Chạy lại N2.4: `id3_114209.mp3` → 200, cuộc họp 1302 `completed` với văn bản "Vùng này nó hiện ra ba biểu đồ của.". Tệp txt và txt đổi đuôi .wav → 415. Tệp 211 MB → 413.

## Lỗi nhỏ khác (đã đo, chưa sửa)
- Đổi tên người nói trong một cuộc họp (`PUT /api/meetings/:id/speakers`) **tự tạo hồ sơ mẫu giọng cho cả đơn vị**.
  - Quan sát: đổi tên hai người nói của cuộc họp 1287 (A01) lúc 30/11 02:30 thì sinh hồ sơ 12 "Người dẫn chương trình" và 13 "Người phát biểu" (bảng `speaker_profiles`, cùng thời điểm).
  - Người dùng không được báo là thao tác này đăng ký mẫu giọng; các cuộc họp sau có thể bị gán các tên này.
  - Theo giao việc không xóa mẫu giọng, nên hai hồ sơ vẫn còn. Đề nghị học viên quyết định.
- Bộ kiểm thử Go `internal/handlers` có 1 ca lỗi từ commit `a759c31` (đã có trước D4): `TestTemplateRenderNoArtifacts/meetingDetailHTML` báo `unconsumed verb %d`.
  - Nguyên nhân: chú thích HTML ở `templates/meeting_detail.html:173` chứa `%%d`, sau `fmt.Sprintf` thành `%d` nằm trong chú thích.
  - Người dùng không thấy chuỗi này.
  - Trước `a759c31` thì một ca khác lỗi: `TestMeetingDetailRendersNotesAndExecutableMeetingID`.
- Danh sách cuộc họp và bảng lịch sử phiên bản hiện giờ UTC thay vì giờ Việt Nam. Ví dụ: chỉnh sửa lúc 20:05 (+07) hiện thành 13:05. Ảnh `06_lich_su_phien_ban.png`.
- `PUT /api/folders/:id/meetings` với khóa JSON sai trả HTTP 500 "no valid meeting ids provided"; lỗi đầu vào kiểu này nên trả 400.
- Tệp vượt 200 MB bị nginx chặn bằng trang HTML 413; giao diện không nhận được thông báo JSON tiếng Việt như các lỗi khác.
- `/api/meetings/:id/revisions/diff` trả `Content-Type: text/html` không khai `charset`. Client không mặc định UTF-8 sẽ hiển thị sai tiếng Việt; trình duyệt qua htmx vẫn hiển thị đúng.

## D5 — Giờ hiển thị và giờ trong DOCX là UTC, không phải +07

- Hiện tượng [đã đo]. Cuộc họp 1253 tạo lúc 08:02 (+07). Hệ thống ghi sai giờ ở nhiều nơi:
  - DOCX xuất ghi `Thời gian: 01:02, 29/11/2026` (`logs/E5_export_1253.docx`);
  - danh sách cuộc họp và bảng lịch sử phiên bản hiện giờ UTC (ảnh `02_…`, `06_…`);
  - lịch sử dịch ghi `29/11 16:46` cho lượt dịch lúc 23:46 (+07) (`evidence/N4.7`);
  - tên tệp xuất `Bien_ban_20261129_0102_…` cũng theo giờ UTC.
- Nguyên nhân [đã kiểm]: trong container `enotebook-backend`, `date` trả giờ UTC, biến `TZ` rỗng. `docker-compose.yml` không đặt `TZ` cho backend. [suy luận] Go định dạng giờ theo `time.Local` của container, tức UTC.
- Ảnh hưởng: tiêu chí N3.3 "ngày giờ theo múi +07" không đạt.
- Chưa sửa. Hướng sửa: đặt `TZ=Asia/Ho_Chi_Minh` cho `enotebook-backend` (image cần có `tzdata`), hoặc định dạng giờ theo `time.LoadLocation("Asia/Ho_Chi_Minh")` khi hiển thị và khi xuất.

## D6 — `/api/v1/transcribe` chấp nhận yêu cầu KHÔNG có khóa API

- Vị trí [đọc mã]: `backend/cmd/main.go:298-301` dùng `handlers.APIKeyAuthLoose(db)`. `backend/internal/handlers/api_key_middleware.go` (hàm `APIKeyAuthLoose`): khi không có header `X-API-Key` hoặc `Authorization: Bearer` thì `return c.Next()`. Chỉ khóa **sai** mới bị từ chối.
- Chú thích trong `main.go` ghi rõ đây là chủ ý ("PUBLIC: hệ thống ngoài (crawl) gọi trực tiếp, không cần tài khoản", có giới hạn tần suất theo IP).
- Hệ quả: tiêu chí N4.6 "khóa sai hoặc đã thu hồi bị từ chối" kiểm được, nhưng không có khóa vẫn gọi được. Kết quả đo xem `thesis_software_tests_20261129/evidence/N4.6`.

## D7 — BẢO MẬT: link "Mời xem" chứa token đăng nhập của người mời

- Vị trí [đọc mã, đã kiểm lại]:
  - `backend/public/static/js/app.js:1507-1508`: link được dựng bằng `?watch=<id>&token=<getToken()>`, tức JWT của chính người đang ghi.
  - `app.js:2769-2772`: trang người xem lấy `token` từ URL rồi ghi vào `localStorage` (`TOKEN_KEY`).
- Hệ quả [suy luận từ mã]:
  - Ai nhận link sẽ dùng phiên đăng nhập của người mời với **đầy đủ quyền** của tài khoản đó, trên mọi API, không chỉ quyền xem phiên. Token có hạn dùng khoảng 3 ngày (claim `exp`).
  - Link bị lộ qua lịch sử trình duyệt, nhật ký proxy hay tin nhắn đồng nghĩa lộ tài khoản.
- Phát hiện qua rà độ bao phủ (Giao việc D). Chưa sửa, cũng chưa thử khai thác.
- Hướng sửa: cấp token riêng cho người xem (chỉ quyền xem một phòng, ngắn hạn, thu hồi được) qua một API phía máy chủ; bỏ JWT khỏi URL.

## D8 — Silero VAD dùng chung một mô hình có trạng thái cho mọi tác vụ; hai tác vụ tệp đồng thời làm sập tiến trình ASR
- Bản: dc4f4dc, image `cohere-asr:v2.0.0`. Phát hiện ở E7 phần B (tải đồng thời), 30/11 00:56–00:57 (+07).
- Quan sát:
  - N=2 lượt 1: tác vụ `eaea99e0…` lỗi sau 1,09 s với `Silero VAD lỗi khi chạy: … RuntimeError: select(): index 1 out of range for tensor of size [1, 64] at dimension 0`. Tác vụ kia hoàn tất (10,91 s).
  - N=2 lượt 2: hai tác vụ cùng vào bước `Running VAD for speech detection...` rồi tiến trình in `malloc(): unsorted double linked list corrupted` và chết.
  - Docker tự khởi động lại `cohere-asr-v2` (`RestartCount=1`, `StartedAt=2026-11-29T17:57:08Z`, `OOMKilled=false`).
  - Hai tác vụ đang chạy bị mất. Không có cuộc họp nào của backend đang chờ ASR lúc đó (đã kiểm tra trong CSDL).
  - Bằng chứng: `logs/D8_concurrent_vad_crash.txt`.
- Nguyên nhân [đọc mã]:
  - `cohere_asr/vad_utils.py:77` `get_vad_model_sync()` lưu **một** mô hình TorchScript trong biến toàn cục `_vad_model`.
  - Mọi `SileroVAD` (`vad_utils.py:145`) dùng chung mô hình này. Mô hình có trạng thái RNN bên trong (`reset_states`) và không an toàn luồng.
  - Máy chủ chạy `NUM_WORKERS=2` luồng xử lý tệp, nên hai tải lên trùng thời điểm sẽ gọi VAD song song trên cùng mô hình.
- Phạm vi [suy luận, chưa đo]:
  - Phiên thời gian thực (`chunk_builder.py:310` `StreamingVADChunkBuilder` → `SileroVAD`) cũng dùng mô hình đó.
  - Vì vậy một phiên trực tiếp chạy cùng lúc với một tác vụ tệp nhiều khả năng cũng gặp lỗi này.
- Hệ quả cho E7: chỉ có N=1 (2 lượt) và N=2 lượt 1 (1/2 lỗi). Không chạy N=4 để không làm sập dịch vụ thêm lần nữa.
- **Đã sửa: commit `220522c`** (đã push), theo Giao việc G. Commit `6ac42e1` trả lại kiểu xuống dòng CRLF mà 220522c vô tình đổi. Nội dung mã giống hệt, nên image đang chạy (build từ 220522c) không build lại.
  - Thêm khóa `_VAD_INFER_LOCK` (RLock) quanh `run_get_speech_timestamps` và toàn bộ `speech_prob_series` trong `cohere_asr/vad_utils.py`.
  - Kiểm thử `tests/test_vad_thread_safety_d8.py`, 2 ca: mô hình giả phát hiện gọi chồng nhau; Silero thật gọi từ 2 luồng.
    - Bản sửa: 2/2 đạt, cùng 16 ca cũ thành 18/18.
    - Mã cũ: 0/2. Ca giả có 39 lời gọi chồng nhau; ca thật lỗi `select(): index 1 out of range`, như ở máy chủ.
    - Nhật ký: `logs/D8_unit_tests.txt`.
- Triển khai: 30/11 02:50.
  - Kiểm trước: CSDL không có cuộc họp nào đang xử lý; ASR không có phiên trực tiếp.
  - Image cũ giữ ở tag `cohere-asr:v2.0.0-pre-d8-a685406` (5580202104ee); image mới 7f19fedb155a.
  - Chỉ khởi động lại `cohere-asr-v2` (`logs/D8_restart.txt`).
- Sau khi sửa [đo]:
  - E0 (A01, id1, 2 lượt, `E0h_`): md5 `4277a35b22` ở cả 2 lượt, trùng mọi vòng trước.
  - 2 tác vụ đồng thời: 2/2 `completed`.
  - 4 tác vụ đồng thời: 4/4 `completed`.
  - `RestartCount` của container giữ 0, nhật ký ASR không có `malloc` hay lỗi VAD.
  - Số liệu: `logs/D8_concurrency_check.json`. Không dùng làm số đo hiệu năng E7.
- Hệ quả đã biết [suy luận]: phiên trực tiếp chạy VAD trong vòng sự kiện (D2), nên có thể phải chờ khóa khi một tác vụ tệp đang chạy VAD.
- Hướng sửa tối thiểu: khóa `threading.Lock` quanh mọi lời gọi mô hình VAD; hoặc mỗi luồng một bản mô hình (`copy.deepcopy`/nạp riêng).
  - Silero `get_speech_timestamps` tự `reset_states()` ở đầu mỗi lời gọi, nên khóa không đổi kết quả của lượt chạy đơn lẻ.
