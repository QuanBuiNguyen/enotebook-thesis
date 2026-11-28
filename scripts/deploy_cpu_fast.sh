#!/usr/bin/env bash
set -euo pipefail

COMPOSE_FILE="${COMPOSE_FILE:-docker-compose.cpu.yml}"
MODE="${1:-backend}"

cd "$(dirname "$0")/.."

env_value() {
  local key="$1"
  local fallback="$2"

  if [ -f .env ]; then
    local value
    value="$(grep -E "^${key}=" .env | tail -1 | cut -d= -f2- | tr -d '\r' || true)"
    if [ -n "$value" ]; then
      echo "$value"
      return 0
    fi
  fi

  echo "$fallback"
}

BACKEND_PORT="${BACKEND_PORT:-$(env_value BACKEND_PORT 8080)}"
ASR_PORT="${ASR_PORT:-$(env_value ASR_PORT 2001)}"

wait_health() {
  local name="$1"
  local url="$2"
  local attempts="${3:-30}"

  for _ in $(seq 1 "$attempts"); do
    if curl -fsS "$url" >/dev/null 2>&1; then
      echo "$name ready: $url"
      return 0
    fi
    sleep 2
  done

  echo "$name did not become ready: $url" >&2
  return 1
}

case "$MODE" in
  backend)
    docker compose -f "$COMPOSE_FILE" build enotebook-backend
    docker compose -f "$COMPOSE_FILE" up -d --no-deps enotebook-backend
    wait_health "backend" "http://127.0.0.1:${BACKEND_PORT}/health"
    ;;
  asr)
    docker compose -f "$COMPOSE_FILE" build cohere-asr
    docker compose -f "$COMPOSE_FILE" up -d --no-deps cohere-asr
    wait_health "asr" "http://127.0.0.1:${ASR_PORT}/health" 120
    ;;
  all)
    docker compose -f "$COMPOSE_FILE" up -d --build
    wait_health "asr" "http://127.0.0.1:${ASR_PORT}/health" 120
    wait_health "backend" "http://127.0.0.1:${BACKEND_PORT}/health"
    ;;
  status)
    docker compose -f "$COMPOSE_FILE" ps
    ;;
  *)
    echo "Usage: $0 [backend|asr|all|status]" >&2
    exit 2
    ;;
esac
