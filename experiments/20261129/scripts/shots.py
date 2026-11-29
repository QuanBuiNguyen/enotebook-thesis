#!/usr/bin/env python3
"""E6 — chụp giao diện thật (Chrome headless qua Playwright, 1440×900). Chỉ dùng dữ liệu thử (cuộc họp 'EXPB …').
Dùng: shots.py <tên_ảnh> <url_tương_đối> [selector_chờ] [js_trước_khi_chụp]
      shots.py login   (ảnh màn đăng nhập, chưa đăng nhập)"""
import os
import sys
from pathlib import Path

from playwright.sync_api import sync_playwright

OUT = Path(__file__).resolve().parents[1] / "screenshots"
BASE = "https://127.0.0.1:8443"


def run(name, url=None, wait=None, js=None, full=False):
    with sync_playwright() as p:
        b = p.chromium.launch(executable_path="/usr/bin/google-chrome", args=["--no-sandbox"])
        ctx = b.new_context(ignore_https_errors=True, viewport={"width": 1440, "height": 900}, locale="vi-VN")
        pg = ctx.new_page()
        pg.goto(BASE + "/")
        pg.wait_for_selector("#login-username")
        if name == "login":
            pg.fill("#login-username", os.environ["ENB_API_USER"])
            pg.wait_for_timeout(3000)
            pg.screenshot(path=str(OUT / "01_dang_nhap.png"))
            b.close()
            return
        pg.fill("#login-username", os.environ["ENB_API_USER"])
        pg.fill("#login-password", os.environ["ENB_API_PASS"])
        pg.click("button[type=submit]")
        pg.wait_for_timeout(2500)
        if url:
            pg.goto(BASE + url)
            pg.wait_for_timeout(2500)
        if wait:
            pg.wait_for_selector(wait, timeout=20000)
        if js:
            pg.evaluate(js)
            pg.wait_for_timeout(2500)
        pg.screenshot(path=str(OUT / f"{name}.png"), full_page=full)
        print("saved", name, pg.url)
        b.close()


if __name__ == "__main__":
    a = sys.argv[1:] + [None] * 4
    run(a[0], a[1], a[2], a[3])
