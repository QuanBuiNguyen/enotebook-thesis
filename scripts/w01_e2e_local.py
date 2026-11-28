#!/usr/bin/env python3
"""W01 E2E — kiểm chứng qua HTTP thật, trên chính binary của backend.

Khác với handler test (chạy trong tiến trình test), script này build và chạy
`cmd/main.go` như production, rồi gọi API qua HTTP để chứng minh:
  - route đăng ký trong main.go thật sự đi qua AuthMiddleware;
  - member không xoá được cuộc họp của người khác / khác tổ chức (404);
  - batch trộn bị từ chối và KHÔNG có xoá một phần;
  - ID rỗng/không hợp lệ trả 400; ID trùng được dedupe.

Chỉ dùng DB SQLite tạm và dữ liệu tổng hợp, không chạm server triển khai.

  python3 scripts/w01_e2e_local.py [--port 8099]
"""

from __future__ import annotations

import argparse
import json
import os
import shutil
import signal
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request

REPO = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
BACKEND = os.path.join(REPO, "backend")


def call(method: str, url: str, token: str | None = None, payload=None):
    data = None
    headers = {}
    if payload is not None:
        data = json.dumps(payload).encode()
        headers["Content-Type"] = "application/json"
    if token:
        headers["Authorization"] = "Bearer " + token
    req = urllib.request.Request(url, data=data, headers=headers, method=method)
    try:
        with urllib.request.urlopen(req, timeout=15) as resp:
            body = resp.read().decode()
            return resp.status, body
    except urllib.error.HTTPError as exc:
        return exc.code, exc.read().decode()


def item_id(obj: dict):
    """Model Go không gắn json tag cho ID nên khoá có thể là 'ID' hoặc 'id'."""
    for key in ("id", "ID", "Id"):
        if key in obj:
            return obj[key]
    return None


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--port", type=int, default=8099)
    args = ap.parse_args()

    work = tempfile.mkdtemp(prefix="w01-e2e-")
    binary = os.path.join(work, "enotebook-backend.exe" if os.name == "nt" else "enotebook-backend")
    db = os.path.join(work, "e2e.db")
    uploads = os.path.join(work, "uploads")
    os.makedirs(uploads, exist_ok=True)

    print("== 1. build binary ==")
    build = subprocess.run(["go", "build", "-o", binary, "./cmd"], cwd=BACKEND, capture_output=True, text=True)
    if build.returncode != 0:
        print(build.stdout + build.stderr)
        return 1
    print("   ok:", binary)

    env = dict(os.environ)
    env.update({
        "PORT": str(args.port),
        "SERVER_HOST": "127.0.0.1",
        "DATABASE_PATH": db,
        "UPLOAD_DIR": uploads,
        "JWT_SECRET": "w01-e2e-secret",
        "ALLOWED_ORIGINS": "*",
        "AI_BASE_URL": "http://127.0.0.1:9/v1",
        "AI_API_KEY": "unused",
        "STT_SERVICE_URL": "http://127.0.0.1:9",
        "CHROMA_URL": "http://127.0.0.1:9",
        "TRANSLATION_SERVICE_URL": "http://127.0.0.1:9",
    })
    base = f"http://127.0.0.1:{args.port}"

    print("== 2. chạy server (DB tạm) ==")
    # Ghi log ra file chứ không dùng PIPE: log Go nhiều, pipe đầy sẽ chặn server
    # giữa các request và làm test treo.
    log_path = os.path.join(work, "server.log")
    log_file = open(log_path, "w", encoding="utf-8", errors="replace")
    proc = subprocess.Popen([binary], cwd=BACKEND, env=env,
                            stdout=log_file, stderr=subprocess.STDOUT, text=True)

    def server_log_tail(lines: int = 40) -> str:
        try:
            with open(log_path, encoding="utf-8", errors="replace") as fh:
                return "".join(fh.readlines()[-lines:])
        except OSError:
            return "(không đọc được log)"

    results: list[tuple[str, bool, str]] = []
    try:
        ready = False
        for _ in range(60):
            if proc.poll() is not None:
                print("   server thoát sớm:\n" + server_log_tail())
                return 1
            try:
                status, _ = call("GET", f"{base}/health")
                if status == 200:
                    ready = True
                    break
            except Exception:
                time.sleep(0.5)
        if not ready:
            print("   server không lên trong 30s")
            return 1
        print("   /health = 200")

        def check(name, cond, detail=""):
            results.append((name, bool(cond), detail))
            print(("   PASS  " if cond else "   FAIL  ") + name + (f"  [{detail}]" if detail else ""))

        print("== 3. đăng nhập ==")
        # Tài khoản admin seed sẵn của ứng dụng (mật khẩu mặc định dev trong main.go).
        status, body = call("POST", f"{base}/api/login", payload={"username": "admin", "password": "admin"})
        admin_token = json.loads(body).get("token") if status == 200 else None
        check("admin đăng nhập được", status == 200 and bool(admin_token), f"status={status}")

        print("== 4. tạo người dùng và cuộc họp tổng hợp ==")
        users = {}
        for name, org, role in (("w01-mem-1", 1, "member"), ("w01-mem-2", 1, "member"), ("w01-mem-org2", 2, "member")):
            status, body = call("POST", f"{base}/api/register", admin_token,
                                {"username": name, "full_name": name, "email": "", "password": "w01-Pass!23",
                                 "org_id": org, "role": role})
            if status != 200:
                check(f"tạo user {name}", False, f"status={status} body={body[:120]}")
                return 1
            users[name] = item_id(json.loads(body))
            if not users[name]:
                check(f"tạo user {name}", False, f"body={body[:160]}")
                return 1
        status, body = call("POST", f"{base}/api/login", payload={"username": "w01-mem-1", "password": "w01-Pass!23"})
        token1 = json.loads(body).get("token")
        status, body = call("POST", f"{base}/api/login", payload={"username": "w01-mem-org2", "password": "w01-Pass!23"})
        token_org2 = json.loads(body).get("token")
        check("member đăng nhập được", bool(token1) and bool(token_org2))

        def create_meeting(token, title):
            status, body = call("POST", f"{base}/api/meetings", token, {"title": title, "description": ""})
            if status not in (200, 201):
                raise RuntimeError(f"create meeting status={status} body={body[:200]}")
            return json.loads(body)
        mine = item_id(create_meeting(token1, "w01 E2E của mem-1"))
        others = item_id(create_meeting(token_org2, "w01 E2E của org2"))
        check("tạo được cuộc họp qua API", bool(mine) and bool(others), f"ids={mine},{others}")

        print("== 5. các ca kiểm chứng ==")
        status, body = call("POST", f"{base}/api/meetings/bulk-delete", None, {"ids": [mine]})
        check("khách chưa đăng nhập -> 401", status == 401, f"status={status}")

        status, body = call("POST", f"{base}/api/meetings/bulk-delete", token1, {"ids": [others]})
        check("member xoá cuộc họp của người khác -> 404", status == 404, f"status={status} body={body[:80]}")
        # Đọc lại bằng CHÍNH chủ sở hữu: admin khác tổ chức không được đọc (404 là đúng).
        status, _ = call("GET", f"{base}/api/meetings/{others}", token_org2)
        check("cuộc họp của người khác còn nguyên (đọc bằng chủ sở hữu)", status == 200, f"GET status={status}")

        status, body = call("POST", f"{base}/api/meetings/bulk-delete", admin_token, {"ids": [others]})
        check("admin khác tổ chức -> 404", status == 404, f"status={status} body={body[:80]}")

        status, body = call("POST", f"{base}/api/meetings/bulk-delete", token1, {"ids": [mine, others]})
        check("batch trộn -> 404", status == 404, f"status={status}")
        status, _ = call("GET", f"{base}/api/meetings/{mine}", admin_token)
        check("batch trộn không xoá một phần (cuộc họp của mình còn)", status == 200, f"GET status={status}")

        status, body = call("POST", f"{base}/api/meetings/bulk-delete", token1, {"ids": [mine, 987654]})
        check("batch có ID không tồn tại -> 404 và không xoá gì", status == 404, f"status={status}")
        status, _ = call("GET", f"{base}/api/meetings/{mine}", admin_token)
        check("cuộc họp vẫn còn sau batch có ID lạ", status == 200, f"GET status={status}")

        for label, payload in (("ids rỗng", {"ids": []}), ("ID 0", {"ids": [0]})):
            status, body = call("POST", f"{base}/api/meetings/bulk-delete", token1, payload)
            check(f"{label} -> 400", status == 400, f"status={status} body={body[:60]}")

        status, body = call("POST", f"{base}/api/meetings/bulk-delete", token1,
                            {"ids": [mine, mine, mine]})
        ok = status == 200 and json.loads(body).get("deleted") == 1
        check("ID trùng -> 200 và deleted=1", ok, f"status={status} body={body[:80]}")
        status, _ = call("GET", f"{base}/api/meetings/{mine}", admin_token)
        check("cuộc họp của mình đã bị xoá thật", status == 404, f"GET status={status}")
    finally:
        if proc.poll() is None:
            # Chỉ terminate tiến trình con; không gửi CTRL_BREAK vào console group
            # trên Windows vì nó giết luôn tiến trình gọi.
            proc.terminate()
            try:
                proc.wait(timeout=10)
            except subprocess.TimeoutExpired:
                proc.kill()
                proc.wait(timeout=5)

    passed = sum(1 for _, ok, _ in results if ok)
    print(f"\n== KẾT LUẬN: {passed}/{len(results)} ca PASS ==")
    report = {"total": len(results), "passed": passed,
              "results": [{"name": n, "pass": ok, "detail": d} for n, ok, d in results]}
    out = os.environ.get("W01_REPORT")
    if out:
        with open(out, "w", encoding="utf-8") as fh:
            json.dump(report, fh, indent=2, ensure_ascii=False)
        print("report:", out)
    shutil.rmtree(work, ignore_errors=True)
    return 0 if passed == len(results) else 2


if __name__ == "__main__":
    sys.exit(main())
