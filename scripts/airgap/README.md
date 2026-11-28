# W14 — Gói cài offline (air-gapped)

Bốn công cụ, dùng theo thứ tự. **Online chuẩn bị ≠ offline cài đặt**: máy có Internet chỉ
`docker save`/tải model; máy đích chỉ `docker load` + copy, tuyệt đối không pull.

| Bước | Máy | Lệnh |
|---|---|---|
| 1 | có Internet | `python3 scripts/airgap/prepare_bundle.py --out /mnt/usb/huong/bundle-w14 --images small` |
| 2 | cả hai | `python3 scripts/airgap/verify_bundle.py --bundle /mnt/usb/huong/bundle-w14` |
| 3 | máy đích | `python3 scripts/airgap/preflight.py --bundle <bundle> --repo /opt/enotebook` |
| 4 | máy đích | `sudo scripts/airgap/install_offline.sh --bundle <bundle> --repo /opt/enotebook` |
| 5 | máy đích | `scripts/airgap/outbound_audit.sh 120` |

`--images small` (backend + chroma + nginx, ~0,6 GB) dùng để kiểm tra đường ống; bộ đầy đủ
cần `--images all` (~48 GB: ASR 11,3 GB + translation 14,6 GB + vLLM 21,6 GB).

Model: mặc định chỉ ghi **checksum** vào manifest (`--model-mode checksum`) vì model LLM 8,5 GB
thường được chuyển riêng; muốn đóng gói thật thì `--model-mode copy` (tốn chỗ gấp đôi).

## Bí mật

- Trong gói: `secrets/env.template` (mẫu) + `tls/enotebook.crt` (công khai).
- **Không** trong gói: `certs/enotebook.key`, khoá mã hoá API key, mật khẩu, API key. `verify_bundle.py`
  quét và **báo lỗi** nếu thấy tệp nghi là bí mật lọt vào gói.

## Không hứa những gì

Gói này là **nguyên liệu + manifest + script**, không phải một file ZIP tự cài xong mọi thứ:
máy đích vẫn phải có model (transfer riêng), khoá TLS riêng, và bí mật chạy điền tay.
