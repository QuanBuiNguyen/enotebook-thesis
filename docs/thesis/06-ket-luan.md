\newpage

# Tổng kết thiết kế và trạng thái hệ thống

## 1. Những gì hệ thống đã đạt được

Hệ thống E-Notebook chứng minh rằng một giải pháp phiên âm thời gian thực chất lượng cao cho tiếng Việt có thể được xây dựng từ các thành phần mã nguồn mở, không phụ thuộc vào dịch vụ thương mại đóng. Những kết quả đo được trong quá trình phát triển và triển khai xác nhận tính khả thi của kiến trúc đề xuất.

Bảng 7.1 so sánh các chỉ tiêu hiệu năng thu được với mục tiêu đề ra. Mọi mục tiêu đều đạt hoặc vượt qua ngưỡng chấp nhận được, cho thấy hệ thống sẵn sàng cho môi trường thực tế.

| Mục tiêu | Chỉ tiêu | Kết quả |
|---|---|---|
| Độ trễ realtime P95 | < 500 ms | ~380 ms |
| Tỷ lệ lỗi (Error Rate) | < 0.5% | ~0.43% |
| Bộ nhớ mỗi phiên | < 500 MB | ~394 MB |
| RTF | < 1.0 | ~0.04x |
| Phiên đồng thời / GPU | — | 50–80 |

Ba đóng góp kỹ thuật chính của hệ thống được tóm tắt dưới đây. Đầu tiên, pipeline realtime hướng chunk kết hợp VAD phân đoạn âm thanh thành các đơn vị có nghĩa, deduplication n-gram loại bỏ chồng lấp, và token committer quyết định thời điểm chốt văn bản. Tổ hợp này duy trì độ trễ thấp mà không hy sinh độ chính xác. Thứ hai, kiến trúc dual-model sử dụng Cohere cho chất lượng và Gipformer (sherpa-onnx, 65M tham số) cho tốc độ cũng như khả năng chạy edge, với bộ điều phối chọn kết quả dựa trên mức độ đồng thuận giữa hai mô hình. Cuối cùng, speaker memory xuyên phiên lưu trữ embeddings trong ChromaDB, cho phép nhận diện người nói quen thuận nhất qua các cuộc họp khác nhau, đây là tính năng hiếm thấy ở các hệ thống đơn lẻ.

Quyết định tách biệt tầng web (Go/Fiber) khỏi tầng AI (Python/FastAPI) chứng tỏ là đúng đắn. Mỗi lớp sử dụng ngôn ngữ mạnh nhất cho miền của mình, đồng thời thay đổi mô hình ASR không ảnh hưởng tới hạ tầng web.

## 2. Hạn chế đã biết

Bất kỳ hệ thống sản xuất nào cũng đối mặt với những hạn chế kỹ thuật. Bảng 7.2 liệt kê các vấn đề chính được xác định trong quá trình phát triển và triển khai E-Notebook, cùng với ảnh hưởng của chúng và hướng xử lý dự kiến.

| Hạn chế | Ảnh hưởng | Hướng xử lý |
|---|---|---|
| Dedup streaming mặc định tắt | Text chồng lấp khi chunk overlap | Tinh chỉnh tham số n-gram, bật theo nhóm user |
| Feature flags chưa được enforce đồng bộ trong code | 4/5 flags chỉ đổi hành vi một phần | Gắn check thực tế vào các nhánh pipeline |
| Realtime chưa dùng dual-model triệt để | File transcription được hưởng đủ lợi ích dual; realtime chủ yếu dùng Cohere | Mở rộng chiến lược dual cho luồng streaming |
| Bộ nhớ ~394 MB/phiên | Giới hạn số phiên đồng thời trên một GPU | FP16 quantization, FlashAttention-2 |
| Phụ thuộc model Cohere của bên thứ ba | Chi phí GPU cao, phụ thuộc nền tảng | Fine-tune mô hình nội bộ từ correction dataset |

Những hạn chế này được ưu tiên xử lý theo thứ tự ảnh hưởng đến người dùng và khả thi kỹ thuật. Các feature flags hiện tại chỉ thay đổi hành vi một phần do thiếu cơ chế enforce đồng bộ; việc gắn các check thực tế vào các nhánh pipeline sẽ giải quyết vấn đề này. Tương tự, việc mở rộng dual-model cho realtime streaming sẽ cải thiện độ chính xác trong khi duy trì độ trễ thấp.

## 3. Hướng phát triển

### 3.1 Ngắn hạn

Ba mục tiêu ngắn hạn được đề ra. Đầu tiên, áp dụng FP16 quantization kết hợp FlashAttention-2 để giảm bộ nhớ và tăng throughput trên GPU, từ đó mở rộng sức chứa phiên. Thứ hai, bật dedup streaming có kiểm soát sau khi khảo sát tham số trên dataset thực và rollout theo percentage qua feature flag. Cuối cùng, xây dựng pipeline fine-tuning LoRA định kỳ dựa trên correction tracking (WER/CER) và dataset export mà hệ thống đã có sẵn.

### 3.2 Trung hạn

Ba mục tiêu trung hạn được lên kế hoạch. Code-switching (AdaCS) sẽ xử lý tài liệu trộn tiếng Việt, tiếng Anh, phổ biến trong các cuộc họp kỹ thuật. LLM post-correction sẽ sửa lỗi ngữ cảnh sau pipeline ASR, kết hợp với dữ liệu correction đã thu thập. Ngoài ra, diarization sẽ được mở rộng để hỗ trợ nhiều speaker hơn với embedding robust hơn cho điều kiện micro xa.

### 3.3 Dài hạn

Ba hướng phát triển dài hạn được đề xuất. Fine-tuning mô hình nội bộ cho tiếng Việt sẽ được thực hiện từ dữ liệu người dùng, với quy trình đồng thuận và ẩn danh hóa. Hệ thống đa GPU và auto-scaling trên Kubernetes sẽ điều chỉnh theo số phiên hoạt động. Tích hợp dịch thời gian thực song phòng với transcription sẽ được triển khai khi NLLB đã sẵn sàng ở tầng dịch vụ.

## 4. Lời cuối

Bài toán phiên âm thời gian thực thường được mô tả là "đã giải" ở mức demo, nhưng để trở thành công cụ hàng ngày cần giải quyết những chi tiết khó chịu: độ trễ cảm nhận, nhận diện speaker ổn định, xử lý tiếng Việt đúng dấu đúng ngữ pháp. E-Notebook đã vượt qua các chi tiết đó ở mức có thể vận hành thực tế (0.43% lỗi, 380ms P95, 50–80 phiên/GPU), đồng thời mở ra lộ trình rõ ràng để tiếp tục cải thiện. Hệ thống chưa phải là giải pháp hoàn chỉnh cho mọi tình huống, song những kết quả đạt được cho thấy hướng tiếp cận này có tiềm năng cải tiến thêm trong quá trình phát triển sản phẩm.