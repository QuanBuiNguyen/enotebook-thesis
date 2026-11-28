# E-Notebook — thiết kế nâng cấp giao diện

**Trạng thái:** người dùng đã duyệt Workspace teal. Đã triển khai trong source; xem [báo cáo kiểm chứng](ui-refresh-2026-09-23-report.md). Chưa deploy.

## Mục tiêu và phạm vi

Nâng cấp toàn bộ ngôn ngữ giao diện trên stack Go/Fiber + HTMX + Alpine hiện có: đăng nhập, shell/điều hướng, dashboard, tạo cuộc họp/upload, ghi âm trực tiếp, chi tiết transcript/audio/notes/summary/action items, form và bảng quản trị. Sửa lỗi render detail đã tái hiện trong audit. Giữ API, dữ liệu và các chế độ light/dark/system.

## Ba phương án

1. **Workspace teal (đề xuất):** nền trung tính sáng, sidebar teal đậm, bề mặt trắng, chữ rõ, bảng và transcript là trung tâm. Phù hợp công cụ làm việc lâu và danh tính hiện có; ít phụ thuộc mới.
2. **Giữ diện mạo cũ, chỉ chỉnh CSS:** rủi ro thấp, nhưng không giải quyết tốt phân cấp thông tin và mật độ điều khiển.
3. **Thay framework và dựng lại SPA:** tự do bố cục nhưng tăng phạm vi, mất lợi thế HTMX và cần kiểm thử lại toàn bộ điều hướng. Không chọn trong đợt này.

## Thiết kế đề xuất

- **Token:** teal đậm làm primary có tương phản tốt; nền xám xanh rất nhạt; màu đỏ/amber dành cho lỗi/cảnh báo. Màu và typography khai báo tập trung, dark mode có bộ surface/text riêng.
- **Typography:** dùng font Be Vietnam Pro đang được phục vụ local; body 14–15px, transcript 16px với line-height 1.75, metadata tối thiểu 12px. Mono chỉ dùng timestamp/số liệu.
- **Đăng nhập:** bố cục hai vùng desktop: giới thiệu ngắn + form; mobile một cột. Giữ thương hiệu và thông tin hỗ trợ, bỏ sự cạnh tranh thị giác của ảnh nền.
- **Shell:** sidebar có nhóm điều hướng, mục đang chọn rõ; header breadcrumb đơn giản và nút tạo cuộc họp dễ tìm. Mobile có menu drawer, backdrop, đóng khi điều hướng/Escape, aria-expanded.
- **Dashboard:** tiêu đề và mô tả nhiệm vụ; CTA tạo cuộc họp nổi bật; các chỉ số phụ nhẹ hơn; lịch sử có tìm kiếm và lọc dễ nhận biết, trạng thái có chữ + màu.
- **Recorder:** tên cuộc họp, trạng thái kết nối, timer và Stop/Pause nổi bật; transcript chiếm diện tích chính; notes/speakers bổ trợ; mobile xếp dọc, điều khiển đủ lớn.
- **Detail:** header phân biệt tác vụ chính/phụ, tab rõ trạng thái; transcript dễ đọc; audio và speaker sidebar gọn. Trên mobile tránh cắt nội dung/nút, bảng cuộn trong vùng riêng.
- **Form/bảng/dialog:** cùng hệ thống input/button/card, focus ring rõ, nhãn liên kết input, empty/loading/error dễ hiểu; tôn trọng prefers-reduced-motion.

## Sửa lỗi chức năng

Sửa thứ tự `notesPanelHtml` và `meeting.ID` trong fmt.Sprintf của GetMeetingDetail; test gọi handler với dữ liệu thực, assert không có `%!` và có note + meetingId đúng. Browser kiểm tra script parse và Play/seek hoạt động. Không thay cấu hình AI provider đã được người dùng sửa.

## Kiến trúc và giới hạn

- Chỉnh token/component trong app.css; thay markup có chủ đích ở index và template, không đổi tên ID dùng bởi HTMX/JS.
- JS bổ sung tối thiểu cho menu mobile và trạng thái accessibility; không thêm framework.
- Không thêm chức năng AI/backend mới trong đợt làm giao diện, không tự deploy lên server đang dùng.
- Không dùng ảnh chụp thay UI, không tạo dữ liệu giả trong sản phẩm.

## Kiểm chứng

1. Regression test handler: thất bại trước sửa, pass sau sửa.
2. Go test/build/vet; kiểm tra syntax JS.
3. Browser trên bản local với DB QA riêng: login, dashboard, menu, detail, notes, audio Play/seek, summary/action tabs, recorder, form quản trị.
4. Viewport desktop 1440, tablet 768, mobile 390/375; light/dark; không tràn ngang trang, không có pageerror do thay đổi.
5. Kiểm tra focus/nhãn và reduced motion; đo contrast các cặp token chính.

## Research, quyết định và trade-off

- Cơ sở: audit 2026-09-22, app.css v4, templates HTMX, docs/ui-ux-upgrade-plan.md; kiểm tra thêm skill UI và tài liệu chính thức trước implementation.
- **Community Standard:** token hóa, responsive, accessibility, test handler/browser thực.
- Đánh đổi: giữ HTMX giúp giảm regression nhưng phải quản lý CSS legacy và script sau swap; ưu tiên sửa trong component hiện có thay vì thêm lớp override tràn lan.
- Giới hạn: chưa phải đánh giá usability với người dùng thật; kiểm thử local không xác nhận deployment mới đã chạy.

## Files và bước tiếp

Tài liệu này là phương án review trước triển khai UI. Sau khi thống nhất: cài skill, hoàn thành bugfix, triển khai design tokens/shell/các màn hình, chạy kiểm thử và ghi báo cáo kết quả cùng ảnh chụp QA.
