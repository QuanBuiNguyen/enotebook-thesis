#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""W14 — kiểm tra gói offline TRƯỚC khi mang sang máy air-gapped (và kiểm lại sau khi copy).

Chạy được ở cả hai phía, KHÔNG cần Internet:
  1. Đối chiếu sha256 từng tệp trong gói với manifest (bắt lỗi copy hỏng/thiếu).
  2. Kiểm tra tệp tar image đọc được (danh sách nội dung) và khớp kích thước.
  3. Kiểm tra có mặt đủ: compose/Dockerfile/script di trú/mẫu secrets/chứng chỉ.
  4. Cảnh báo nếu phát hiện bí mật chạy lọt vào gói (khoá riêng, .env thật, *.key).

Mã trả về: 0 = đạt, 1 = có lỗi.
"""
from __future__ import annotations

import argparse
import hashlib
import json
import os
import subprocess
import sys

SECRET_PATTERNS = ("enotebook.key", ".env", "id_rsa", "enote_secret_key")


def sha256_file(path, chunk=1 << 20):
    digest = hashlib.sha256()
    with open(path, "rb") as handle:
        while True:
            block = handle.read(chunk)
            if not block:
                break
            digest.update(block)
    return digest.hexdigest()


def main():
    parser = argparse.ArgumentParser(description="Kiểm tra gói cài offline")
    parser.add_argument("--bundle", required=True, help="thư mục gói")
    parser.add_argument("--skip-images", action="store_true", help="bỏ qua kiểm tra tar image (nhanh, khi chỉ kiểm tệp)")
    args = parser.parse_args()

    bundle = os.path.abspath(args.bundle)
    manifest_path = os.path.join(bundle, "manifest.json")
    errors = []
    warnings = []
    checked = 0

    if not os.path.exists(manifest_path):
        print("LỖI: không thấy manifest.json trong %s" % bundle)
        return 1
    with open(manifest_path, encoding="utf-8") as handle:
        manifest = json.load(handle)

    print("== Gói: %s (tạo lúc %s) ==" % (bundle, manifest.get("created_at", "?")))

    print("-- Tệp cấu hình/di trú")
    for entry in manifest.get("config", []):
        path = os.path.join(bundle, "config", entry["path"].rstrip("/"))
        if not os.path.exists(path):
            errors.append("thiếu: config/%s" % entry["path"])
            continue
        if entry.get("sha256") and os.path.isfile(path):
            if sha256_file(path) != entry["sha256"]:
                errors.append("sai sha256: config/%s" % entry["path"])
        checked += 1

    print("-- Chứng chỉ công khai + mẫu secrets")
    for entry in manifest.get("tls_public", []):
        path = os.path.join(bundle, "tls", entry["path"])
        if not os.path.exists(path) or sha256_file(path) != entry["sha256"]:
            errors.append("thiếu hoặc sai sha256: tls/%s" % entry["path"])
        checked += 1
    for entry in manifest.get("secrets", []):
        if not os.path.exists(os.path.join(bundle, entry)):
            errors.append("thiếu: %s" % entry)
        checked += 1

    print("-- Model (chỉ checksum, không giải nén)")
    for entry in manifest.get("models", []):
        packed = entry.get("packed")
        if not packed:
            continue
        path = os.path.join(bundle, packed)
        if not os.path.exists(path):
            errors.append("thiếu model: %s" % packed)
            continue
        if os.path.getsize(path) != entry["size_bytes"] or sha256_file(path) != entry["sha256"]:
            errors.append("sai nội dung model: %s" % packed)
        checked += 1

    print("-- Image (tar)")
    for entry in manifest.get("images", []):
        path = os.path.join(bundle, entry["file"])
        if not os.path.exists(path):
            errors.append("thiếu tar image: %s" % entry["file"])
            continue
        size = os.path.getsize(path)
        if size != entry["size_bytes"]:
            errors.append("tar image sai kích thước: %s (%d != %d)" % (entry["file"], size, entry["size_bytes"]))
        if args.skip_images:
            checked += 1
            continue
        print("   kiểm tar: %s" % os.path.basename(path))
        result = subprocess.run(["tar", "-tf", path], capture_output=True, text=True)
        if result.returncode != 0:
            errors.append("tar image đọc không được (hỏng?): %s" % entry["file"])
        else:
            names = result.stdout.splitlines()
            if not any("manifest.json" in name for name in names) and not names:
                errors.append("tar image rỗng: %s" % entry["file"])
        if sha256_file(path) != entry["sha256"]:
            errors.append("sai sha256 tar image: %s" % entry["file"])
        checked += 1

    print("-- Quét bí mật lọt vào gói")
    found_secrets = []
    for root, _dirs, files in os.walk(bundle):
        for filename in files:
            lowered = filename.lower()
            if any(pattern in lowered for pattern in SECRET_PATTERNS):
                found_secrets.append(os.path.relpath(os.path.join(root, filename), bundle))
    if found_secrets:
        errors.append("gói chứa tệp có thể là bí mật chạy: %s" % ", ".join(found_secrets))

    if manifest.get("model_mode") == "checksum":
        warnings.append("model chỉ có checksum: máy đích phải có sẵn model khớp sha256 (transfer riêng)")

    print("")
    print("Đã kiểm %d mục | lỗi: %d | cảnh báo: %d" % (checked, len(errors), len(warnings)))
    for warning in warnings:
        print("  CẢNH BÁO: %s" % warning)
    for error in errors:
        print("  LỖI: %s" % error)
    print("KẾT LUẬN: %s" % ("ĐẠT" if not errors else "KHÔNG ĐẠT"))
    return 0 if not errors else 1


if __name__ == "__main__":
    sys.exit(main())
