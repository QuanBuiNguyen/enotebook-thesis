#!/usr/bin/env python3
"""E6 — chụp giao diện thật bằng Chrome headless (Playwright), 1440×900. Chỉ dữ liệu thử (cuộc họp 'EXPB …',
thư mục 'EXPB thực nghiệm 29-11'). Mỗi bước: tên ảnh, URL, hành động."""
import os
import sys
from pathlib import Path

from playwright.sync_api import sync_playwright

OUT = Path(__file__).resolve().parents[1] / "screenshots"
BASE = "https://127.0.0.1:8443"
ARGS = ["--no-sandbox", "--use-fake-ui-for-media-stream", "--use-fake-device-for-media-stream"]


def login(pg):
    pg.goto(BASE + "/")
    pg.wait_for_selector("#login-username")
    pg.fill("#login-username", os.environ["ENB_API_USER"])
    pg.fill("#login-password", os.environ["ENB_API_PASS"])
    pg.click("button[type=submit]")
    pg.wait_for_timeout(3000)


def browser(p, extra=()):
    b = p.chromium.launch(executable_path="/usr/bin/google-chrome", args=ARGS + list(extra))
    ctx = b.new_context(ignore_https_errors=True, viewport={"width": 1440, "height": 900}, locale="vi-VN",
                        permissions=["microphone"])
    return b, ctx.new_page()


def shot(pg, name):
    pg.screenshot(path=str(OUT / f"{name}.png"))
    print("saved", name, pg.url)


if __name__ == "__main__":
    step = sys.argv[1]
    with sync_playwright() as p:
        extra = ["--use-file-for-fake-audio-capture=/home/ptpm/thesis_transfer/work/A01_first60.wav"] if step in ("realtime", "realtime2") else []
        b, pg = browser(p, extra)
        login(pg)
        if step == "list":
            pg.goto(BASE + "/meetings?folder_id=23"); pg.wait_for_timeout(3000); shot(pg, "02_danh_sach_cuoc_hop_thu_muc_EXPB")
        elif step == "editor":
            pg.goto(BASE + "/meetings/1253"); pg.wait_for_timeout(3500); shot(pg, "05_trinh_soan_ban_phien_am_nhan_nguoi_noi")
        elif step == "folder":
            pg.goto(BASE + "/meetings"); pg.wait_for_timeout(2500)
            pg.get_by_text("EXPB thực n", exact=False).first.click(); pg.wait_for_timeout(3000)
            shot(pg, "02_danh_sach_cuoc_hop_thu_muc_EXPB")
        elif step == "summary":
            pg.goto(BASE + "/meetings/1253"); pg.wait_for_timeout(3000)
            pg.get_by_text("Tóm tắt", exact=True).first.click(); pg.wait_for_timeout(4000)
            shot(pg, "08_tom_tat_co_trich_dan")
        elif step == "summary_cite":
            pg.goto(BASE + "/meetings/1253"); pg.wait_for_timeout(3000)
            pg.get_by_text("Tóm tắt", exact=True).first.click(); pg.wait_for_timeout(4000)
            el = pg.get_by_text("[23]", exact=False).first
            el.scroll_into_view_if_needed(); pg.mouse.wheel(0, 250); pg.wait_for_timeout(1000)
            shot(pg, "08b_tom_tat_trich_dan_nguon")
        elif step == "newform":
            pg.goto(BASE + "/meetings/new"); pg.wait_for_timeout(3000)
            for el in pg.query_selector_all("input, select, textarea, button"):
                print(el.evaluate("e=>e.tagName"), el.get_attribute("name"), el.get_attribute("id"), el.get_attribute("type"), (el.inner_text() or "")[:30].replace("\n"," "))
            shot(pg, "_probe/newform")
        elif step == "upload":
            pg.goto(BASE + "/meetings/new"); pg.wait_for_timeout(2500)
            pg.get_by_text("Tải tệp âm thanh", exact=True).first.click(); pg.wait_for_timeout(800)
            pg.locator("input[name=title]:visible").fill("EXPB E6 tải tệp C03")
            pg.locator("select[name=config_id]:visible").select_option("1")
            pg.locator("input[name=file]").first.set_input_files("/home/ptpm/thesis_transfer/Phase18B_Experiment_Assets/Public_Datasets/functional_fixtures/C03/C03.wav")
            shot(pg, "03a_tai_tep_form")
            pg.get_by_text("Chuyển thành văn bản", exact=False).first.click(); pg.wait_for_timeout(1200)
            shot(pg, "03b_tai_tep_trang_thai_tac_vu")
            pg.wait_for_timeout(20000)
            shot(pg, "03c_tai_tep_hoan_thanh")
        elif step == "realtime":
            pg.goto(BASE + "/meetings/new"); pg.wait_for_timeout(2500)
            pg.get_by_text("Ghi trực tiếp", exact=True).first.click(); pg.wait_for_timeout(800)
            pg.locator("input[name=title]:visible").fill("EXPB E6 thời gian thực (micro giả: A01 60 s)")
            pg.locator("select[name=config_id]:visible").select_option("9")
            pg.get_by_text("Bắt đầu ghi", exact=False).first.click()
            pg.wait_for_timeout(25000)
            shot(pg, "04a_phien_thoi_gian_thuc_dang_chay")
            pg.wait_for_timeout(10000)
            shot(pg, "04b_phien_thoi_gian_thuc_35s")
            pg.click("#stop-btn"); pg.wait_for_timeout(4000)
            shot(pg, "04c_sau_khi_dung_dang_nang_cap")
            pg.wait_for_timeout(30000)
            shot(pg, "04d_sau_phien_am_lai")
            print("meeting url", pg.url)
        elif step == "realtime2":  # máy rảnh (sau E4), A01 60 s đầu qua micro giả
            pg.goto(BASE + "/meetings/new"); pg.wait_for_timeout(2500)
            pg.get_by_text("Ghi trực tiếp", exact=True).first.click(); pg.wait_for_timeout(800)
            pg.locator("input[name=title]:visible").fill("Demo — A01 phiên trực tiếp (micro giả, 60 s đầu)")
            pg.locator("select[name=config_id]:visible").select_option("9")
            pg.get_by_text("Bắt đầu ghi", exact=False).first.click()
            pg.wait_for_timeout(30000)
            shot(pg, "E4_phien_truc_tiep_A01_30s")
            pg.wait_for_timeout(25000)
            shot(pg, "E4_phien_truc_tiep_A01_55s")
            pg.click("#stop-btn"); pg.wait_for_timeout(4000)
            shot(pg, "E4_sau_khi_dung_dang_nang_cap")
            pg.wait_for_timeout(30000)
            shot(pg, "E4_sau_phien_am_lai")
            print("meeting url", pg.url)
        elif step == "voiceprints":
            pg.goto(BASE + "/voiceprints"); pg.wait_for_timeout(3500); shot(pg, "E4_trang_mau_giong")
        elif step == "history":
            pg.goto(BASE + "/meetings/1253"); pg.wait_for_timeout(3000)
            pg.get_by_text("Tóm tắt", exact=True).first.click(); pg.wait_for_timeout(3000)
            pg.get_by_text("Lịch sử phiên bản", exact=False).first.click(); pg.wait_for_timeout(3500)
            shot(pg, "06_lich_su_phien_ban")
        elif step == "presets":
            pg.goto(BASE + "/asr-configs"); pg.wait_for_timeout(3500); shot(pg, "09_cau_hinh_preset_ASR")
        elif step == "export":
            pg.goto(BASE + "/meetings/1253"); pg.wait_for_timeout(3000)
            with pg.expect_download() as dl:
                pg.get_by_text("Xuất Word", exact=False).first.click()
            d = dl.value
            d.save_as(str(OUT / "07_xuat_word_tep_tai_ve.docx"))
            pg.evaluate("document.querySelectorAll('.btn-primary').forEach(b=>{if(b.innerText.includes('Xuất Word'))b.style.outline='4px solid #e11d48'})")
            shot(pg, "07_xuat_word_nut_va_tai_ve")
            print("download", d.suggested_filename)
        elif step == "probe":
            pg.goto(BASE + sys.argv[2]); pg.wait_for_timeout(3500)
            for el in pg.query_selector_all("button, a, [role=tab]"):
                t = (el.inner_text() or "").strip().replace("\n", " ")
                if t:
                    print(repr(t[:40]), el.get_attribute("hx-get") or el.get_attribute("href") or el.get_attribute("onclick") or "")
            shot(pg, "_probe/" + sys.argv[3])
        b.close()
