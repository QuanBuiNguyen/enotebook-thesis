# 02. Công nghệ và ngăn xếp hệ thống

**Thuộc bộ tài liệu**: E-Notebook — thiết kế hệ thống
**Nội dung**: Ngăn xếp công nghệ, lý do lựa chọn từng thành phần, phiên bản, quyết định thiết kế.


## 1. Lớp tầng hệ thống và lựa chọn công nghệ

Hệ thống E-Notebook được xây dựng trên ba lớp tầng chính: lớp giao diện (frontend), lớp web nghiệp vụ (backend), và lớp xử lý trí tuệ nhân tạo (ASR/ML). Mỗi lớp được lựa chọn công nghệ dựa trên yêu cầu cụ thể về hiệu năng, khả năng bảo trì, và phù hợp với quy mô triển khai.

Bảng 3.1 tổng hợp các thành phần chính:

| Lớp | Công nghệ | Phiên bản | Vai trò |
|---|---|---|---|
| Frontend | HTMX | 1.x | Trao đổi HTML fragment qua AJAX, tránh phức tạp SPA |
| Frontend | Alpine.js | 3.x | Quản lý trạng thái UI nhẹ (reactive) |
| Frontend | Chart.js, Font Awesome | — | Biểu đồ và icon |
| Backend | Go + Fiber | Go 1.21+ | HTTP API, WebSocket relay, CRUD, xác thực |
| Backend | GORM + glebarez/sqlite | — | ORM + SQLite Pure Go (không CGO) |
| Backend | gorilla/websocket | — | WebSocket server |
| ASR Service | Python 3.11, FastAPI, Uvicorn | 0.118, 0.38 | HTTP + WebSocket server cho AI |
| ASR Service | PyJWT | 2.9.0 | Xác minh JWT |
| ML | PyTorch | 2.11 (cu130) | Deep learning runtime, GPU |
| ML | Transformers (HuggingFace) | ≥5.4.0 | Tải model Cohere |
| ML | sherpa-onnx | 1.13.3 | Runtime ONNX cho Gipformer |
| ML | PyAnnote | ≥4.0.7 | Phân diarization speaker |
| ML | Silero VAD | 6.2.1 | Phát hiện hoạt động giọng nói |
| ML | SpeechBrain | 1.1.0 | Sửa chính tả sau ASR |
| ML | librosa, numpy, scipy | 0.11, 2.2.6, 1.15.3 | Xử lý audio số |
| ML | webrtc-noise-gain | 1.3.0 | Giảm tiếng ồn, kiểm soát độ lớn |
| Vector DB | ChromaDB | 1.4.0 | Lưu embedding speaker xuyên phiên |
| Storage | SQLite | — | Cơ sở dữ liệu chính |
| Translation | NLLB-200 (distilled-600M) | — | Dịch đa ngôn ngữ |
| Proxy | Nginx | 1.27-alpine | Reverse proxy HTTPS |
| Orchestration | Docker Compose, Kubernetes | — | Triển khai GPU + CPU |
| Monitoring | Grafana | — | Bảng điều khiển giám sát |


## 2. Go + Fiber: tách biệt lớp web khỏi lớp AI

Thiết kế ban đầu xem xét việc gộp toàn bộ backend vào Python FastAPI. Tuy nhiên, phân tách thành hai service riêng biệt mang lại lợi ích dài hạn về bảo trì và tính mô-đun hóa.

Go được lựa chọn cho lớp web vì ba lý do chính. Thứ nhất, Fiber cung cấp routing tốc độ cao, middleware JWT tích hợp, và một binary đơn lẻ khi triển khai, giảm đáng kể độ phức tạp vận hành. Thứ hai, Go tự nhiên hỗ trợ concurrency qua goroutines, cho phép xử lý nhiều kết nối WebSocket đồng thời mà không cần asyncio. Thứ ba, web service không phụ thuộc vào thư viện học máy nặng, nên Python không mang lại lợi thế riêng ở đây.

Python FastAPI được giữ lại cho lớp AI vì ecosystem ML của Python vô cùng phong phú: PyTorch, Transformers, PyAnnote, và các thư viện xử lý âm thanh có sẵn. Phân tách này cũng có ý nghĩa thực tiễn: khi thay đổi model ASR hoặc cập nhật thư viện học máy, web service không bị ảnh hưởng, giảm rủi ro triển khai và thời gian downtime.


## 3. HTMX + Alpine.js: giao diện đơn giản mà hiệu quả

Ứng dụng E-Notebook là một bảng điều khiển CRUD kết hợp với chức năng xem bản ghi phiên âm. Đặc trưng này không yêu cầu state management phức tạp như ứng dụng tương tác cao cấp. HTMX được chọn thay vì React hay Vue vì lý do tương tự: nó giảm đáng kể lượng mã phía client.

HTMX cho phép trình duyệt trao đổi fragment HTML thay vì JSON, do đó logic render vẫn được xử lý ở server (Go backend). Cách tiếp cận này tránh được build step, bundle, và độ phức tạp của single-page application. Alpine.js hỗ trợ phần quản lý trạng thái UI nhẹ mà thôi: các biến như `activeTab`, `sidebarOpen`, hay `darkMode` được quản lý tại client mà không cần backend tham gia.

So sánh trong Bảng 3.2 cho thấy HTMX + Alpine phù hợp hơn với bối cảnh này. Nó không nhằm thay thế React cho các ứng dụng tương tác cao cấp, mà là một lựa chọn thực dụng cho bảng điều khiển truyền thống.

| Tiêu chí | HTMX + Alpine | React/Vue SPA |
|---|---|---|
| Độ phức tạp | Thấp, không cần build | Cao (webpack, TypeScript, state management) |
| Triển khai | Static file từ Go | Cần build + CDN hoặc tích hợp |
| Render | Server-side (HTML fragment) | Client-side (JSON + React render) |
| Real-time | HTMX swap + Alpine reactivity | Cần Redux/Zustand/Pinia |
| Phù hợp | CRUD + viewing | Ứng dụng tương tác phức tạp |


## 4. SQLite Pure Go: đơn giản hóa vận hành

SQLite được chọn làm cơ sở dữ liệu chính vì ba lý do. Thứ nhất, sử dụng driver Pure Go (`glebarez/sqlite`) loại bỏ yêu cầu CGO, cho phép cross-compile dễ dàng trên bất kỳ nền tảng nào mà không cần thư viện hệ thống. Thứ hai, hệ thống chạy trên một node duy nhất, và dữ liệu về cuộc họp và bản ghi phiên âm không yêu cầu một cơ sở dữ liệu phân tán. Thứ ba, SQLite là "zero-ops": không cần server database riêng, backup chỉ là sao chép file.

Hạn chế của SQLite là ghi đồng thời bị giới hạn do cơ chế khóa cơ sở dữ liệu. Tuy nhiên, với tải hiện tại (vài chục phiên đồng thời), SQLite vẫn đáp ứng được. Nếu quy mô mở rộng yêu cầu hơn, chuyển sang PostgreSQL có thể được xem xét, nhưng đó là vấn đề tương lai.


## 5. Ngăn xếp ML: chọn model, lý do kỹ thuật

Lớp xử lý ML bao gồm ba thành phần chính: model ASR chính (Cohere), model ASR phụ (Gipformer), và pipeline xử lý (VAD, diarization, dedup, post-processing).

### 5.1 Cohere Transcribe: model chất lượng hàng đầu

`CohereLabs/cohere-transcribe-03-2026` được chọn làm model ASR chính vì đứng đầu bảng xếp hạng Open ASR Leaderboard 2026. Model được tải qua thư viện Transformers, chạy trên GPU (CUDA), và được triển khai trong `cohere_backend.py` thông qua class `CohereASR`. Tại năm 2026, Cohere đã chứng tỏ độ chính xác vượt trội trong cả phạm vi tiếng Anh lẫn tiếng Việt, làm nó trở thành lựa chọn tự nhiên cho mục tiêu chất lượng.

### 5.2 Gipformer: tốc độ cao trên tiếng Việt

`gipformer-65M-RNNT` (65 triệu tham số) chạy qua runtime ONNX (`sherpa-onnx`), cung cấp tốc độ cao và bộ nhớ nhỏ, có thể chạy trên CPU hoặc thiết bị edge. Một đặc điểm nổi bật là Gipformer đứng #1 trên 9 trong 12 benchmark tiếng Việt, làm nó thích hợp cho xử lý tiếng Việt chuyên biệt. Model được lazy-load từ thư mục `models/gipformer-65m` để tối ưu thời gian khởi động, và được triển khai trong `gipformer_backend.py` thông qua class `GipformerBackend`.

### 5.3 PyAnnote 4.x: phân diarization speaker realtime

`pyannote.audio>=4.0.7` được sử dụng kết hợp với model `pyannote/speaker-diarization-community-1`. Lợi thế chính là hỗ trợ diarization streaming: thay vì đợi toàn bộ audio kết thúc, hệ thống cập nhật nhãn speaker theo khoảng thời gian cố định (8 giây), cho phép hiển thị speaker theo thời gian thực. Triển khai được tổ chức trong `diarization.py` (`DiarizationProcessor`) và `streaming_diarization.py` (`StreamingDiarization`).

### 5.4 Silero VAD: phát hiện giọng nói tiết kiệm

`silero-vad==6.2.1` là model nhẹ xử lý các chunk audio 512-sample với trạng thái nội bộ. Wrapper được cung cấp trong `vad_utils.py` thông qua các class `SileroVAD`, `VADIterator`, và `FixedVADIterator`, bao gồm smoothing xác suất và padding giọng nói 400ms để tránh cắt chữ đầu. Lựa chọn thay thế là `ten_vad.py` (TEN VAD), có thể được chọn qua cấu hình `vad_type`.

### 5.5 ChromaDB: nhớ speaker xuyên phiên

ChromaDB được dùng để lưu trữ embedding speaker, cho phép nhận diện speaker quen thuộc xuyên suốt các cuộc họp. Lưu trữ được giới hạn theo `org_id` + `user_id`, đảm bảo người dùng chỉ nhìn thấy speaker trong tổ chức của họ. Triển khai trong `speaker_memory.py` thông qua class `SpeakerMemory`.

### 5.6 NLLB-200: dịch đa ngôn ngữ tách biệt

`facebook/nllb-200-distilled-600M` chạy trong service riêng ở port 2002 (`Dockerfile.translation`), tách biệt khỏi service ASR chính. Điều này ngăn chặn mô hình dịch làm nặng đặc tính của service ASR, cho phép scaling độc lập.


## 6. Phiên bản quan trọng trong requirements.txt

```text
librosa==0.11.0            numpy==2.2.6
scipy==1.15.3              soundfile==0.13.1
silero-vad==6.2.1          webrtc-noise-gain==1.3.0
pyannote.audio>=4.0.7,<4.1.0
speechbrain==1.1.0         transformers>=5.4.0
fastapi==0.118.0           uvicorn[standard]==0.38.0
huggingface_hub>=1.5.0,<2.0
accelerate==1.14.0         sentencepiece==0.2.1
PyJWT==2.9.0               sherpa-onnx==1.13.3
onnxruntime>=1.17.0
```


## 7. Quyết định thiết kế: tách translation, lazy-load, warmup

Ngoài lựa chọn công nghệ chính, các quyết định thiết kế nhỏ hơn cũng đóng vai trò trong hiệu suất và độ tin cậy.

Tách service translation ra riêng giúp ASR service giữ bộ nhớ nhỏ gọn và có health-check độc lập. Nếu NLLB-200 gặp vấn đề, ASR vẫn hoạt động bình thường.

Lazy-load Gipformer (chỉ tải model khi cần) cho phép service ASR khởi động nhanh hơn. Nếu model Gipformer bị mất hoặc không khả dụng, hệ thống vẫn có thể hoạt động với Cohere làm fallback.

Warmup 1 giây silence (phôi audio im lặng) chạy khi service khởi động để khởi tạo GPU kernels trước khi phục vụ request thực. Điều này giảm đáng kể latency của request đầu tiên.

Worker pool gồm 2 workers xử lý phiên âm file bất đồng bộ song song mà không chặn kết nối WebSocket. Điều này đảm bảo phiên âm thời gian thực không bị ảnh hưởng bởi batch transcription.

Feature flags với percentage rollout (sử dụng hash MD5 của user ID) cho phép triển khai các tính năng mới một cách an toàn theo kiểu canary deployment, giảm rủi ro regression toàn hệ thống.

Flag `enable_streaming_dedup` được mặc định tắt (percentage 0%) vì deduplication có thể gây mất văn bản khi các tham số chưa được tối ưu hóa. Khi flag tắt, server ép buộc `use_dedup=False` ngay cả khi client yêu cầu bật qua metadata (`server/cohere_server.py`). Việc bật flag được quản lý tập trung (config/env/API toggle), sau đó client mới có thể tự bật/tắt dedup theo phiên.


## 8. Tiến hóa công nghệ: từng giai đoạn phát triển

Hệ thống được phát triển theo các giai đoạn sprint, mỗi giai đoạn giới thiệu các tính năng và cải tiến kiến trúc mới.

Sprint cơ bản thiết lập nền tảng: streaming realtime, VAD chunking, và backend Cohere hoàn chỉnh.

Sprint diarization bổ sung PyAnnote 4.x, speaker memory với ChromaDB, và diarization streaming, cho phép phân biệt giọng nói của nhiều người.

Sprint dual-model giới thiệu backend Gipformer và chiến lược orchestration dựa trên agreement score, mở đường cho trade-off giữa chất lượng và tốc độ.

Sprint hardening tập trung vào production readiness: đo lường metrics, hệ thống feature flags, load testing, và session manager v2 với quản lý phiên tốt hơn.

Sprint UX nâng cấp giao diện thành thiết kế hệ thống v4, tinh chỉnh HTMX/Alpine, và cải thiện trải nghiệm người dùng.

Sprint bổ sung thêm service dịch, tóm tắt AI (OpenAI-compatible), ghi chú cuộc họp, và xuất dataset correction cho active learning.

Chi tiết tiến độ được lưu trong `docs/tracking.html`.


## 9. Hạn chế hiện tại và hướng phát triển

Mặc dù ngăn xếp công nghệ đã được tối ưu hóa cho bối cảnh hiện tại, hai hạn chế đáng lưu ý cần được xem xét.

Latency realtime phụ thuộc vào thời gian khởi tạo GPU kernels trong bước warmup. Mặc dù đã được giảm xuống bằng cách warmup trước, latency P95 vẫn ở khoảng 380ms trên GPU, điều này chủ yếu do độ trễ công cụ deep learning hơn là vấn đề thuật toán.

Bộ nhớ trên mỗi phiên (~394MB, peak ~450MB) giới hạn số phiên đồng thời có thể chạy trên một GPU. Với 8GB VRAM, chỉ có thể chạy vài chục phiên song song, điều này có thể là nút thắt khi tải tăng.

Các cải tiến tương lai sẽ tập trung vào quantization FP16 để giảm bộ nhớ model, FlashAttention-2 để tăng tốc độ, và mở rộng dual-model orchestration cho streaming. Các cơ hội này được ghi chép trong roadmap công nghệ.


Chương tiếp theo (Chương 4) sẽ trình bày nền tảng lý thuyết và các công trình liên quan mà hệ thống này được xây dựng trên, bao gồm bối cảnh ASR 2026, chiến lược dual-model, và các kỹ thuật xử lý tiếng Việt chuyên biệt.
