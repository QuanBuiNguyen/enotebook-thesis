# Bản vá 3 — ghi vết văn bản theo từng tầng của đường realtime (2026-10-04)

Mục tiêu (theo `docs/ke-hoach-sua-asr-2026-10-04.md`): khi phiên realtime sinh chữ THỪA, phải biết **tầng nào**
sinh ra nó thay vì đoán — mô hình → khử trùng lặp → hậu xử lý → chốt token → gửi WebSocket → Go lưu CSDL.

## Đã làm

| Tệp | Thay đổi |
|---|---|
| `cohere_asr/realtime_trace.py` | **Mới**: mô-đun ghi vết JSONL theo phiên; mặc định TẮT; bật bằng `ENOTEBOOK_RT_TRACE=1`, thư mục `ENOTEBOOK_RT_TRACE_DIR` (mặc định `/app/logs/rt_trace`). Mỗi mốc có: giờ, phiên, tầng, số từ, văn bản, từng đoạn (start/end/text), khoảng mẫu của khung. **Không bao giờ ném lỗi** (chẩn đoán không được làm hỏng phiên). |
| `cohere_asr/realtime_transcriber.py` | Gắn 4 mốc trong `_process_chunks`: `1_mo_hinh_tho` (ngay sau khi mô hình trả về, **trước mọi phép sửa tại chỗ**), `2_sau_khu_trung_lap`, `3_sau_hau_xu_ly`, `4_sau_chot_token`. Mở công tắc ở `__init__` (một lần mỗi phiên). |
| `server/cohere_server.py` | Gắn mốc `5_gui_websocket` tại **hai điểm gửi thật** (`flush_lines` và `final_lines`) + hàm `_ghi_vet_ws`. |
| `docker-compose.yml` | `ENOTEBOOK_RT_TRACE` / `ENOTEBOOK_RT_TRACE_DIR` (mặc định 0 = tắt, không chi phí). |
| `tests/test_realtime_trace.py` | **3/3 ĐẠT**: tắt ⇒ không tạo tệp; bật ⇒ đủ trường; **bản ghi tầng trước KHÔNG bị tầng sau viết đè** (vì tầng sau sửa `seg.text` tại chỗ). |

Đã build + deploy ảnh mới (có sao lưu ảnh cũ) và chạy thu vết với `ENOTEBOOK_RT_TRACE=1`.

## Bằng chứng thu được (3 phiên FLEURS, phát 1× qua tuyến Go)

Ví dụ phiên `28faa3da` (FLEURS mẫu 1, bản chuẩn 23 từ):

```
MÔ HÌNH THÔ        [  6 từ] nó cũng tấn công mọi thứ
MÔ HÌNH THÔ        [ 11 từ] mọi thứ trong nước ngay cả khủng long khổng lồ như
MÔ HÌNH THÔ        [ 12 từ] khổng lồ như tibet cũng không phải là đối thủ vấn đề
SAU KHỬ TRÙNG LẶP  [  6 từ] nó cũng tấn công mọi thứ
SAU KHỬ TRÙNG LẶP  [ 11 từ] mọi thứ trong nước ngay cả khủng long khổng lồ như
SAU KHỬ TRÙNG LẶP  [  9 từ] tibet cũng không phải là đối thủ vấn đề        ← bỏ đúng 3 từ chồng lấn
SAU HẬU XỬ LÝ      [  9 từ] Tibet cũng không phải là đối thủ vấn đề.        ← CHỈ đổi hoa/dấu câu
BẢN CHỐT (cuối)    [ 26 từ] (6 + 11 + 9, cộng dồn đúng)
```

Ví dụ phiên `65c120c4` — mô hình tự sinh câu tiếng Anh trên khung đầu:

```
MÔ HÌNH THÔ  [ 4 từ] No more spring book          ← BỊA (bản chuẩn là tiếng Việt)
MÔ HÌNH THÔ  [16 từ] trận này đã giúp đội tuyển kết thúc chuỗi thua năm hai nghìn một mươi chín
…
BẢN CHỐT (cuối) [20 từ] No more spring book. Trận này đã giúp đội tuyển kết thúc chuỗi thua …
```

## Kết luận (theo tầng)

| Tầng | Có sinh thêm chữ không? | Bằng chứng |
|---|---|---|
| **Khử trùng lặp (dedup)** | **KHÔNG** — còn bỏ đúng phần chồng lấn | 12 → 9 từ ở lượt 3 (bỏ "khổng lồ như"); tổng 29 → 26 |
| **Hậu xử lý (regex)** | **KHÔNG** — chỉ đổi hoa/dấu câu | 6/11/9 từ giữ nguyên trước–sau |
| **Chốt token (commit)** | **KHÔNG** — cộng dồn đúng | bản chốt = 6+11+9 = 26 |
| **Mô hình (khung đầu, ngắn)** | **CÓ** | `"No more spring book"` (bịa tiếng Anh); số từ thô (29) > bản chuẩn (23) |
| **Biên bản trong CSDL** | nhiều hơn bản chốt | xem mục dưới — **đây là nhãn định dạng, không phải chữ ASR** |

### Phát hiện quan trọng: khoảng cách "bản chốt" → "biên bản CSDL" là NHÃN `Người nói:`

| cuộc họp | bản chốt của dịch vụ ASR | biên bản trong CSDL | nhãn |
|---|---|---|---|
| 1024 | 26 từ | **33 từ** | 4 dòng × **"Người nói:"** (2 từ) = 8 |
| 1025 | 20 từ | 24 từ | 2 dòng × 2 = 4 |
| 1026 | 25 từ | 32 từ | 3 dòng × 2 = 6 |

Nguyên văn CSDL: `Người nói: Văn hóa và một. | Người nói: Bộ lạc cổ xưa đã bắt đầu giữ …`

⇒ **Mọi con số WER/chèn của đường realtime đã đo trước đó bị PHỒNG thêm phần nhãn `Người nói:`.**
Quy tắc cũ trong skill chỉ xoá `speaker[_ ]*\d+` nên **không** bắt dạng tiếng Việt này (regex tìm thấy 0 nhãn).
Đây là lỗi **của phép đo**, không phải của sản phẩm: nhãn là chủ ý (đã ghi trong tài liệu), nhưng thước phải
bỏ nó trước khi chấm — như đã làm với `SPEAKER_xx`.

## Việc tiếp theo (theo đúng thứ tự trong kế hoạch)

1. **Sửa quy tắc chấm**: mở rộng danh sách nhãn cần bỏ (`Người nói`, `speaker_N`, `SPEAKER_N`, `Người nói :`
   …) rồi **chấm lại** các lượt realtime đã lưu để có số đúng (chưa làm ở lượt này).
2. **A/B theo bằng chứng cho chữ thêm của mô hình**: vì chữ thêm xuất hiện NGAY ở đầu ra mô hình, A/B **độ
   dài khung** và **đường tiền xử lý** trên đường realtime, từng yếu tố một (khung 3s hiện tại so với 6s/9s;
   có/không lọc phổ), chấm sau khi đã bỏ nhãn.
3. Chỉ sau đó mới xét tới bộ dò nhạc / threshold (nhóm 4).

## Chạy lại

```sh
# bật ghi vết rồi tạo lại dịch vụ
cd /mnt/usb/huong/cohere_streaming_web && ENOTEBOOK_RT_TRACE=1 docker compose up -d cohere-asr
# … chạy một phiên realtime (1×) …
# đọc vết (khối lượng ghi nằm trong volume asr-logs)
docker run --rm -v cohere_streaming_web_asr-logs:/logs:ro \
  -v /tmp/phan_tich_ghi_vet.py:/t.py:ro -e TRACE_DIR=/logs/rt_trace \
  --entrypoint python3 cohere-asr:v2.0.0 -u /t.py
# tắt lại
docker compose up -d cohere-asr
```
Script phân tích: `phan_tich_ghi_vet.py` (bảng theo tầng), `in_van_ban_ghi_vet.py` (nguyên văn từng tầng).
