#!/bin/bash
# script: deploy_remote_gpu.sh
# Usage: ./deploy_remote_gpu.sh [branch]
# Deploy GPU mode with NVIDIA Docker runtime.

set -e

REPO_DIR="/mnt/usb/huong/cohere_streaming_web"
BRANCH=${1:-master}
COMPOSE_FILE="docker-compose.yml"

echo "=== Deploying GPU mode (branch: $BRANCH) ==="

# 1. Check NVIDIA
if ! nvidia-smi &>/dev/null; then
  echo "ERROR: nvidia-smi failed — no GPU or NVIDIA driver?" >&2
  exit 1
fi
echo "GPU detected: $(nvidia-smi --query-gpu=name,driver_version --format=csv,noheader 2>/dev/null | head -1)"

# Check HF_TOKEN for model pre-cache (optional)
if [ -n "$HF_TOKEN" ]; then
  echo "HF_TOKEN found — models will be pre-cached during build (ASR + NLLB translation)"
else
  echo "WARNING: HF_TOKEN not set. Models will download at runtime (slower first request)"
  echo "  Set it: export HF_TOKEN=hf_your_token_here"
fi

# 2. Stop CPU containers if running
echo "=== Stopping CPU containers (if any) ==="
cd "$REPO_DIR"
docker compose -f docker-compose.cpu.yml down 2>/dev/null || true

# 3. Pull latest code
git stash
git fetch origin
git checkout "$BRANCH"
git pull origin "$BRANCH"

# 4. Build with Docker layer cache & Restart
echo "=== Rebuilding backend (enotebook-backend) ==="
docker compose -f "$COMPOSE_FILE" build enotebook-backend
echo "=== Rebuilding ASR (cohere-asr, pre-caches models) ==="
docker compose -f "$COMPOSE_FILE" build cohere-asr
echo "=== Building translation service (NLLB) ==="
docker compose -f "$COMPOSE_FILE" build translation
echo "=== Starting all GPU services ==="
docker compose -f "$COMPOSE_FILE" up -d

# 5. Health check
echo "=== Waiting for ASR health ==="
for i in $(seq 1 60); do
  if curl -fsS http://localhost:2001/health >/dev/null 2>&1; then
    echo "ASR ready!"
    break
  fi
  if [ "$i" -eq 60 ]; then
    echo "ERROR: ASR did not become healthy" >&2
    docker compose -f "$COMPOSE_FILE" logs cohere-asr --tail=30
    exit 1
  fi
  sleep 5
done

echo "=== Waiting for Translation health ==="
for i in $(seq 1 120); do
  if curl -fsS http://localhost:2002/health >/dev/null 2>&1; then
    echo "Translation ready!"
    break
  fi
  if [ "$i" -eq 120 ]; then
    echo "ERROR: Translation did not become healthy" >&2
    docker compose -f "$COMPOSE_FILE" logs translation --tail=30
    exit 1
  fi
  sleep 5
done

echo "=== Deploy finished at $(date) ==="
echo "Backend:    http://localhost:8080"
echo "ASR:        http://localhost:2001"
echo "Translation: http://localhost:2002"
