#!/bin/bash
# script: deploy_remote.sh
# Usage: ./deploy_remote.sh [branch]

set -e

REPO_DIR="/mnt/usb/huong/cohere_streaming_web"
BRANCH=${1:-master}
COMPOSE_FILE="docker-compose.cpu.yml"

echo "=== Deploying branch: $BRANCH ==="

cd "$REPO_DIR"

# 1. Stash local changes to ensure clean pull
git stash

# 2. Pull latest
git fetch origin
git checkout "$BRANCH"
git pull origin "$BRANCH"

# 3. Build & Restart
echo "=== Rebuilding services ==="
docker compose -f "$COMPOSE_FILE" up -d --build

echo "=== Deploy finished at $(date) ==="
