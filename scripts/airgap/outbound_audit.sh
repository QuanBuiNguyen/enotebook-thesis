#!/usr/bin/env bash
# W14 — đo ý định gọi ra Internet của hệ thống (gate của W14: "đo outbound attempts
# ở mọi container/browser, không chỉ đặt cờ offline").
#
# Cách làm: lấy MẪU kết nối đi ra trong một khoảng thời gian, ở cả máy chủ và trong
# từng container, rồi in ra đích đến. Không đủ để thay tường lửa/phân tích gói —
# xem phần "còn lại" trong tài liệu W14.
#
#   ./outbound_audit.sh [số giây lấy mẫu] [tên project compose]
set -uo pipefail

DURATION="${1:-60}"
PROJECT="${2:-cohere_streaming_web}"
PRIVATE='^(127\.|\[::1\]|::1|::ffff:|0\.0\.0\.0|10\.|192\.168\.|169\.254\.|172\.(1[6-9]|2[0-9]|3[01])\.|fe80:|fc00:|fd[0-9a-f][0-9a-f]:)'

# extract_peers — lấy "host:port" của phía đối tác trên mỗi dòng `ss -Htn`.
extract_peers() {
  awk '{
    for (i = NF; i >= 1; i--) {
      if ($i ~ /^[0-9a-fA-F.:\[\]]+$/ && $i ~ /[.:]/) { print $i; break }
    }
  }' | sed 's/^\[//; s/\]//' | grep -vE "$PRIVATE" | sed 's/^::ffff://' | grep -vE '^127\.' | sort -u
}

# decode_hex_peers — container không có `ss`: giải mã /proc/net/tcp (IPv4 little-endian).
decode_hex_peers() {
  python3 - <<'PYEOF'
import sys
seen = set()
for line in sys.stdin:
    parts = line.split()
    if len(parts) < 4 or parts[0] == "sl":
        continue
    try:
        addr, port = parts[2].split(":")
    except ValueError:
        continue
    if len(addr) != 8:
        continue
    octets = [int(addr[i:i + 2], 16) for i in (6, 4, 2, 0)]
    ip = ".".join(str(o) for o in octets)
    if ip.startswith(("127.", "0.", "10.", "192.168.", "169.254.", "172.")):
        continue
    seen.add("%s:%d" % (ip, int(port, 16)))
for endpoint in sorted(seen):
    print(endpoint)
PYEOF
}

container_peers() {
  local container="$1"
  if docker exec "$container" sh -c 'command -v ss >/dev/null 2>&1' 2>/dev/null; then
    docker exec "$container" ss -Htn state established 2>/dev/null | extract_peers
  else
    docker exec "$container" cat /proc/net/tcp 2>/dev/null | decode_hex_peers
  fi
}

echo "== Thông tin môi trường =="
echo "  thời điểm: $(date -Is)"
echo "  mẫu trong: ${DURATION}s"

echo
echo "== 1. Kết nối đi ra từ MÁY CHỦ (trừ loopback/LAN nội bộ) =="
mapfile -t REMOTE < <(ss -Htn state established 2>/dev/null | extract_peers)
if [[ "${#REMOTE[@]}" -eq 0 ]]; then
  echo "  không có kết nối ra ngoài dải nội bộ tại thời điểm lấy mẫu"
else
  for endpoint in "${REMOTE[@]}"; do echo "  RA NGOÀI: $endpoint"; done
fi

echo
echo "== 2. Kết nối đi ra từ TỪNG CONTAINER =="
for container in $(docker ps --filter "label=com.docker.compose.project=${PROJECT}" --format '{{.Names}}' 2>/dev/null | sort); do
  echo "  -- $container"
  peers=$(container_peers "$container")
  if [[ -z "$peers" ]]; then
    echo "     không có kết nối ra ngoài"
  else
    while read -r endpoint; do echo "     RA NGOÀI: $endpoint"; done <<< "$peers"
  fi
done

echo
echo "== 3. Thử phân giải DNS từ trong container (bằng chứng còn ra được ngoài) =="
for container in $(docker ps --filter "label=com.docker.compose.project=${PROJECT}" --format '{{.Names}}' 2>/dev/null | sort); do
  result=$(docker exec "$container" sh -c 'getent hosts pypi.org >/dev/null 2>&1 && echo "PHÂN GIẢI ĐƯỢC pypi.org" || echo "không phân giải được pypi.org"' 2>/dev/null || echo "không kiểm tra được")
  echo "  $container: $result"
done

echo
echo "== 4. Lấy mẫu liên tục trong ${DURATION}s (đếm số lần thấy kết nối ra ngoài) =="
hits=0
samples=0
end=$((SECONDS + DURATION))
while [[ $SECONDS -lt $end ]]; do
  found=$(ss -Htn state established 2>/dev/null | extract_peers | wc -l)
  hits=$((hits + found))
  samples=$((samples + 1))
  sleep 5
done
echo "  số lần lấy mẫu: ${samples} | tổng số kết nối ra ngoài quan sát được: ${hits}"
if [[ "$hits" -eq 0 ]]; then
  echo "  KẾT LUẬN SƠ BỘ: không thấy kết nối ra ngoài trong mẫu — vẫn phải đối chiếu tường lửa/nhật ký proxy để kết luận."
else
  echo "  KẾT LUẬN SƠ BỘ: CÓ kết nối ra ngoài — máy chưa air-gap thật."
fi
