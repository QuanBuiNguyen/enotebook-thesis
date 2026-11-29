# Chưa làm / không làm (cập nhật 30/11/2026 02:40)

| Mục | Tình trạng | Lý do |
|---|---|---|
| E7 phần B (2 và 4 tác vụ đồng thời) | **Chưa có số hợp lệ** | Lỗi D8: hai tác vụ đồng thời làm hỏng mô hình Silero VAD dùng chung. Lần 1, một tác vụ lỗi. Lần 2, tiến trình ASR sập và Docker tự khởi động lại (00:57:08). Không chạy N=4 để không làm sập dịch vụ dùng chung thêm lần nữa. Cần sửa D8, build lại ASR, rồi chạy lại phần B. Giao việc chưa có chỉ thị sửa D8. |
| Độ trễ chữ tạm (E4) | Không đo được | Bản triển khai không phát văn bản tạm: `buffer_transcription` rỗng ở mọi sự kiện. Chế độ "local agreement" bị tắt (`ENOTEBOOK_LA=0`). Chỉ có độ trễ chốt dòng. |
| Độ trễ nội suy cho B06/B07 | Không dùng | Khớp câu sai khi WER khoảng 70%, nên P95 không ổn định (7,7–94 s). Báo cận trên theo mốc cuối dòng thay thế. |
| E5 phân vai trên đường thời gian thực | Chưa làm | Không nằm trong thứ tự ưu tiên của Giao việc E |
| Xuất JSON từ giao diện | Không có trong mã | Giao diện chỉ có "Xuất Word". JSON lấy qua `/api/transcription/:id`. |
| Mốc thời gian từng từ (đường tệp) | Không có | ASR trả `words: []` |
| So sánh VIVOS với kết quả đã công bố | Không đưa số | Không có nguồn kiểm chứng trên máy |
| Lặp 3 lần cho đường tệp | Không cần | E0: mọi lượt trùng từng byte (md5 `4277a35b22`) qua cả ba bản `a759c31`, `dc4f4dc` và `a685406` |
| Sửa D2 | Không làm | Theo giao việc: không tự sửa D2 |
| Sửa D5, D6, D7, D8 | Chưa làm | Không có trong giao việc. D7 là lỗi bảo mật, nên ưu tiên. |
| Ví dụ lỗi E1 theo bản `dc4f4dc` | Dùng bản `a759c31` | Hai bản có văn bản trùng nhau, trừ C03 và 3 câu FLEURS |
