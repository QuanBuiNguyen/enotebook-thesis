# Product hardening — 25/09/2026

## Audit Report

Triển khai theo phạm vi người dùng duyệt từ [audit 23/09](product-audit-2026-09-23.md). Giữ Workspace teal, HTMX/Alpine, Go/Fiber, SQLite và Python ASR. Chưa triển khai lên server thật; các phép thử thay đổi dữ liệu trong lượt sửa này dùng DB/upload tạm trên localhost.

| Vấn đề | Thay đổi |
|---|---|
| Nâng cấp mất banner | Chèn banner độc lập với class wrapper của template; test gọi handler thật |
| Hoàn tất phụ thuộc tab | Worker nền đọc danh sách tác vụ lưu trong meeting, poll ASR và nhập kết quả; GET status chỉ đọc DB |
| ASR restart mất kết quả | SQLite task store trong volume `asr-transcripts`; giữ terminal results, active tasks khi restart chuyển failed có thông báo thử lại |
| Báo xong dù lưu lỗi / ghi trùng | Transaction cho transcript, speakers và status; conditional update theo meeting + TaskID + active status; rollback khi DB write lỗi; bỏ rich text cũ sau thay transcript |
| Kết quả task cũ / request upgrade đồng thời | Kết quả cũ bị từ chối; gắn task mới bằng compare-and-set thay Save cả meeting |
| Chờ vô hạn / mất task | 404, failed, completed thiếu result đều thành lỗi rõ ràng; task quá 24h kết thúc với lỗi; có thời điểm bắt đầu/kiểm tra bền vững |
| Nâng cấp thất bại | Chỉ trở lại completed nếu có transcript cũ; vẫn lưu TaskError và hiển thị cảnh báo. Không có transcript thì failed |
| File xử lý đồng bộ | Chỉ đổi completed sau transaction lưu transcript, trả lỗi khi lưu không thành công |
| FTS bỏ dữ liệu cũ | Backfill một lần trong transaction, có migration marker và chống duplicate; trigger tiếp tục đồng bộ bản mới |
| Khử nhiễu checkbox không có hiệu lực | Map effective realtime/file flag vào `use_enhancement` mà Python đang đọc; không thay pipeline inference |
| Timer pause | Đóng băng tại thời điểm pause; bù khoảng dừng khi resume |
| Recovery gọi lặp / sai cuộc họp | Scan có khóa chống tái nhập; bỏ scan đệ quy; upload nhận meeting ID tường minh |
| Backup đoạn cuối | Capture meeting ID khi bắt đầu, serialize clear/write, chờ ghi xong trước khi resolve stop; báo lỗi lưu dự phòng thay vì im lặng |
| PWA scope | Phục vụ `/sw.js`, đăng ký scope `/`, gỡ registration `/static/` cũ; cache thêm runtime vendor và dùng network-first |
| HTTP lỗi AI trả thành công | Summary GET/POST trả 502 khi provider lỗi, POST trả 500 khi lưu lỗi; HTMX vẫn hiển thị HTML lỗi và không toast thành công |
| Citation không kiểm chứng | Lọc quote phải có trong segment và timestamp phải thuộc segment; không có citation hợp lệ thì trả thông báo chưa xác minh |
| Lịch sử khó tìm việc đang chạy | Thêm filter trạng thái, processing bao gồm upgrading |
| Mobile/editor/accessibility | Thu gọn thanh công cụ bằng details/summary; bổ sung tên truy cập cho control/checkbox/password/dịch/note; trạng thái microphone thất bại có hướng dẫn |

## Research Summary

Các sửa lỗi áp dụng **Community Standard**: durable state, transaction, conditional update/idempotency, explicit error state, migration có kiểm soát, accessible names, semantic disclosure, regression testing. Không thêm framework, broker hoặc mô hình AI mới.

- [GORM transactions](https://gorm.io/docs/transactions.html): dùng transaction handle cho mọi thao tác, lỗi trả về rollback.
- [Python sqlite3](https://docs.python.org/3/library/sqlite3.html): parameter binding và commit/rollback. Context manager connection không tự đóng connection; task store đóng rõ ràng để tránh giữ file trên Windows.
- [SQLite FTS5](https://www.sqlite.org/fts5.html): index và trigger cần đồng bộ dữ liệu đã tồn tại.
- [HTMX polling](https://htmx.org/attributes/hx-trigger/): giữ polling cho hiển thị, không làm chủ việc hoàn tất tác vụ.
- [Service worker registration](https://developer.mozilla.org/en-US/docs/Web/API/ServiceWorkerContainer/register): scope theo script URL, yêu cầu secure context.
- [Web Interface Guidelines](https://github.com/vercel-labs/web-interface-guidelines/blob/main/command.md): nhãn truy cập, focus và feedback; áp dụng UI/UX Pro Max cho feedback và mobile.

## Design Decisions

- Dùng meeting rows làm danh sách tác vụ bền vững phía Go, tận dụng TaskID có sẵn; Python giữ snapshot task/result trong SQLite riêng. Không thêm Redis/Celery.
- Chỉ một tiến trình ASR sở hữu mỗi task-store path. Khi restart, không tự chạy lại một công việc GPU mà người dùng có thể đã thay đổi; báo interrupted và cho phép thử lại từ audio.
- Worker Go chạy mỗi 3 giây, tối đa 100 task mỗi lượt, lần kiểm tra cũ nhất trước. HTTP polling có timeout 10 giây; giới hạn tuổi task 24 giờ tính từ TaskStartedAt, không bị kéo dài bởi UpdatedAt.
- So sánh TaskID/state bên trong transaction trước ghi transcript để bảo vệ retry mới và xử lý nhiều poller.
- Không cache API, audio hay transcript trong service worker. Offline ở đây là shell + backup thiết bị, không phải đầy đủ backend/offline ASR.
- Citation validation xác minh tồn tại của nguồn, không chứng minh mọi suy luận trong câu trả lời đúng; chưa thêm semantic retrieval mới.

## Verification

### Đã thấy lỗi trước sửa

- Detail handler thiếu `hx-get=/api/meetings/:id/status` với upgrading.
- FTS migration test tìm được 0 transcript cũ thay vì 1.
- Contract test: spectral=true nhưng legacy parameter vẫn false.
- JS pause test: elapsed=15 thay vì 5; recovery thất bại vẫn gọi scan tiếp.
- Citation test giữ cả quote bịa và timestamp=999 ngoài đoạn nguồn.
- Archive test ghi nhầm sang meeting ID mới (20 thay vì ID ban đầu 10).
- Task store Windows test phát hiện connection chưa đóng; đã sửa context manager đóng connection.

### Kết quả sau sửa

| Kiểm tra | Kết quả |
|---|---|
| `go test ./... -count=1` | PASS handlers/models/services |
| `go vet ./...` | PASS |
| `go build ... ./cmd` | PASS |
| Python unittest `test_task_store.py` | 2 PASS: restart/terminal retention/interruption/deletion, detached result |
| Python compile `cohere_server.py`, `task_store.py` | PASS |
| Node test `recording_state.test.cjs` | 3 PASS: pause timeline, failed recovery, archive identity/write drain |
| Node syntax app.js/sw.js | PASS |
| Chromium `test_workspace.py` | 8 PASS, lần cuối 21.437s |
| HTTP async integration localhost + ASR giả lập | Upload qua endpoint thật; không mở browser, không gọi status; GET meeting thấy completed trong 1.5s |
| Mobile screenshot 390px | Toolbar đóng mặc định, không overflow; đầu editor tại y=665.5; nội dung dài vẫn cuộn được |
| `git diff --check` | PASS; chỉ cảnh báo LF/CRLF |

Go regression coverage: DB write failure rollback, không áp dụng result hai lần, từ chối TaskID cũ, worker chạy không cần browser, giữ transcript cũ khi task mất, timeout, không completed khi chưa có transcript, read-only status, filter upgrading, provider failure status, FTS backfill/update trigger, enhancement flags, valid citations.

Browser coverage: login error; drawer/Escape/focus; Play và note seek; tab switching; light/dark ở nhiều kích thước; admin forms/mobile scroll; microphone denied/upload fallback; accessible control names; service worker scope root và reload offline có HTMX/Alpine. Một lần suite bắt assertion focus quá sớm trước Alpine `$nextTick`; test đã đổi sang đợi focus thực, lần chạy cuối cả 8 pass.

Môi trường: `http://127.0.0.1:8097`, SQLite/upload trong `%TEMP%/enote-hardening-*`, STT/AI test ở loopback 8099; không dùng cấu hình provider production. Screenshot `%TEMP%/enote-hardening-mobile.png` không phải asset sản phẩm. Không có công cụ LSP; dùng compiler/vet/syntax/browser thay thế.

## Files Added / Modified / Removed

- Added: `backend/internal/handlers/asr_tasks.go`, `asr_tasks_test.go`, `asr_contract_test.go`; `backend/internal/services/asr_task.go`, `asr_task_test.go`; `server/task_store.py`; `tests/test_task_store.py`; `tests/ui/recording_state.test.cjs`; báo cáo này.
- Modified: Go main, meeting model/service/handler, database migration, chat service/tests, detail/FTS tests; dashboard template, settings/utilities handlers; app.js/app.css/sw.js; CPU/GPU Compose; Python server; browser tests.
- Removed: phần nhập kết quả trùng lặp trong HTTP polling handlers. Không xóa file, dữ liệu người dùng, volume hay cấu hình AI.
- Giữ nguyên các artifact audit 23/09 đang có trong worktree. Không commit/push/deploy tự động.

## Trade-offs

- SQLite task store tăng I/O ở lúc submit/finalize; đổi lại kết quả sống qua restart. Đang chạy bị ngắt cần retry thủ công, không tự resume audio giữa chừng.
- Polling worker tuần tự và có giới hạn batch phù hợp deployment hiện tại; nhiều tác vụ khi ASR chậm có thể tăng độ trễ cập nhật. Chưa tuyên bố capacity từ MAX_SESSIONS.
- Compare-and-set chống ghi đè khi submit đồng thời, nhưng hai request vượt UI vẫn có thể tạo một job upstream không được gắn vào meeting; chưa bảo đảm exactly-once submission.
- Việc backfill chạy lúc startup có thể kéo dài lần upgrade đầu trên DB lớn; marker ngăn lặp toàn bộ ở lần sau.
- Citation chặt hơn có thể từ chối câu trả lời thiếu segment/timestamp hợp lệ; an toàn hơn việc giữ citation bịa.
- Định dạng/lưu editor cần mở nhóm công cụ; đổi lại bớt chiếm màn hình mobile.

## Known Limitations

- Chưa deploy, chưa chạy ASR GPU thật sau thay đổi; Python environment local thiếu các dependency server đầy đủ (ví dụ jwt). Test task store độc lập và compile Python không thay thế test inference.
- Chưa benchmark WER/CER/diarization tiếng Việt, nhiều người dùng, phiên 60 phút, browser crash hoặc khôi phục toàn bộ backup máy chủ. Không coi các việc này đã pass.
- Task/results được giữ trên volume; chưa có retention tự động. Có API delete task terminal. Không phục hồi được registry đã mất trước khi nâng cấp này.
- File archive cũ thiếu hoặc từng lưu thất bại không được tạo lại bằng sửa status. Khi không có audio nguồn, cần tải lại tệp.
- PWA cần TLS được thiết bị tin cậy. Shell offline không tạo mới cuộc họp trên server và không chạy ASR offline. Chưa kiểm tra Safari/iOS thật hoặc cấp chứng nhận accessibility.
- UI hẹp đã giảm toolbar nhưng header/tabs vẫn có thể được tinh chỉnh thêm qua phản hồi sử dụng; chưa thay toàn bộ template fmt.Sprintf sang named templates.

## Next Steps

1. **Community Standard:** triển khai bằng quy trình Compose hiện có sau khi lưu bản backup DB/volume theo quy trình vận hành. Lệnh người dùng quen dùng vẫn là `docker compose up -d --build`; không thêm no-cache. Cả backend và ASR cần build lại để nhận worker/task-store.
2. **Community Standard:** smoke trên server: upload file → rời tab → quay lại completed; restart ASR lúc job chạy → lỗi retry rõ ràng; retry từ audio; tìm transcript trước upgrade; Play/summary/chat/mobile.
3. **Community Standard:** đo tải/GPU và restore drill trên dữ liệu thử trước khi cam kết SLO/production capacity.
4. **Emerging Practice:** semantic retrieval hoặc AI tự động hóa nghiệp vụ chỉ xét sau khi core workflow và citation đạt bộ đánh giá riêng.
