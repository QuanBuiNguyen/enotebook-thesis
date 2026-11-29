#!/usr/bin/env python3
"""Ảnh GD-s1…GD-s8 (Giao việc D) và ảnh thư mục "Demo hội đồng" (mục 8). 1440×900, giao diện sáng, chỉ dữ liệu thử (A01, C03)."""
import os
import sys
from pathlib import Path

from playwright.sync_api import sync_playwright

OUT = Path("/home/ptpm/thesis_transfer/thesis_software_tests_20261129/screenshots")
BASE = "https://127.0.0.1:8443"
C03 = "/home/ptpm/thesis_transfer/Phase18B_Experiment_Assets/Public_Datasets/functional_fixtures/C03/C03.wav"


def run(steps):
    with sync_playwright() as p:
        b = p.chromium.launch(executable_path="/usr/bin/google-chrome", args=["--no-sandbox"])
        ctx = b.new_context(ignore_https_errors=True, viewport={"width": 1440, "height": 900}, locale="vi-VN", color_scheme="light")
        pg = ctx.new_page()
        pg.goto(BASE + "/"); pg.wait_for_selector("#login-username")
        pg.fill("#login-username", os.environ["ENB_API_USER"]); pg.fill("#login-password", os.environ["ENB_API_PASS"])
        pg.click("button[type=submit]"); pg.wait_for_timeout(3000)
        pg.evaluate("try{localStorage.setItem('theme','light')}catch(e){}")
        for st in steps:
            globals()["s_" + st](pg)
        b.close()


def shot(pg, name):
    pg.screenshot(path=str(OUT / f"{name}.png")); print("saved", name, pg.url)


def s_s3(pg):
    pg.goto(BASE + "/meetings/new"); pg.wait_for_timeout(2500)
    pg.get_by_text("Tải tệp âm thanh", exact=True).first.click(); pg.wait_for_timeout(800)
    pg.locator("input[name=title]:visible").fill("Demo 5 — C03 (hai câu ngắn): ghép khung đúng sau khi sửa D1")
    pg.locator("select[name=config_id]:visible").select_option("1")
    pg.locator("input[name=file]").first.set_input_files(C03)
    shot(pg, "GD-s3a_hop_thoai_tai_tep")
    pg.get_by_text("Chuyển thành văn bản", exact=False).first.click(); pg.wait_for_timeout(1500)
    shot(pg, "GD-s3")
    pg.wait_for_timeout(20000)
    shot(pg, "GD-s3b_hoan_thanh")


def s_s1(pg):
    pg.goto(BASE + "/"); pg.wait_for_timeout(3500); shot(pg, "GD-s1b_tong_quan")
    pg.goto(BASE + "/meetings?folder=26"); pg.wait_for_timeout(3500); shot(pg, "GD-s1")


def s_s4(pg):
    pg.goto(BASE + "/meetings/1287"); pg.wait_for_timeout(3500)
    pg.get_by_text("Đoạn nhỏ", exact=True).first.click(); pg.wait_for_timeout(2500)
    shot(pg, "GD-s4")


def s_s5(pg):
    pg.goto(BASE + "/meetings/1264"); pg.wait_for_timeout(3500)
    pg.get_by_text("Tóm tắt", exact=True).first.click(); pg.wait_for_timeout(3000)
    pg.wait_for_timeout(3000)
    pg.locator("text=Lịch sử phiên bản").last.click(); pg.wait_for_timeout(6000)
    el = pg.locator("text=correction").first
    if el.count():
        el.scroll_into_view_if_needed(); pg.mouse.wheel(0, -250); pg.wait_for_timeout(800)
    shot(pg, "GD-s5")


def s_s6(pg):
    pg.goto(BASE + "/meetings/1288"); pg.wait_for_timeout(3500)
    pg.get_by_text("Tóm tắt", exact=True).first.click(); pg.wait_for_timeout(4000)
    pg.mouse.move(800, 600); pg.mouse.wheel(0, 650); pg.wait_for_timeout(1000); shot(pg, "GD-s6")
    pg.get_by_text("Việc cần làm", exact=True).first.click(); pg.wait_for_timeout(3000); shot(pg, "GD-s6b_viec_can_lam")


def s_s7(pg):
    pg.goto(BASE + "/asr-configs"); pg.wait_for_timeout(3500); shot(pg, "GD-s7")
    pg.locator("[hx-get^='/api/asr-configs/'][hx-get$='/edit'], [hx-get*='/api/asr-configs/'][title*='Sửa'], .fa-edit").first.click()
    pg.wait_for_timeout(3500); shot(pg, "GD-s7b_bieu_mau_sua")


def s_s8(pg):
    pg.goto(BASE + "/voiceprints"); pg.wait_for_timeout(3500); shot(pg, "GD-s8")
    pg.goto(BASE + "/settings"); pg.wait_for_timeout(3000)
    pg.get_by_text("Giọng mẫu (nhận diện người nói)", exact=False).first.scroll_into_view_if_needed(); pg.wait_for_timeout(800)
    shot(pg, "GD-s8b_dang_ky_mau_giong")



def _clip_to(pg, text):
    """Cắt ảnh từ đầu trang tới hết hàng chứa `text` (chỉ để lộ các mẫu giọng thử)."""
    row = pg.get_by_text(text, exact=True).first
    box = row.bounding_box()
    return {"x": 0, "y": 0, "width": 1440, "height": int(box["y"] + box["height"] + 40)}


def s_s8crop(pg):
    pg.goto(BASE + "/voiceprints"); pg.wait_for_timeout(3500)
    clip = _clip_to(pg, "Kiểm thử A")
    for name in ("GD-s8a_trang_giong_mau", "E4_trang_mau_giong"):
        pg.screenshot(path=str(OUT / f"{name}.png"), clip=clip); print("saved", name, clip)
    pg.goto(BASE + "/settings"); pg.wait_for_timeout(3000)
    pg.get_by_text("Giọng mẫu (nhận diện người nói)", exact=False).first.scroll_into_view_if_needed(); pg.wait_for_timeout(800)
    clip = _clip_to(pg, "Kiểm thử A")
    pg.screenshot(path=str(OUT / "GD-s8.png"), clip=clip); print("saved GD-s8", clip)


if __name__ == "__main__":
    run(sys.argv[1:])
