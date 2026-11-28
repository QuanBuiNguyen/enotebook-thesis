---
title: "E-Notebook — Hệ Thống Phiên Âm Thời Gian Thực Hỗ Trợ Cuộc Họp Tiếng Việt"
subtitle: "Tài liệu thiết kế hệ thống"
author: "Nhóm phát triển E-Notebook"
date: "11/08/2026"
lang: vi
---

# Lời mở đầu {.unnumbered}

**Mục đích tài liệu**

Tài liệu này mô tả thiết kế, kiến trúc, phương pháp triển khai và trạng thái hiện tại của hệ thống E-Notebook. Tài liệu được sử dụng làm cơ sở kỹ thuật cho quá trình xây dựng tài liệu nghiên cứu và không thay thế phần cơ sở lý thuyết, phương pháp nghiên cứu hoặc đánh giá thực nghiệm của nghiên cứu đó.

Việc ghi chép thủ công trong các cuộc họp thường dẫn đến tình trạng thất thoát thông tin, trong khi các bản ghi âm dài lại gây khó khăn cho việc tra cứu và tổng hợp. E-Notebook được đề xuất nhằm giải quyết bài toán phiên âm thời gian thực cho tiếng Việt, chuyển đổi đối thoại trực tiếp thành dữ liệu văn bản có cấu trúc, hỗ trợ tìm kiếm và tóm tắt tự động.

Hệ thống vận hành dựa trên ba trụ cột kỹ thuật chính: pipeline realtime sử dụng phát hiện tiếng nói (VAD) để chia nhỏ âm thanh, kiến trúc dual-model phối hợp mô hình chất lượng cao với mô hình tốc độ cao, và cơ chế diarization kết hợp bộ nhớ speaker để nhận diện người nói ổn định.

Tài liệu thiết kế này trình bày chi tiết kiến trúc hệ thống qua sáu chương:

1. **Chương 1 (Tổng quan)**: phân tích bài toán, mục tiêu định lượng, phạm vi và tính năng.
2. **Chương 2 (Kiến trúc)**: nguyên tắc thiết kế, các lớp thành phần và vòng đời phiên.
3. **Chương 3 (Công nghệ)**: ngăn xếp công nghệ và cơ sở lý luận cho việc lựa chọn.
4. **Chương 4 (Nghiên cứu)**: nền tảng lý thuyết về ASR, VAD, diarization, deduplication và dual-model.
5. **Chương 5 (API và dữ liệu)**: hợp đồng giao tiếp HTTP/WebSocket và mô hình dữ liệu.
6. **Chương 6 (Triển khai và vận hành)**: hạ tầng, hiệu năng và giám sát.

\newpage Chương 7 tổng kết kết quả đạt được và hướng phát triển tiếp theo.