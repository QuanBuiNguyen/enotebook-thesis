# 03. Nền tảng lý thuyết và nghiên cứu liên quan

**Thuộc bộ tài liệu**: E-Notebook — thiết kế hệ thống
**Nội dung**: Khảo sát và lựa chọn model ASR, VAD, diarization + speaker memory, deduplication, dual-model orchestration, post-processing tiếng Việt, benchmark.

> Nguồn: `docs/research/*.html` + phân tích code `cohere_asr/`.


## 1. Khảo sát và cơ sở lựa chọn model

Các model được khảo sát gồm Cohere Transcribe, Nemotron 3.5 (NVIDIA), Qwen3-ASR (Alibaba) và Gipformer. Việc lựa chọn model được đánh giá theo ba tiêu chí: chất lượng phiên âm, latency, và khả năng triển khai trên GPU/CPU.

Cohere Transcribe đứng đầu bảng xếp hạng Open ASR Leaderboard với độ chính xác cao nhất trên nhiều ngôn ngữ. Nemotron 3.5 nổi bật với khả năng streaming token-efficient, giảm độ trễ trong các ứng dụng thời gian thực. Qwen3-ASR tập trung vào tốc độ xử lý, phù hợp cho các tình huống yêu cầu latency cực thấp. Gipformer, dù chưa đạt đỉnh trên benchmark đa ngôn ngữ, lại cho thấy sức mạnh đặc biệt trên tiếng Việt: đứng thứ nhất trên 9 trong 12 benchmark tiếng Việt công khai.

Bảng 4.1 tổng hợp kết quả khảo sát và quyết định lựa chọn:

| Model | Đặc điểm | Lý do khảo sát | Kết quả đánh giá | Quyết định |
|---|---|---|---|---|
| **Cohere Transcribe** | #1 Open ASR Leaderboard | Baseline chất lượng | Chính xác nhất, cần GPU | **Chọn — model chính** |
| Gipformer | #1 trên 9/12 benchmarks tiếng Việt | Baseline tốc độ / CPU | Nhanh, nhẹ, chạy edge | **Chọn — model phụ (dual)** |
| Nemotron 3.5 | Streaming, token-efficient | So sánh streaming | Chưa vượt trội so với Cohere | Không chọn |
| Qwen3-ASR | Tốc độ cao | So sánh latency | Trùng vai trò với Gipformer | Không chọn |

Các nghiên cứu bổ trợ cho xử lý tiếng Việt bao gồm nom-vn (chuẩn hóa Unicode và từ viết tắt), dragonSwing (dấu câu và viết hoa), AdaCS (xử lý code-switching tiếng Việt-Anh), và ChunkFormer của Zalo AI (streaming chunking, chưa có benchmark công khai).


## 2. Kiến trúc Dual-Model: giải quyết trade-off chất lượng và tốc độ

### 2.1 Động lực thiết kế

Xét về bản chất, một model ASR đơn lẻ không thể đồng thời tối ưu hóa chất lượng và tốc độ. Cohere cung cấp độ chính xác cao nhất nhưng yêu cầu GPU và có RTF (Real-Time Factor) chậm hơn. Gipformer chạy nhanh hơn, nhẹ hơn, có thể hoạt động trên CPU, nhưng độ chính xác thấp hơn Cohere.

Thay vì chọn một trong hai, hệ thống triển khai chiến lược dual-model: chạy song song cả hai backend, sau đó chọn kết quả dựa trên mức độ đồng thuận (agreement) giữa hai model. Nếu hai model đồng ý cao (văn bản tương tự), kết quả được chấp nhận với độ tin cậy cao. Nếu bất đồng, hệ thống ưu tiên model có độ chính xác đã biết cao hơn (Cohere) hoặc từ chối kết quả và yêu cầu xác nhận thủ công.

![Hình 4.1. Kiến trúc dual-model: hai backend chạy song song, orchestrator so sánh agreement score và chọn kết quả tối ưu.](figures/fig-dual-model.png)

### 2.2 Thành phần triển khai

Pipeline được tổ chức trong `dual_model_engine.py`, nơi `DualModelEngine` điều phối hai backend. `CohereASR` (`cohere_backend.py`) là backend chất lượng cao chạy trên GPU. `GipformerBackend` (`gipformer_backend.py`) là backend nhanh, nhẹ, chạy qua ONNX runtime sherpa-onnx. `DualModelTranscriptionEngine` kết nối abstraction này vào `TranscriptionEngine` chung.

Bảng 4.2 tóm tắt vai trò:

| Thành phần | Chức năng |
|---|---|
| `CohereASR` | Model chất lượng cao, GPU |
| `GipformerBackend` | Model nhanh, nhẹ, CPU/edge |
| `DualModelEngine` | Orchestrator, `compute_agreement()` |
| `DualModelTranscriptionEngine` | Kết nối vào abstraction chung |

### 2.3 Chiến lược chọn lựa

Đối với file transcription, bốn chiến lược được hỗ trợ. Chiến lược `cohere` chỉ sử dụng Cohere. Chiến lược `gipformer` chỉ sử dụng Gipformer. Chiến lược `dual_cohere` (mặc định) chạy song song và ưu tiên kết quả Cohere khi bất đồng. Chiến lược `dual_auto` chạy song song và chọn theo agreement score tự động.

Đối với realtime streaming, khi `use_dual_model=true` và có Gipformer backend, `RealtimeTranscriber` được bọc trong dual-mode. Tuy nhiên, theo code hiện tại (`server/realtime_adapter.py`, comment "Realtime uses a single model; legacy dual strategies forced to cohere"), mọi chiến lược `dual_cohere`/`dual_auto` đều bị ép về `cohere` khi vào realtime — realtime luôn chạy single-model với Cohere. Các chiến lược dual chỉ được áp dụng cho file transcription (offline), nơi `transcribe_dual` chạy song song hai backend và chọn kết quả theo agreement.


## 3. VAD Chunking: phân đoạn audio theo phát hiện giọng nói

### 3.1 Vai trò của VAD trong streaming

Voice Activity Detection (VAD) đóng vai trò quan trọng trong việc chia audio stream thành các đoạn (chunk) có lời nói. Thay vì phiên âm toàn bộ stream liên tục, VAD cho phép hệ thống xác định ranh giới câu tự nhiên, giảm số lần gọi ASR model, cải thiện latency, và tránh phiên âm đoạn im lặng không cần thiết.

![Hình 4.2. VAD chunking: audio stream được phân tích qua VAD, tạo chunk chỉ chứa lời nói, overlap 0.4s giữa các chunk để tránh mất chữ đầu câu.](figures/fig-vad-chunking.png)

### 3.2 Hai triển khai VAD

Hệ thống hỗ trợ hai triển khai VAD. Silero VAD (`vad_utils.py`) là triển khai chính, sử dụng model 6.2.1 xử lý các chunk 512-sample với trạng thái nội bộ. Các class `VADIterator` và `FixedVADIterator` cung cấp probability smoothing và speech padding 400ms để tránh cắt đầu câu. TEN VAD (`ten_vad.py`) là lựa chọn thay thế, có thể được chọn qua cấu hình `vad_type`.

### 3.3 Xây dựng chunk realtime

`StreamingVADChunkBuilder` tổ chức luồng xử lý realtime. `AudioChunk` là đơn vị xử lý cơ bản. Chunk được tạo khi một trong ba điều kiện xảy ra (mã nguồn `get_ready_chunks` trong `chunk_builder.py`): (1) audio tích lũy đạt tới `chunk_size` — mục tiêu độ dài chunk; (2) phát hiện khoảng im lặng (silence gap) giữa các câu; (3) buffer vượt `buffer_max_duration` — forced flush chống buffer phình vô hạn. Nếu buffer chưa từng chứa speech, chunk bị loại (noise guard) và không được đưa vào ASR.

Overlap 0.4 giây giữa các chunk liên tiếp bù đắp việc mất đầu câu khi cắt. `min_chunk_size` 0.6 giây loại bỏ các chunk quá ngắn không đủ thông tin để phiên âm. `silence_threshold` 0.6 giây ngắt chunk khi phát hiện im lặng đủ dài, đảm bảo ranh giới chunk khớp với ranh giới câu tự nhiên.

Bảng 4.3 tham số VAD realtime (giá trị mặc định phía server — `server/cohere_server.py`):

| Tham số | Giá trị mặc định | Ý nghĩa |
|---|---|---|
| `vad_threshold` | 0.38 | Độ nhạy phát hiện giọng nói |
| `chunk_size` | 3.0s | Độ dài chunk tối đa |
| `min_chunk_size` | 0.6s | Độ dài chunk tối thiểu |
| `chunk_overlap` | 0.4s | Độ chồng lấp giữa các chunk |
| `buffer_max_duration` | 6.0s | Buffer audio tối đa |
| `silence_threshold` | 0.6s | Im lặng tối thiểu để ngắt chunk |

> Ghi chú: giá trị trên là default của server (`--chunk-size 3.0`, `--silence-threshold 0.6`, `--min-chunk-size 0.6`, `--chunk-overlap 0.4`, `--vad-threshold 0.38`). Các giá trị này được truyền vào `RealtimeConfig` tại `server/realtime_adapter.py` (class default của `RealtimeConfig` trong `cohere_asr/realtime_transcriber.py` thấp hơn — `max_chunk_size=1.2s`, `silence_threshold=0.5s` — nhưng luôn bị ghi đè bởi giá trị server). Client có thể ghi đè từng tham số qua metadata trong frame WebSocket đầu tiên.


## 4. Deduplication: loại bỏ văn bản chồng lấp giữa chunk

Việc overlap giữa các chunk, kết hợp với ranh giới VAD không hoàn hảo, dẫn đến hiện tượng văn bản trùng lặp giữa các chunk liên tiếp. Ví dụ, nếu chunk 1 kết thúc bằng "xin chào" và chunk 2 bắt đầu từ 0.4 giây trước điểm đó, chunk 2 có thể lại phiên âm "chào các bạn", dẫn đến "chào" xuất hiện hai lần.

`StreamingDeduplicator` (`deduplication.py`) giải quyết vấn đề này bằng n-gram matching. Core engine `DeduplicationEngine` phát hiện overlap n-gram giữa văn bản mới và văn bản trước, sau đó loại bỏ phần trùng. `StreamingDeduplicator` tích hợp vào pipeline realtime, duy trì buffer văn bản trước đó và so khớp với mỗi chunk mới.

Dedup được điều khiển bởi flag `enable_streaming_dedup`, mặc định **tắt**. Khi flag tắt, server **ép buộc** `use_dedup=False` ngay cả khi client yêu cầu bật qua metadata (`server/cohere_server.py` — `if not feature_manager.is_enabled("enable_streaming_dedup"): use_dedup = False`). Khi flag bật, client có thể bật/tắt dedup qua metadata `use_dedup`. Lý do dedup mặc định tắt là dedup có thể gây mất văn bản khi các tham số overlap chưa được tối ưu hóa cho từng điều kiện audio. Độ nhạy được cấu hình qua `dedup_overlap`.


## 5. Diarization và Speaker Memory: nhận diện và nhớ người nói

### 5.1 PyAnnote 4.x: phân diarization streaming

PyAnnote 4.x (`pyannote.audio>=4.0.7`) cung cấp khả năng diarization streaming, một cải tiến đáng kể so với các phiên bản trước. Thay vì đợi toàn bộ audio kết thúc, `StreamingDiarization` (`streaming_diarization.py`) chạy `DiarizationProcessor` (`diarization.py`) theo khoảng thời gian cố định (mặc định 8 giây), cập nhật nhãn speaker liên tục.

Model sử dụng là `pyannote/speaker-diarization-community-1`, một model cộng đồng được huấn luyện trên nhiều dataset. Model này không yêu cầu số lượng speaker trước, tự động phát hiện số speaker qua clustering embedding.

![Hình 4.3. Speaker memory: embedding speaker mới được so khớp với embedding đã lưu trong ChromaDB, trả về nhãn ổn định xuyên phiên.](figures/fig-speaker-memory.png)

### 5.2 Luồng streaming diarization

Khi một session WebSocket mở, hệ thống bắt đầu tích lũy audio buffer. Sau khi buffer đạt `diarization_min_audio` (mặc định 5.0 giây), lần chạy diarization đầu tiên được thực hiện. Mỗi `diarization_interval` (mặc định 8.0 giây) tiếp theo, `DiarizationProcessor` chạy trên toàn bộ buffer tích lũy, gán nhãn speaker cho từng segment.

Embedding speaker được trích xuất từ mỗi segment, sau đó được truyền vào `SpeakerMemory` (`speaker_memory.py`). `SpeakerMemory` truy vấn ChromaDB collection để so khớp embedding mới với embedding đã lưu, sử dụng cosine similarity. Nếu tìm thấy match (similarity cao hơn ngưỡng), speaker được gán nhãn ổn định. Nếu không, một nhãn speaker mới được tạo và lưu vào ChromaDB.

Kết quả cuối cùng được cập nhật vào `TranscriptionResult.speakers`, cung cấp danh sách speaker và thời gian họ nói.

### 5.3 Speaker Memory: bộ nhớ xuyên phiên

Speaker Memory cho phép hệ thống nhận diện speaker quen thuộc xuyên suốt các cuộc họp khác nhau. Embedding được lưu trữ trong ChromaDB collection, scoped theo `org_id` và `user_id`, đảm bảo người dùng chỉ nhìn thấy speaker trong tổ chức của họ.

Việc nhận diện xuyên phiên mang lại lợi ích thực tế: nếu một khách hàng thường xuyên tham gia cuộc họp, hệ thống có thể tự động gán đúng nhãn cho họ mà không cần nhập lại tên. Điều này đặc biệt hữu ích trong bối cảnh doanh nghiệp, nơi các cuộc họp lặp lại với cùng một nhóm người.


## 6. Token Commitment: quyết định khi nào văn bản được "chốt"

Trong streaming ASR, model sinh văn bản liên tục khi audio đến. Tuy nhiên, không phải mọi token đều ổn định ngay lập tức. Model có thể sửa đổi token trước đó khi có thêm ngữ cảnh. Điều này tạo ra vấn đề: khi nào token được coi là "final" và có thể hiển thị cho người dùng mà không sợ thay đổi?

`TokenCommitter` (`token_committer.py`) giải quyết vấn đề này bằng ba điều kiện chốt. Thứ nhất, nếu token có confidence cao (vượt ngưỡng), nó được chốt ngay. Thứ hai, nếu token nhất quán qua nhiều lần decode (context agreement), nó được chốt. Thứ ba, nếu buffer không phát triển sau một khoảng thời gian (`force_commit_timeout`, mặc định 2.5 giây), tất cả token trong buffer được chốt để tránh UI bị "kẹt".

Kết quả là `TranscriptionResult` gồm hai phần: `committed_text` (văn bản đã chốt, không thay đổi) và `buffer_text` (văn bản đang pending, có thể thay đổi). UI hiển thị `committed_text` (final) và `buffer_text` (pending).


## 7. Post-Processing tiếng Việt: chuẩn hóa, sửa dấu, dấu câu

Model ASR mặc định không sinh dấu câu, viết hoa, hoặc xử lý các đặc thù tiếng Việt như từ viết tắt. Pipeline post-processing (`text_postprocess.py`) bổ sung các bước này.

Bước 1 là chuẩn hóa Unicode và từ viết tắt bằng nom-vn. Bước 2 sửa dấu và chính tả tiếng Việt bằng model `nrl-ai/vn-spell-correction-base` (SpeechBrain). Bước 3 thêm dấu câu và viết hoa bằng dragonSwing.

Pipeline được bật qua metadata `use_postprocess` và `postprocess_model` (mặc định `tourmii`). `ViBertCAPUProcessor` thực hiện viết hoa tự động. `PostProcessor` tổng hợp toàn bộ pipeline.


## 8. Noise Enhancement: làm sạch audio trước VAD

Audio thô từ microphone thường chứa tiếng ồn môi trường và biến động âm lượng. Việc làm sạch audio trước khi đưa vào VAD giúp VAD chính xác hơn, giảm false positive (phát hiện nhầm tiếng ồn là giọng nói) và false negative (bỏ sót giọng nói thật).

`WebRTCNoiseGain` (`noise_gain.py`) cung cấp noise suppression và auto gain control. Spectral gating giảm noise tĩnh (hiss, hum). Auto gain control chuẩn hóa mức âm lượng, đảm bảo audio không quá nhỏ hoặc quá lớn.

Enhancement được bật qua `use_enhancement`, chạy ở đầu pipeline (`insert_audio`) — trước VAD, VAD chunking, và ASR.


## 9. Benchmark và hiệu năng: kết quả đo lường

### 9.1 Phương pháp đo

Hệ thống được đo lường qua nhiều script benchmark trong thư mục `tests/`. `benchmark_realtime_simple.py` đo latency realtime cơ bản. `compare_wer_cer.py` so sánh Word Error Rate (WER) và Character Error Rate (CER) giữa các cấu hình. `parameter_tuner.py` tìm kiếm tham số tối ưu. `test_dataset_runner.py` chạy toàn bộ dataset. `analyze_detailed.py` và `analyze_high_wer.py` phân tích lỗi chi tiết.

### 9.2 Kết quả chính

Bảng 4.4 tổng hợp các chỉ số hiệu năng đo được trên GPU NVIDIA RTX 3060:

| Chỉ số | Giá trị đo |
|---|---|
| Latency P50 | ~200 ms |
| Latency P95 | ~380 ms |
| Latency P99 | ~580 ms |
| Error rate | ~0.43% |
| Bộ nhớ trung bình mỗi phiên | ~394 MB |
| Bộ nhớ peak | ~450 MB |
| RTF (Real-Time Factor) | ~0.04x |
| Số phiên đồng thời trên một GPU | 50–80 |

Latency P95 380ms thấp hơn mục tiêu 500ms, cho thấy hiệu năng đáp ứng yêu cầu realtime. RTF 0.04x có nghĩa là xử lý 1 giây audio chỉ mất 0.04 giây, để lại margin lớn cho spike traffic. Bộ nhớ ~394MB mỗi phiên cho phép chạy ~20 phiên trên GPU 8GB, hoặc 50-80 phiên trên GPU 32GB (A100).

*(Nguồn: README.md Performance Summary, các script benchmark trong tests/)*


## 10. Hướng phát triển: cơ hội cải tiến

Các cơ hội cải tiến đã được xác định nhưng chưa triển khai trong phiên bản hiện tại.

FP16 quantization có thể giảm bộ nhớ model xuống 50%, tăng gấp đôi số phiên đồng thời trên cùng một GPU. FlashAttention-2 có thể cải thiện tốc độ inference 20-30% mà không làm giảm độ chính xác. Worker pool hiện tại chỉ có 2 workers, có thể được tối ưu động dựa trên tải hệ thống. LLM post-correction có thể sửa lỗi ngữ nghĩa mà ASR model không nắm bắt được. Fine-tuning từ correction dataset (active learning pipeline đã được xây dựng) có thể cải thiện độ chính xác trên dữ liệu domain-specific. Code-switching (AdaCS) có thể xử lý tốt hơn các cuộc họp lẫn tiếng Việt và tiếng Anh.

*(Nguồn: `docs/research/improvement-opportunities.html`, `active-learning-pipeline.html`)*

Các cơ hội này sẽ được ưu tiên trong roadmap tiếp theo, đặc biệt là FP16 quantization do tác động trực tiếp lên khả năng mở rộng.


Chương tiếp theo (Chương 5) sẽ trình bày các hợp đồng API và mô hình dữ liệu, mô tả chi tiết cách các lớp giao tiếp tương tác và cách dữ liệu được lưu trữ và quản lý.
