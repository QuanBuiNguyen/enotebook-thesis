#!/usr/bin/env python3
"""Mục 7: bốn ảnh bằng chứng PNG cho phụ lục. Văn bản lấy nguyên từ nhật ký; che IP/tên máy/token trước khi chụp."""
import html
import json
import os
import re
import sys
from pathlib import Path

from playwright.sync_api import sync_playwright

EXP = Path(__file__).resolve().parents[1]
OUT = EXP / "appendix" / "evidence"


def mask(s):
    s = re.sub(r"\b(?:\d{1,3}\.){3}\d{1,3}\b", "<IP>", s)
    s = re.sub(r"eyJ[\w-]{10,}\.[\w-]{10,}\.[\w-]{10,}", "<token>", s)
    s = re.sub(r"enote_[0-9a-f]{20,}", "<khóa>", s)
    return s.replace(os.uname().nodename, "<máy-chủ>")


def term(title, text):
    return f"""<html><head><meta charset=utf-8><style>body{{margin:0;background:#fff;font-family:'DejaVu Sans Mono',monospace}}
.t{{background:#1e1e1e;color:#e6e6e6;margin:16px;border-radius:8px;overflow:hidden}}
.h{{background:#333;color:#ccc;padding:6px 12px;font:13px sans-serif}}pre{{margin:0;padding:14px 16px;font-size:14px;line-height:1.45;white-space:pre-wrap;word-break:break-all}}
.hl{{color:#7ee787;font-weight:bold}}</style></head><body><div class=t><div class=h>{html.escape(title)}</div><pre>{text}</pre></div></body></html>"""


def lines_hl(lines, pat):
    return "\n".join(f"<span class=hl>{html.escape(l)}</span>" if re.search(pat, l) else html.escape(l) for l in lines)


def main():
    log = (EXP / "logs/driver_r3.log").read_text(encoding="utf-8").splitlines()
    res = next(l for l in log if l.startswith('{"run_id": "E0g_A01_id1_r1"'))
    md5 = [l for l in log if "hyp/E0" in l and len(l.split()[0]) == 32]
    cmd = ("$ python scripts/run_one.py --run-id E0g_A01_id1_r1 --exp E0 --dataset A01 --sample A01_0_900 --split full \\\n"
           "    --wav $A/audio/test2_eval_0_900.wav --ref $A/reference_approved_0_900.txt --preset 1 --repeat 1 --via product\n"
           "# (trích scripts/driver_r3.sh; $A = thư mục tài sản thực nghiệm)")
    d = json.loads(res)
    keep = {k: d[k] for k in ("run_id", "status", "WER", "CER", "S", "D", "I", "proc_s", "rtf", "gating_log", "n_chunks", "meeting_id") if k in d}
    t1 = html.escape(mask(cmd)) + "\n" + lines_hl([mask(json.dumps(keep, ensure_ascii=False))], ".") + "\n\n$ md5sum hyp/E0f_A01_id1_r1.txt hyp/E0g_A01_id1_r*.txt\n" + html.escape("\n".join(md5))
    t3 = lines_hl(mask((EXP / "logs/D1_unit_tests_3of3.txt").read_text(encoding="utf-8")).splitlines(), r"đạt$")
    def c03_lines(f):
        d = json.loads((EXP / f).read_text(encoding="utf-8"))
        tid = d.get("task_id")
        ls = re.findall(r"\[2026-[^\]]*\] \[INFO\] [^\"]*", json.dumps(d, ensure_ascii=False))
        i = next(k for k, l in enumerate(ls) if tid in l)  # từ dòng đầu của chính tác vụ C03
        return [l for l in ls[i:] if tid in l or "Task " not in l and re.search("VAD detected|Merged chunks", l)]
    t4 = ""
    for f, cm in (("logs/E1_id1_C_C03.json", "a759c31 — trước khi sửa D1"), ("logs/E1f_id1_C_C03.json", "dc4f4dc — sau khi sửa D1"),
                  ("logs/E1g_id1_C_C03.json", "a685406 — sau khi sửa D1 và D3")):
        t4 += f"# {f} — các dòng của tác vụ C03 (giờ UTC) — {cm}\n" + lines_hl([mask(l) for l in c03_lines(f)], r"Merged chunks shorter than 3\.5s: 2 -> 1|built 2 chunks") + "\n\n"
    t4 = t4.rstrip()
    pages = {"BC1_lenh_do_va_ket_qua.png": ("E0 vòng 3 — lệnh đo và dòng kết quả (commit a685406)", t1),
             "BC3_kiem_thu_don_vi_3_3.png": ("tests/test_merge_short_chunks_cap.py — 3/3 đạt", t3),
             "BC4_C03_nhat_ky_gop_khung.png": ("C03 (hai câu cách nhau bởi khoảng lặng) — nhật ký ASR qua ba vòng đo, preset id1", t4)}
    with sync_playwright() as p:
        b = p.chromium.launch(executable_path="/usr/bin/google-chrome", args=["--no-sandbox"])
        pg = b.new_page(viewport={"width": 1440, "height": 400})
        for name, (title, body) in pages.items():
            pg.set_content(term(title, body)); pg.wait_for_timeout(300)
            pg.locator(".t").screenshot(path=str(OUT / name)); print("saved", name)
        b.close()


if __name__ == "__main__":
    main()
