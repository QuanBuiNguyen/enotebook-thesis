# SLO — E-Notebook (use-case họp trực tiếp)

Ngày ban hành: 2026-09-10. Đo trên bản build hiện tại, môi trường GPU RTX 3060+ / CPU 8 cores.

## 1. Latency realtime

| Metric | SLO GPU | SLO CPU | Đo ở đâu |
|---|---|---|---|
| P50 | < 250ms | < 1.2s | `latency_ms` trong message WS `/asr` |
| P95 | < 500ms | < 2.5s | P95 `latency_ms` 1 phiên ≥ 10 phút |
| P99 | < 800ms | < 4.0s | P99 cùng phiên |

Khi chạy CPU, UI phải hiện badge "Chế độ CPU — độ trễ cao hơn" (chưa implement — backlog Phase 2).

## 2. Chất lượng transcript (tên riêng/địa danh VN)

- WER tên riêng sau `CorrectTranscript` + vocab **giảm ≥ 30%** so với transcript thô.
- Cách đo: xem `my_dataset/README.md` (≥ 5 file mẫu có tên riêng/địa danh).
- Ghi kết quả vào `my_dataset/README.md` mỗi lần đổi prompt/model.

## 3. Không mất băng

- Rớt mạng < 5 phút giữa buổi ghi: 0 chunk mất (nhờ backup IndexedDB + WS auto-reconnect 6 lần).
- Crash browser: chunk đã thu phải khôi phục được qua banner recovery ở lần mở app tiếp theo.

## 4. Sẵn sàng tính năng (định nghĩa "xong" cho mỗi phase)

- Mọi endpoint mới: có test happy-path + 401 + scope-sai (pattern `phase4_handler_test.go`).
- Mọi thay đổi prompt AI: có test mock provider assert nội dung prompt (pattern `ai_service_test.go`).
- `go build ./...` exit 0, `go vet` sạch, `go test ./internal/...` PASS.
