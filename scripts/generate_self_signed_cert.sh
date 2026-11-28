#!/usr/bin/env bash
set -euo pipefail

CERT_DIR="${CERT_DIR:-certs}"
HOSTNAME_OR_IP="${1:-192.168.200.11}"
CERT_FILE="$CERT_DIR/enotebook.crt"
KEY_FILE="$CERT_DIR/enotebook.key"

mkdir -p "$CERT_DIR"

if [[ -f "$CERT_FILE" && -f "$KEY_FILE" ]]; then
  echo "Certificate already exists: $CERT_FILE"
  exit 0
fi

SAN="DNS:${HOSTNAME_OR_IP}"
if [[ "$HOSTNAME_OR_IP" =~ ^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  SAN="IP:${HOSTNAME_OR_IP}"
fi

openssl req -x509 -nodes -newkey rsa:2048 \
  -keyout "$KEY_FILE" \
  -out "$CERT_FILE" \
  -days 825 \
  -subj "/CN=${HOSTNAME_OR_IP}" \
  -addext "subjectAltName=${SAN}"

chmod 600 "$KEY_FILE"
chmod 644 "$CERT_FILE"
echo "Created self-signed certificate for ${HOSTNAME_OR_IP}: $CERT_FILE"
