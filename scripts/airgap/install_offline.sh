#!/usr/bin/env bash
# W14 — cài E-Notebook từ gói offline trên máy KHÔNG có Internet.
#
# Nguyên tắc: chỉ import/load từ gói, không pull. Mọi bước đều in ra để người vận
# hành đối chiếu; có --dry-run để xem trước khi làm thật.
#
#   ./install_offline.sh --bundle /media/usb/enotebook-bundle --repo /opt/enotebook --dry-run
set -euo pipefail

BUNDLE=""
REPO=""
DRY_RUN=0
WITH_LLM=1

while [[ $# -gt 0 ]]; do
  case "$1" in
    --bundle) BUNDLE="$2"; shift 2 ;;
    --repo) REPO="$2"; shift 2 ;;
    --cpu-only) WITH_LLM=0; shift ;;
    --dry-run) DRY_RUN=1; shift ;;
    *) echo "tham số lạ: $1"; exit 2 ;;
  esac
done

if [[ -z "$BUNDLE" || -z "$REPO" ]]; then
  echo "Dùng: $0 --bundle <thư mục gói> --repo <thư mục cài> [--cpu-only] [--dry-run]"
  exit 2
fi

step() { echo; echo "=== $* ==="; }
run() {
  if [[ "$DRY_RUN" == "1" ]]; then
    echo "[dry-run] $*"
  else
    "$@"
  fi
}

# Công cụ nằm trong gói tại config/scripts/airgap (bản sao lúc đóng gói).
TOOLS="$BUNDLE/config/scripts/airgap"
[[ -d "$TOOLS" ]] || TOOLS="$BUNDLE/scripts/airgap"

step "0. Kiểm tra gói (không cần Internet, chỉ đọc)"
python3 "$TOOLS/verify_bundle.py" --bundle "$BUNDLE" || { echo "Gói KHÔNG đạt — dừng."; exit 1; }

step "1. Kiểm tra máy đích (chỉ đọc — luôn chạy thật)"
if ! python3 "$TOOLS/preflight.py" --bundle "$BUNDLE" --repo "$REPO"; then
  echo "CẢNH BÁO: preflight báo máy chưa đủ điều kiện."
  if [[ "$DRY_RUN" == "0" ]]; then exit 1; fi
  echo "  (đang dry-run: vẫn in tiếp các bước sẽ chạy)"
fi

step "2. Nạp image từ gói (docker load) — không pull từ mạng"
while IFS= read -r tar_file; do
  echo "  $tar_file"
  run docker load --input "$tar_file"
done < <(find "$BUNDLE/images" -maxdepth 1 -name '*.tar' | sort)

step "3. Sao chép cấu hình + công cụ di trú"
run mkdir -p "$REPO/certs" "$REPO/scripts"
run cp -f "$BUNDLE"/config/docker-compose*.yml "$REPO"/ 2>/dev/null || true
run cp -f "$BUNDLE"/config/Dockerfile* "$REPO"/ 2>/dev/null || true
run cp -f "$BUNDLE"/config/requirements*.txt "$REPO"/ 2>/dev/null || true
run cp -rf "$BUNDLE"/config/scripts/. "$REPO/scripts/"
run cp -f "$BUNDLE"/tls/enotebook.crt "$REPO/certs/" 2>/dev/null || true

step "4. Model"
if [[ -d "$BUNDLE/models" ]] && [[ -n "$(ls -A "$BUNDLE/models" 2>/dev/null || true)" ]]; then
  run mkdir -p "$REPO/models"
  run cp -rf "$BUNDLE"/models/. "$REPO/models/"
  echo "  model đã copy từ gói"
else
  echo "  Gói chỉ có checksum model: copy model thủ công theo manifest.json rồi chạy lại"
  echo "  (kiểm tra: python3 $TOOLS/preflight.py --bundle $BUNDLE --repo $REPO)"
fi

step "5. Bí mật chạy (KHÔNG có trong gói)"
if [[ ! -f "$REPO/.env" ]]; then
  run cp "$BUNDLE/secrets/env.template" "$REPO/.env"
  echo "  Đã tạo $REPO/.env từ mẫu — ĐIỀN TAY trước khi khởi động:"
  echo "    - ENOTE_SECRET_FILE_HOST=<đường dẫn file khoá mã hoá API key>"
  echo "    - đường dẫn model thật cho service LLM (docker-compose.llm.yml)"
fi
if [[ ! -f "$REPO/certs/enotebook.key" ]]; then
  echo "  CẢNH BÁO: thiếu $REPO/certs/enotebook.key — khoá riêng TLS không nằm trong gói, cần đơn vị cấp"
fi

step "6. Khởi động (--pull never: chỉ dùng image vừa load)"
COMPOSE_FILES=(-f "$REPO/docker-compose.yml")
if [[ "$WITH_LLM" == "1" ]]; then
  COMPOSE_FILES+=(-f "$REPO/docker-compose.llm.yml")
fi
run docker compose "${COMPOSE_FILES[@]}" --project-directory "$REPO" up -d --pull never --force-recreate

step "7. Chờ dịch vụ khỏe"
if [[ "$DRY_RUN" == "1" ]]; then
  echo "[dry-run] bỏ qua chờ health"
else
  for attempt in $(seq 1 30); do
    if curl -ksf https://localhost:8443/health >/dev/null 2>&1; then
      echo "  /health OK sau ${attempt} lần thử"
      break
    fi
    sleep 5
    if [[ "$attempt" == "30" ]]; then
      echo "  CHƯA khỏe sau 150s — đọc log: docker compose --project-directory $REPO logs --tail 100"
      exit 1
    fi
  done
fi

step "8. Việc phải làm sau cài"
cat <<'NOTE'
  1. Đăng nhập admin lần đầu, đổi mật khẩu ngay (tài khoản bị đánh dấu must_change_password).
  2. Mật khẩu bootstrap chỉ in MỘT LẦN trong log: docker compose logs enotebook-backend | grep -i bootstrap
  3. Nếu chưa có khoá mã hoá API key: sinh và trỏ ENOTE_SECRET_FILE_HOST, rồi khởi động lại backend.
  4. Sao lưu file khoá mã hoá RIÊNG với backup DB (mất khoá = không giải mã lại được key đã lưu).
  5. Đo outbound: scripts/airgap/outbound_audit.sh (chứng minh máy không gọi ra ngoài).
NOTE
