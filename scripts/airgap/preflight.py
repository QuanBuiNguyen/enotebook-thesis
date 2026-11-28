#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""W14 — kiểm tra máy ĐÍCH trước khi cài gói offline.

Trả lời thẳng câu hỏi "máy này có cài được không" thay vì để lỗi nổ giữa chừng:
driver/runtime, dung lượng đĩa, GPU, model (đối chiếu sha256 với manifest),
tệp TLS, cổng còn trống, và tình trạng ra Internet (để biết đã air-gap thật chưa).

Mã trả về: 0 = đủ điều kiện (có thể còn cảnh báo), 1 = thiếu điều kiện chặn.
"""
from __future__ import annotations

import argparse
import hashlib
import json
import os
import shutil
import socket
import subprocess
import sys

DEFAULT_PORTS = [(8443, "HTTPS app"), (8080, "backend nội bộ"), (8000, "ASR"), (8100, "translation"), (11434, "LLM local")]


def run(cmd):
    try:
        result = subprocess.run(cmd, shell=isinstance(cmd, str), capture_output=True, text=True, timeout=60)
    except (OSError, subprocess.SubprocessError):
        return 1, ""
    return result.returncode, (result.stdout + result.stderr).strip()


def sha256_file(path, chunk=1 << 20):
    digest = hashlib.sha256()
    with open(path, "rb") as handle:
        while True:
            block = handle.read(chunk)
            if not block:
                break
            digest.update(block)
    return digest.hexdigest()


def port_free(port):
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as probe:
        probe.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        try:
            probe.bind(("127.0.0.1", port))
            return True
        except OSError:
            return False


def internet_reachable():
    for host, port in (("1.1.1.1", 443), ("pypi.org", 443)):
        try:
            with socket.create_connection((host, port), timeout=4):
                return True, host
        except OSError:
            continue
    return False, ""


def main():
    parser = argparse.ArgumentParser(description="Kiểm tra máy đích trước khi cài offline")
    parser.add_argument("--bundle", required=True, help="thư mục gói")
    parser.add_argument("--repo", required=True, help="thư mục sẽ cài (repo + dữ liệu)")
    parser.add_argument("--models", default="", help="thư mục model trên máy đích (nếu khác vị trí lúc đóng gói)")
    parser.add_argument("--min-free-gb", type=float, default=20.0, help="dung lượng trống tối thiểu cần cho dữ liệu chạy")
    parser.add_argument("--ports", default=",".join(str(port) for port, _ in DEFAULT_PORTS))
    args = parser.parse_args()

    blocking = []
    warnings = []
    notes = []

    print("== 1. Docker / runtime ==")
    code, docker_version = run(["docker", "version", "--format", "{{.Server.Version}}"])
    if code != 0:
        blocking.append("không kết nối được Docker Engine (đã bật dịch vụ và cấp quyền cho user?)")
    else:
        print("   Docker Engine: %s" % docker_version)
    code, compose_version = run(["docker", "compose", "version"])
    if code != 0:
        blocking.append("thiếu Docker Compose v2 (`docker compose version`)")
    else:
        print("   %s" % compose_version.splitlines()[0])
    code, cgroup = run("stat -fc %T /sys/fs/cgroup 2>/dev/null")
    print("   cgroup: %s" % (cgroup or "không xác định"))
    if "cgroup2" not in (cgroup or ""):
        warnings.append("máy không dùng cgroup v2 — một số image GPU có thể cần cấu hình thêm")

    print("== 2. GPU / driver ==")
    code, gpu = run(["nvidia-smi", "--query-gpu=name,driver_version,memory.total", "--format=csv,noheader"])
    if code != 0:
        warnings.append("không thấy nvidia-smi: chỉ chạy được profile CPU (docker-compose.cpu.yml), tốc độ không được bảo đảm")
    else:
        print("   %s" % gpu)
        code, runtime = run(["docker", "info", "--format", "{{.Runtimes}}"])
        if "nvidia" not in runtime:
            warnings.append("Docker chưa có NVIDIA runtime (`nvidia-container-toolkit`) — container LLM/ASR sẽ không thấy GPU")

    print("== 3. Dung lượng đĩa ==")
    os.makedirs(args.repo, exist_ok=True)
    usage = shutil.disk_usage(args.repo)
    free_gb = usage.free / 1e9
    print("   %s: trống %.1f GB" % (args.repo, free_gb))
    if free_gb < args.min_free_gb:
        blocking.append("đĩa %s chỉ còn %.1f GB (cần tối thiểu %.1f GB cho dữ liệu chạy)" % (args.repo, free_gb, args.min_free_gb))

    print("== 4. Model (đối chiếu manifest) ==")
    manifest_path = os.path.join(args.bundle, "manifest.json")
    if not os.path.exists(manifest_path):
        blocking.append("không thấy manifest.json trong gói")
        manifest = {"models": []}
    else:
        with open(manifest_path, encoding="utf-8") as handle:
            manifest = json.load(handle)
    models_root = args.models or os.path.join(args.bundle, "models")
    missing, mismatch, checked = 0, 0, 0
    total_required = 0
    for entry in manifest.get("models", []):
        total_required += entry.get("size_bytes", 0)
        packed = entry.get("packed")
        candidate = os.path.join(args.bundle, packed) if packed else os.path.join(models_root, entry["path"])
        if not os.path.exists(candidate):
            missing += 1
            continue
        if os.path.getsize(candidate) != entry["size_bytes"] or sha256_file(candidate) != entry["sha256"]:
            mismatch += 1
        checked += 1
    print("   %d/%d tệp model khớp sha256 (cần %.2f GB)" % (checked, len(manifest.get("models", [])), total_required / 1e9))
    if missing:
        blocking.append("%d tệp model chưa có trên máy đích (transfer riêng theo manifest)" % missing)
    if mismatch:
        blocking.append("%d tệp model SAI sha256 — không dùng, phải copy lại" % mismatch)
    if manifest.get("model_mode") == "checksum" and missing == 0 and not manifest.get("models"):
        warnings.append("manifest không có model nào: kiểm tra lại bước đóng gói")

    print("== 5. TLS ==")
    cert = os.path.join(args.repo, "certs", "enotebook.crt")
    key = os.path.join(args.repo, "certs", "enotebook.key")
    if not os.path.exists(cert):
        warnings.append("chưa có certs/enotebook.crt (gói chỉ mang bản công khai — copy sang máy đích)")
    if not os.path.exists(key):
        blocking.append("thiếu certs/enotebook.key: khoá riêng TLS KHÔNG nằm trong gói, phải do đơn vị cấp")
    if os.path.exists(key):
        mode = oct(os.stat(key).st_mode & 0o777)
        if mode not in ("0o600", "0o400"):
            warnings.append("certs/enotebook.key đang ở quyền %s — nên đặt 600" % mode)

    print("== 6. Cổng ==")
    busy = []
    for port_text in args.ports.split(","):
        port_text = port_text.strip()
        if not port_text:
            continue
        port = int(port_text)
        if not port_free(port):
            busy.append(port)
    if busy:
        blocking.append("cổng đang bị chiếm: %s (dừng dịch vụ cũ hoặc đổi cấu hình compose)" % ", ".join(str(p) for p in busy))
    else:
        print("   các cổng %s đều trống" % args.ports)

    print("== 7. Tình trạng ra Internet ==")
    reachable, via = internet_reachable()
    if reachable:
        notes.append("MÁY VẪN RA ĐƯỢC INTERNET (qua %s): chưa phải môi trường air-gap — phải chặn/ngắt trước khi coi là nghiệm thu" % via)
        print("   ra Internet: CÓ (%s)" % via)
    else:
        print("   ra Internet: KHÔNG (không kết nối được 1.1.1.1:443 và pypi.org:443)")

    print("")
    for note in notes:
        print("GHI CHÚ: %s" % note)
    for warning in warnings:
        print("CẢNH BÁO: %s" % warning)
    for item in blocking:
        print("CHẶN: %s" % item)
    print("KẾT LUẬN: %s" % ("ĐỦ ĐIỀU KIỆN CÀI" if not blocking else "CHƯA ĐỦ ĐIỀU KIỆN"))
    return 0 if not blocking else 1


if __name__ == "__main__":
    sys.exit(main())
