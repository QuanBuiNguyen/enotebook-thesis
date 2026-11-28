#!/usr/bin/env bash
# Kiểm tra toàn vẹn CSDL E-Notebook — CHỈ ĐỌC, không thay đổi gì trên máy chủ.
#
# Vì sao có script này: máy chủ không có sqlite3 và cài vào máy chủ thì cần sudo mật khẩu.
# Script chạy một container DÙNG-MỘT-LẦN từ chính image backend, cài sqlite3 trong lớp
# tạm (bị xoá ngay khi lệnh kết thúc) rồi mở volume CSDL ở chế độ CHỈ ĐỌC (:ro).
#
# Chạy trên máy chủ, tại thư mục gốc repo:
#     bash deploy/db_check.sh
# Tuỳ chọn:
#     bash deploy/db_check.sh <ten-volume> <image>
#     mặc định: cohere_streaming_web_backend-data  enotebook-backend:v3.0.0
#
# Không cần sudo. Không ghi vào CSDL. Không để lại container hay ảnh nào.

set -euo pipefail

VOLUME="${1:-cohere_streaming_web_backend-data}"
IMAGE="${2:-enotebook-backend:v3.0.0}"
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

if ! command -v docker >/dev/null 2>&1; then
    echo "Không tìm thấy docker." >&2
    exit 1
fi

if [ ! -f "$SCRIPT_DIR/db_check.sql" ]; then
    echo "Không thấy $SCRIPT_DIR/db_check.sql" >&2
    exit 1
fi

echo "CSDL: volume=$VOLUME (chỉ đọc) · image=$IMAGE"
docker run --rm -u 0 \
    -v "$VOLUME":/data:ro \
    -v "$SCRIPT_DIR/db_check.sql":/check.sql:ro \
    --entrypoint sh "$IMAGE" -c '
        set -e
        apk add --no-cache sqlite >/dev/null 2>&1
        sqlite3 -header -column /data/enotebook.db < /check.sql
    '
echo
echo "Xong. Không có thay đổi nào được ghi vào CSDL hay máy chủ."
