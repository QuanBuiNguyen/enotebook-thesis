#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""W14 — dựng gói cài OFFLINE (air-gapped) cho E-Notebook.

Chạy trên máy CÓ Internet (máy chuẩn bị). Kết quả là một thư mục gói + manifest
liệt kê: digest image, sha256 mọi tệp, phiên bản/revision/giấy phép, compose,
Dockerfile, chứng chỉ TLS công khai, mẫu secrets, công cụ di trú.

Nguyên tắc:
  - Gói KHÔNG chứa bí mật chạy thật (khoá riêng TLS, mật khẩu, API key): chỉ có
    mẫu + hướng dẫn. Máy cài tự sinh/điền.
  - Không hứa "một file ZIP là bộ cài": đây là nguyên liệu + manifest + script cài.
  - Model lớn mặc định chỉ GHI CHECKSUM (--model-mode checksum); muốn đóng gói
    thật thì dùng --model-mode copy (chậm, tốn chỗ gấp đôi).
"""
from __future__ import annotations

import argparse
import datetime
import hashlib
import json
import os
import shutil
import subprocess
import sys

REPO_DEFAULT = "/mnt/usb/huong/cohere_streaming_web"
MODELS_DEFAULT = "/mnt/usb/huong/enotebook-models"

# Tệp cấu hình/di trú phải có trong gói để máy đích dựng lại được đúng hệ thống.
CONFIG_FILES = [
    "docker-compose.yml",
    "docker-compose.llm.yml",
    "docker-compose.cpu.yml",
    "Dockerfile",
    "Dockerfile.cpu",
    "Dockerfile.translation",
    "requirements.txt",
    "requirements-cpu.txt",
]

SMALL_IMAGES = ["enotebook-backend:v3.0.0", "chromadb/chroma:1.4.0", "nginx:1.27-alpine"]
# Image nặng chỉ đóng gói khi được yêu cầu rõ (tổng ~48 GB cho bộ đầy đủ).
HEAVY_IMAGES = ["cohere-asr:v2.0.0", "enotebook-translation:v1.0.0", "vllm/vllm-openai:v0.30.0"]


def run(cmd, **kwargs):
    result = subprocess.run(cmd, shell=isinstance(cmd, str), capture_output=True, text=True, **kwargs)
    if result.returncode != 0:
        raise RuntimeError("lệnh lỗi (%s): %s" % (" ".join(cmd) if isinstance(cmd, list) else cmd, result.stderr.strip()[:400]))
    return result.stdout.strip()


def sha256_file(path, chunk=1 << 20):
    digest = hashlib.sha256()
    with open(path, "rb") as handle:
        while True:
            block = handle.read(chunk)
            if not block:
                break
            digest.update(block)
    return digest.hexdigest()


def image_digest(image):
    """Digest nội dung (image ID) — dùng để đối chiếu sau khi load ở máy đích."""
    try:
        return run(["docker", "image", "inspect", "--format", "{{.Id}}", image])
    except RuntimeError:
        return ""


def image_size(image):
    try:
        out = run(["docker", "image", "inspect", "--format", "{{.Size}}", image])
        return int(out)
    except (RuntimeError, ValueError):
        return 0


def save_images(images, out_dir, images_dir):
    saved = []
    for image in images:
        if not image_digest(image):
            print("  BỎ QUA (không có trên máy): %s" % image)
            continue
        target = os.path.join(images_dir, image.replace("/", "_").replace(":", "_") + ".tar")
        print("  docker save %s -> %s" % (image, os.path.basename(target)))
        run(["docker", "save", "-o", target, image])
        saved.append({
            "image": image,
            "file": os.path.relpath(target, out_dir),
            "image_id": image_digest(image),
            "size_bytes": os.path.getsize(target),
            "sha256": sha256_file(target),
        })
    return saved


def collect_models(models_dir, mode, out_dir):
    entries = []
    for name in sorted(os.listdir(models_dir)):
        path = os.path.join(models_dir, name)
        if os.path.isfile(path):
            entries.append(_model_entry(name, path, mode, out_dir))
            continue
        for root, _dirs, files in os.walk(path):
            for filename in sorted(files):
                full = os.path.join(root, filename)
                rel = os.path.relpath(full, models_dir)
                entries.append(_model_entry(rel, full, mode, out_dir))
    return entries


def _model_entry(rel, full, mode, out_dir):
    entry = {
        "path": rel,
        "size_bytes": os.path.getsize(full),
        "sha256": sha256_file(full),
    }
    if mode == "copy":
        target = os.path.join(out_dir, "models", rel)
        os.makedirs(os.path.dirname(target), exist_ok=True)
        shutil.copy2(full, target)
        entry["packed"] = os.path.relpath(target, out_dir)
    return entry


def collect_config(repo, out_dir):
    packed = []
    config_dir = os.path.join(out_dir, "config")
    os.makedirs(config_dir, exist_ok=True)
    for name in CONFIG_FILES:
        source = os.path.join(repo, name)
        if not os.path.exists(source):
            continue
        target = os.path.join(config_dir, name)
        shutil.copy2(source, target)
        packed.append({"path": name, "sha256": sha256_file(target)})
    # Công cụ di trú + script vận hành (không mang theo dữ liệu).
    for name in ("scripts",):
        source = os.path.join(repo, name)
        if os.path.isdir(source):
            target = os.path.join(out_dir, "config", name)
            if os.path.isdir(target):
                shutil.rmtree(target)
            shutil.copytree(source, target, ignore=shutil.ignore_patterns("__pycache__", "*.pyc"))
            packed.append({"path": name + "/", "sha256": ""})
    return packed


def collect_tls(repo, out_dir):
    """Chỉ chứng chỉ CÔNG KHAI. Khoá riêng TLS là bí mật chạy — không vào gói."""
    tls_dir = os.path.join(out_dir, "tls")
    os.makedirs(tls_dir, exist_ok=True)
    entries = []
    cert = os.path.join(repo, "certs", "enotebook.crt")
    if os.path.exists(cert):
        target = os.path.join(tls_dir, "enotebook.crt")
        shutil.copy2(cert, target)
        entries.append({"path": "enotebook.crt", "sha256": sha256_file(target)})
    private = os.path.join(repo, "certs", "enotebook.key")
    if os.path.exists(private):
        print("  KHOÁ RIÊNG TLS: cố ý KHÔNG đóng gói — máy đích tự tạo/cấp lại (certs/enotebook.key)")
    return entries


def write_secrets_template(out_dir):
    secrets_dir = os.path.join(out_dir, "secrets")
    os.makedirs(secrets_dir, exist_ok=True)
    template = """# Mẫu bí mật chạy — ĐIỀN TAY trên máy đích, KHÔNG commit, KHÔNG nằm trong gói.
# 1) Khoá mã hoá API key của provider AI (W05). Sinh bằng:
#    head -c 32 /dev/urandom | base64 | tr -d '\\n' > /mnt/usb/huong/enotebook-deploy/secrets/enote_secret_key
ENOTE_SECRET_KEY_FILE=/run/secrets/enote_secret_key
#    và trỏ ENOTE_SECRET_FILE_HOST=<đường dẫn file khoá> khi chạy compose.
ENOTE_SECRET_FILE_HOST=
# 2) Mật khẩu quản trị lần đầu (W02). Bỏ trống thì hệ thống sinh ngẫu nhiên và
#    in MỘT LẦN trong log khởi động, tài khoản bị đánh dấu phải đổi mật khẩu.
ADMIN_BOOTSTRAP_PASSWORD=
# 3) Policy dữ liệu AI (W07): local_only | hybrid
AI_DATA_POLICY=local_only
# 4) TLS: khoá riêng KHÔNG có trong gói. Đặt certs/enotebook.key do đơn vị cấp,
#    hoặc dùng chứng chỉ nội bộ của đơn vị.
"""
    path = os.path.join(secrets_dir, "env.template")
    with open(path, "w", encoding="utf-8") as handle:
        handle.write(template)
    return path


def host_facts():
    facts = {}
    try:
        facts["docker_version"] = run(["docker", "version", "--format", "{{.Server.Version}}"])
        facts["compose_version"] = run(["docker", "compose", "version"]).split()[-1]
    except RuntimeError:
        pass
    try:
        facts["nvidia_smi"] = run(["nvidia-smi", "--query-gpu=name,driver_version,memory.total", "--format=csv,noheader"]).splitlines()
    except RuntimeError:
        facts["nvidia_smi"] = []
    try:
        facts["os"] = run("cat /etc/os-release | grep -E '^(NAME|VERSION)=' | tr '\\n' ' '")
    except RuntimeError:
        facts["os"] = ""
    return facts


def write_version_matrix(out_dir, manifest, facts):
    models = manifest["models"]
    total_model_bytes = sum(entry["size_bytes"] for entry in models)
    lines = [
        "# W14 — Ma trận phiên bản gói offline",
        "",
        "Sinh tự động bởi `scripts/airgap/prepare_bundle.py` lúc %s." % manifest["created_at"],
        "",
        "## Nền tảng đã kiểm tra khi đóng gói",
        "",
        "| Thành phần | Giá trị |",
        "|---|---|",
        "| Docker Engine | %s |" % facts.get("docker_version", "?"),
        "| Docker Compose | %s |" % facts.get("compose_version", "?"),
        "| GPU / driver | %s |" % ("; ".join(facts.get("nvidia_smi") or ["không có nvidia-smi"])),
        "| OS | %s |" % facts.get("os", "?"),
        "",
        "## Image",
        "",
        "| Image | Image ID | Dung lượng | SHA256 tệp tar |",
        "|---|---|---|---|",
    ]
    for entry in manifest["images"]:
        lines.append("| `%s` | `%s` | %.1f MB | `%s` |" % (
            entry["image"], entry["image_id"][:20], entry["size_bytes"] / 1e6, entry["sha256"][:16] + "…"))
    if not manifest["images"]:
        lines.append("| (chưa đóng gói image nào trong lần chạy này) | | | |")
    lines += [
        "",
        "## Model",
        "",
        "| Đường dẫn | Dung lượng | SHA256 | Đóng gói kèm |",
        "|---|---|---|---|",
    ]
    for entry in models[:40]:
        lines.append("| `%s` | %.1f MB | `%s` | %s |" % (
            entry["path"], entry["size_bytes"] / 1e6, entry["sha256"][:16] + "…",
            entry.get("packed", "chỉ checksum")))
    if len(models) > 40:
        lines.append("| … %d tệp nữa (xem manifest.json) | | | |" % (len(models) - 40))
    lines += [
        "",
        "Tổng dung lượng model: %.2f GB (chế độ `%s`)." % (total_model_bytes / 1e9, manifest["model_mode"]),
        "",
        "## Bí mật",
        "",
        "- Trong gói: chỉ có `secrets/env.template` (mẫu) và `tls/enotebook.crt` (công khai).",
        "- KHÔNG trong gói: `certs/enotebook.key`, khoá mã hoá `enote_secret_key`, mật khẩu, API key.",
        "- Máy đích phải tự sinh/điền theo `secrets/env.template` trước khi khởi động.",
        "",
        "## Giấy phép",
        "",
        "- Model LLM local: Qwen3.5-9B-AWQ (giấy phép kèm model tại thư mục model — đối chiếu trước khi phát hành).",
        "- vLLM, Chroma, nginx: theo giấy phép của từng dự án (Apache-2.0 / Apache-2.0 / BSD-2).",
        "- ASR/diarization/VAD/embedding/translation: kiểm tra tệp LICENSE trong từng image/thư mục model.",
        "- Đây là danh sách ĐỂ ĐỐI CHIẾU, không phải kết luận pháp lý.",
        "",
    ]
    path = os.path.join(out_dir, "VERSION-MATRIX.md")
    with open(path, "w", encoding="utf-8") as handle:
        handle.write("\n".join(lines) + "\n")
    return path


def main():
    parser = argparse.ArgumentParser(description="Dựng gói cài offline (air-gapped) cho E-Notebook")
    parser.add_argument("--repo", default=REPO_DEFAULT, help="thư mục repo trên máy có Internet")
    parser.add_argument("--models", default=MODELS_DEFAULT, help="thư mục model")
    parser.add_argument("--out", required=True, help="thư mục gói đầu ra")
    parser.add_argument("--images", default="small", help="'small' | 'all' | danh sách image cách nhau dấu phẩy")
    parser.add_argument("--model-mode", choices=["checksum", "copy"], default="checksum")
    parser.add_argument("--archive", action="store_true", help="đóng thêm một tar ngoài (tốn chỗ gấp đôi)")
    args = parser.parse_args()

    out_dir = os.path.abspath(args.out)
    images_dir = os.path.join(out_dir, "images")
    os.makedirs(images_dir, exist_ok=True)

    if args.images == "small":
        images = SMALL_IMAGES
    elif args.images == "all":
        images = SMALL_IMAGES + HEAVY_IMAGES
    elif args.images:
        images = [item.strip() for item in args.images.split(",") if item.strip()]
    else:
        images = []

    print("== Đóng gói image ==")
    saved_images = save_images(images, out_dir, images_dir)

    print("== Thu thập model (%s) ==" % args.model_mode)
    models = collect_models(args.models, args.model_mode, out_dir)

    print("== Tệp cấu hình, di trú, TLS công khai ==")
    config = collect_config(args.repo, out_dir)
    tls = collect_tls(args.repo, out_dir)
    write_secrets_template(out_dir)

    facts = host_facts()
    manifest = {
        "bundle_format": 1,
        "created_at": datetime.datetime.now().isoformat(timespec="seconds"),
        "host_facts": facts,
        "images": saved_images,
        "models": models,
        "model_mode": args.model_mode,
        "config": config,
        "tls_public": tls,
        "secrets": ["secrets/env.template"],
        "notes": [
            "Khoá riêng TLS và mọi bí mật chạy KHÔNG nằm trong gói.",
            "Máy đích: chạy preflight.py trước, rồi install_offline.sh.",
            "Đóng gói đủ image nặng: --images all (khoảng 48 GB cho bộ hiện tại).",
        ],
    }
    manifest_path = os.path.join(out_dir, "manifest.json")
    with open(manifest_path, "w", encoding="utf-8") as handle:
        json.dump(manifest, handle, ensure_ascii=False, indent=2)
        handle.write("\n")
    matrix_path = write_version_matrix(out_dir, manifest, facts)

    if args.archive:
        archive = out_dir.rstrip("/") + ".tar"
        print("== Đóng tar ngoài: %s ==" % archive)
        run(["tar", "-cf", archive, "-C", os.path.dirname(out_dir), os.path.basename(out_dir)])

    total = sum(entry["size_bytes"] for entry in saved_images) + sum(entry["size_bytes"] for entry in models if entry.get("packed"))
    print("\nXONG. Gói: %s" % out_dir)
    print("  manifest: %s" % manifest_path)
    print("  ma trận phiên bản: %s" % matrix_path)
    print("  image đóng gói: %d | model: %d tệp | dung lượng đóng gói: %.2f GB" % (
        len(saved_images), len(models), total / 1e9))


if __name__ == "__main__":
    sys.exit(main())
