# Đánh giá sản phẩm — 23/09/2026

## Audit Report

Phạm vi: source tại `8d98ef8`, docs và triển khai `https://192.168.200.35:8443/`. Kiểm tra trực tiếp bằng Chromium headless/Playwright và API với tài khoản được người dùng cung cấp. Preview tích hợp mở được tab nhưng snapshot lỗi; chuyển sang Chromium riêng. Không lưu token/mật khẩu vào artifact.

Kết luận: sản phẩm đã có chuỗi chức năng hữu ích cho biên bản họp nội bộ; giao diện Workspace teal đã lên deployment. Điểm yếu chính nằm ở vòng đời tác vụ, tính nhất quán dữ liệu và trải nghiệm phục hồi. Chưa có đủ bằng chứng để chứng nhận vận hành dài hạn/nhiều người dùng hoặc chất lượng tiếng Việt.

### Bằng chứng mới trên deployment

| Kiểm tra | Kết quả | Giới hạn |
|---|---|---|
| Đăng nhập | 200, UI vào dashboard | Một tài khoản admin |
| Danh sách cuộc họp | 10 bản ghi truy cập được, tất cả completed | Snapshot tại thời điểm audit |
| ID 205 và 207 | 404 với cùng tài khoản | Không kết luận đã xóa hay thay đổi phạm vi quyền; không sửa hai bản ghi |
| Backend / STT health | 200, STT status ok | Health không chứng minh độ chính xác hay công suất |
| JS/CSS deployment | Khớp file local sau chuẩn hóa newline | Chưa xác minh SHA binary Go/Python |
| Dashboard, tạo cuộc họp, ASR settings, settings, dịch thuật | Render ở 1440px và 390px, không overflow toàn trang | Không đo đầy đủ contrast/screen reader; route table là fragment, không tính thành trang độc lập |
| Detail 218 | Không còn `%!`; player function tồn tại | Kiểm tra một cuộc họp |
| Play thật | Sau chờ 8s, currentTime 6.77s, readyState 4, không media error | Không nghe/đánh giá nội dung audio |
| Detail light/dark × desktop/mobile | Không overflow | Không tương đương chứng nhận WCAG |
| Drawer mobile | Mở/đóng Escape đúng, trả focus về nút | Chromium, không thiết bị iOS/Android thật |
| Tạo cuộc họp, note CRUD | 201/201/200/200/200 | Fixture QA riêng; cuộc họp đã xóa 204 sau test |
| AI chat câu hỏi `giao ban` | 200, câu trả lời 211 ký tự, 1 citation | Chứng minh kết nối/inference; chưa xác minh tính đúng của citation |
| Summary templates | GET 200 | Chưa tạo/sửa template trong lượt này |
| Xuất Word | 200, ZIP signature đúng | Chưa mở Word kiểm tra bố cục |
| Page errors | Không có trong các phiên đã ghi nhận | Không phủ toàn bộ tương tác |
| Service worker | Phiên này không có registration/controller | TLS tự ký có thể ảnh hưởng; không quy kết nguyên nhân từ phép đo này |
| Go tests local | `go test ./... -count=1` PASS | Không thay thế E2E ASR/AI |

Artifact: [API/UI](product-audit-2026-09-23-evidence.json), [detail/AI/assets](product-audit-2026-09-23-detail.json), [workflows](product-audit-2026-09-23-workflows.json). Trong artifact API đầu, wrapper ghi status=0 cho HTTPError; chuỗi lỗi kèm theo xác nhận 404, đây không phải mã HTTP thật. Screenshot local: `docs/product-audit-2026-09-23-mobile.png` (bị quy tắc ignore ảnh loại khỏi git).

### Đang xử lý → Hoàn thành: cơ chế hiện tại

1. File async: Python nhận tác vụ; cuộc họp có TaskID. `GET /api/meetings/:id/status` gọi Python, nhận completed + result, lưu transcript rồi đổi cuộc họp sang completed.
2. Nâng cấp: cuộc họp chuyển sang upgrading. Cùng endpoint status gọi `pollUpgradingTask`, thay transcript khi thành công và đổi completed.
3. Nâng cấp thất bại/task 404: code hiện tại trả cuộc họp về completed và giữ transcript cũ. Completed trong trường hợp này KHÔNG có nghĩa nâng cấp thành công.
4. Mất kết nối ASR: tiếp tục hiển thị chờ và polling; không có giới hạn tuổi tác vụ trong handler.

Vì vậy không nên sửa trực tiếp status trong DB để giả lập thành công: có thể bỏ qua việc nhập kết quả ASR. Đồng bộ endpoint status là đường hiện có để hoàn tất tác vụ còn tồn tại. Nếu task đã mất, cần phân biệt giữ bản ghi cũ với chạy lại từ audio.

### Các phát hiện cần xử lý

**P1 — Banner nâng cấp không được chèn vào template hiện tại.** `backend/internal/handlers/meeting_handler.go:1476` dùng `strings.Replace` tìm `<div class="flex-1 overflow-hidden">`; chuỗi này không có trong `templates/meeting_detail.html`. Template bắt đầu bằng `.meeting-workspace`. Banner chứa HTMX polling nên việc không chèn làm mất cả tiến trình và cập nhật trạng thái sau khi reload detail. Xác nhận bằng đối chiếu source; chưa kích hoạt re-ASR trên cuộc họp thật để tránh ghi đè transcript. Đây là lỗ hổng hồi quy mà test table-status hiện tại không bao phủ.

**P1 — Hoàn tất công việc phụ thuộc HTTP request từ UI.** `meeting_handler.go:2717`, `:2852`: việc persist kết quả nằm trong handler status, không tìm thấy worker đối soát nền tương ứng. Đóng tab có thể để DB giữ trạng thái cũ. `server/cohere_server.py:289` lưu tasks trong dict; `:1261` trả 404 nếu task không còn. Restart làm mất registry trong RAM. Đây là cơ chế rủi ro đã xác minh từ code, chưa phải kết luận nguyên nhân của ID 205/207 vì chúng hiện không truy cập được.

**P1 — Có thể báo hoàn thành dù ghi transcript lỗi.** `meeting_handler.go:2936` đổi completed sau `ReplaceTranscript` chỉ log lỗi; nhánh upload bỏ qua lỗi `UpdateTranscript`; các lần `Save(meeting)` cũng không kiểm tra lỗi. Cần transaction/kiểm tra lỗi và xử lý idempotent trước khi công bố hoàn tất. Chưa fault-inject DB trong lượt này.

**P1 — FTS không backfill dữ liệu đã tồn tại.** `backend/internal/database/db.go:53`: tạo bảng và trigger nhưng không nạp transcript cũ. Search/chat dựa trên FTS có thể bỏ sót lịch sử sau upgrade. Không khẳng định DB production hiện thiếu bao nhiêu hàng vì chưa truy cập DB.

**P1 — Cấu hình khử nhiễu lệch contract.** Go gửi `use_webrtc_ns`, `use_spectral_gating` nhưng Python file/WS còn đọc `use_enhancement` (`meeting_handler.go:777`, `:2390`; `server/cohere_server.py:843`, `:1164`). Chọn checkbox mới không bảo đảm bật đúng nhánh xử lý. Cần contract test theo tổ hợp legacy/new flags.

**P2 — Pause timer vẫn tính thời gian đang tạm dừng.** `backend/public/static/js/app.js:1454` lấy Date.now trừ thời điểm bắt đầu; chỉ bù khi resume tại `:1337`. Timer nhảy lại sau resume; note tạo trong lúc pause có nguy cơ lệch timestamp. Xác nhận code, chưa thu lại phiên dài trong lượt này.

**P2 — PWA scope chưa phủ ứng dụng.** `app.js:230` register `/static/sw.js` không chỉ định scope. Scope mặc định /static/ không quản lý trang /. Lượt này không thấy registration, nên còn cần đo riêng lỗi TLS/registration; không gọi đây là offline-ready.

**P2 — Accessibility thiếu liên kết label.** DOM scan ghi nhận 10 input thiếu accessible label ở dashboard (checkbox hàng), 7 ở form tạo (bao gồm control trong tab ẩn), 2 ở settings, 1 ở dịch. Cần kiểm từng control, không coi đây là số lỗi WCAG đã chứng nhận. Source: `meeting_handler.go:1021` label không for, `:1186` checkbox không label, `:1690` textarea ghi chú chỉ placeholder, `:4096` action checkbox không tên truy cập.

**P2 — Mobile tốn nhiều chiều cao cho công cụ.** Ảnh 390px dark cho thấy header thao tác, 5 tab, chuyển chế độ, tìm kiếm và toolbar soạn thảo chiếm phần lớn màn hình đầu. Văn bản bắt đầu gần đáy. Không tràn ngang nhưng chưa tối ưu đọc/ghi chú khi đang họp.

**P2 — Citation chưa được kiểm chứng theo nội dung.** `backend/internal/services/meeting_chat_service.go:116` chỉ lọc meeting ID cho phép, quote không rỗng, timestamp không âm. Không đối chiếu quote/timestamp với segment. Một citation có mặt không chứng minh câu trả lời có căn cứ đúng.

**P2 — Lỗi AI trả HTTP 200.** `meeting_handler.go:3789` / SaveAISummary trả HTML lỗi bằng SendString khi provider thất bại. Người dùng thấy thông báo nhưng monitoring chỉ nhìn HTTP có thể ghi thành công. Không còn báo AI provider hỏng: chat đã PASS mới; summary generation chưa chạy lại.

## Đánh giá UI/UX, features và use case

| Mảng | Đánh giá | Hướng cải thiện |
|---|---|---|
| Workspace teal | Màu sắc nhất quán, chữ và nút rõ, light/dark/mobile đã có | Giữ hướng thiết kế; ưu tiên bố cục theo tác vụ |
| Dashboard/lịch sử | Thống kê và danh sách chạy được; raw trạng thái dễ gây hiểu nhầm | Bấm số đang xử lý để lọc đúng danh sách; trạng thái có thời gian cập nhật/lý do/việc tiếp theo |
| Ghi âm cuộc họp trực tiếp | Có realtime, pause, waveform, note và backup trong code; smoke lịch sử đã chạy | Sửa timeline pause; test mất mạng/restart/60 phút trước tuyên bố bền bỉ |
| File → biên bản | Hợp use case số hóa audio/video sẵn có | Hoàn tất nền, retry có giới hạn, không mất job khi restart |
| Đọc/sửa biên bản | Player thực chạy, editor và notes có giá trị | Mobile mặc định đọc; toolbar mở khi sửa; thao tác phụ vào menu |
| AI summary/chat | Chat đang hoạt động; có template và action items | Phân biệt bản nháp AI/bản đã duyệt; citation nhảy đúng segment; đánh giá độ đúng riêng |
| Theo dõi công việc | Model có assignee/due dạng string và done boolean | Phù hợp checklist trong họp; để thành task management cần owner user, ngày chuẩn, lọc quá hạn và vòng đời công việc |
| Dịch thuật/OCR | Trang truy cập được, có lựa chọn ngôn ngữ | Chưa benchmark dịch/OCR; là tiện ích phụ, không nên che luồng ghi âm–biên bản |
| Họp nội bộ có người duyệt | Use case phù hợp nhất hiện tại | Người dùng xác nhận tên người nói/quyết định trước xuất Word |
| Tra cứu tri thức nhiều cuộc họp | Có nền FTS/chat nhưng coverage/citation còn khoảng trống | Backfill trước, đo retrieval và dẫn nguồn rồi mới mở rộng |
| Ghi âm di động/offline | Chưa đủ bằng chứng tin cậy | PWA scope/TLS, recovery và test thiết bị thật là điều kiện cần |
| Nhiều tổ chức/đồng thời cao | Có tổ chức/quyền trong code; chưa load test | Không suy ra capacity từ MAX_SESSIONS=50; đo queue, GPU latency và quyền chéo tổ chức |

## Technologies và Design Decisions

**Community Standard:** giữ Go/Fiber + Python ASR + HTMX/Alpine; stack phù hợp server-rendered workflow và tách inference. HTMX hỗ trợ polling, nhưng polling chỉ nên hiển thị trạng thái, không làm chủ vòng đời công việc. Không có bằng chứng cần rewrite React.

**Community Standard:** tách trạng thái cuộc họp và trạng thái tác vụ nâng cấp. Cuộc họp có bản ghi dùng được ngay cả khi enhancement thất bại. Dùng job lưu bền vững, worker đối soát nền, transaction, cập nhật có điều kiện theo TaskID, retry có giới hạn. Với một máy chủ, bảng job trong DB là phương án nhỏ để đánh giá trước khi thêm message broker.

**Community Standard:** giữ SQLite nếu deployment một máy và tải ghi phù hợp. Đo lock/write contention, backup/restore và dung lượng trước quyết định PostgreSQL. SQLite chỉ có một writer tại một thời điểm; không dùng “có SQLite” làm bằng chứng sản phẩm yếu.

**Community Standard:** tách template dữ liệu có tên khỏi `fmt.Sprintf` dài và thay HTML bằng chuỗi. Hai lỗi detail đã cho thấy coupling này gây rủi ro. Bổ sung test handler thực cho từng trạng thái + browser parse/interaction.

**Community Standard:** monitoring cần job tuổi lớn nhất, completion/failure/retry, ASR realtime factor, p95 latency, recovery thành công và khả năng restore backup. Health=ok chỉ là một tín hiệu.

**Emerging Practice:** hybrid lexical/semantic retrieval kèm kiểm chứng citation theo segment cho câu hỏi liên cuộc họp. Chỉ triển khai sau khi sửa coverage FTS và có bộ câu hỏi đánh giá.

**Experimental:** AI tự giao việc/gửi biên bản hoặc nhận diện người nói tự động không cần duyệt. Chưa ưu tiên vì chưa có benchmark và có hậu quả nghiệp vụ khi sai.

## Research Summary

- [HTMX documentation](https://htmx.org/docs/): polling, server-rendered HTML; cơ sở giữ stack và tách update UI khỏi persist job.
- [SQLite appropriate uses](https://www.sqlite.org/whentouse.html): phù hợp local/application storage, giới hạn concurrent writers.
- [SQLite FTS5](https://www.sqlite.org/fts5.html): đồng bộ index và nội dung; code migration phải xử lý dữ liệu tồn tại trước trigger.
- [MDN service-worker register](https://developer.mozilla.org/en-US/docs/Web/API/ServiceWorkerContainer/register): scope mặc định theo thư mục script, secure context và mở rộng scope.
- [Web Interface Guidelines](https://github.com/vercel-labs/web-interface-guidelines/blob/main/command.md): labels, focus, feedback, responsive/theme. Áp dụng phù hợp tiếng Việt, không áp đặt quy tắc viết hoa tiếng Anh.
- UI/UX Pro Max local search `processing status feedback`: dùng hướng dẫn feedback loading/success/error; bỏ kết quả haptic không liên quan.

## Trade-offs

- Worker/job bền vững thêm logic vận hành nhưng bỏ phụ thuộc tab và cho phép phục hồi.
- Giữ transcript cũ khi nâng cấp lỗi bảo vệ giá trị đã có; UI phải nói rõ nâng cấp thất bại thay vì chỉ completed.
- Thu gọn toolbar mobile tăng một thao tác khi định dạng, đổi lại đọc và ghi chú dễ hơn.
- Không kích hoạt re-ASR/AI correction trên transcript thật giúp tránh ghi đè dữ liệu trong audit; vì vậy phát hiện nâng cấp dựa source, chưa end-to-end production.

## Files Added / Modified / Removed

- Added: báo cáo này và ba JSON evidence cùng ngày.
- Screenshot local nằm trong docs nhưng bị gitignore; không phải asset ứng dụng.
- Không sửa source hay cấu hình triển khai. Fixture cuộc họp/note vừa tạo đã dọn bằng API. AI chat đã được gọi một lần, không đổi provider.

## Known Limitations

Chưa chạy benchmark tiếng Việt WER/CER/diarization, phiên họp dài, đồng thời nhiều user, fault injection container, backup restore, cross-org audit đầy đủ, OCR/dịch hoặc AI summary regeneration. Chưa đo Core Web Vitals, đầy đủ contrast và screen reader. Chưa xác minh Go/Python binary hash. Không có LSP diagnostic trong phiên; không sửa mã ứng dụng, Go tests pass. Báo cáo 22/09 có smoke tests bổ sung nhưng không coi chúng là kết quả mới của 23/09.

## Next Steps — thứ tự ưu tiên

1. **Community Standard / P1:** sửa banner upgrade + test handler; chuyển hoàn tất sang nền, persist task, kiểm tra lỗi lưu và chống xử lý trùng. Acceptance: đóng tab/restart vẫn có kết quả hoặc lỗi có thể phục hồi; không báo thành công khi DB write lỗi.
2. **Community Standard / P1:** migration backfill FTS và ASR enhancement contract tests. Acceptance: tìm được transcript có trước migration; từng cấu hình bật đúng pipeline.
3. **Community Standard / P2:** timeline pause, retry/error UX, accessible labels, toolbar mobile và PWA. Acceptance: note bám thời gian audio; thao tác bàn phím có tên/focus; offline được test với TLS tin cậy.
4. **Community Standard / release gate:** bộ audio tiếng Việt có reference, phiên 60 phút, disconnect/restart/recovery, restore backup, nhiều user và kiểm tra quyền. Đặt SLO sau baseline đo được.
5. **Emerging Practice:** nâng chất lượng retrieval/citation; chỉ sau khi core workflow đạt gate trên.
