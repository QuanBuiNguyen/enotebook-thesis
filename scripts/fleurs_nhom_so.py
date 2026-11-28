#!/usr/bin/env python3
"""Nhóm 1 — CHẤM LẠI NHÓM SỐ theo đúng quy tắc trong skill (đừng so thô!).

Vì sao: tham chiếu FLEURS ghi số bằng chữ số (`1967`), mô hình đọc thành chữ (`một chín sáu bảy`) ⇒ so thô
đếm oan câu đọc ĐÚNG thành lỗi (skill đã ghi: so thô cho "49% lỗi số" trong khi số thật chỉ 6/402 token).

Ở đây chỉ hỏi câu đúng: chỗ tham chiếu có số, mô hình có ĐỌC RA MỘT CÁCH ĐỌC SỐ nào không?
  - "đọc được (khác định dạng)" = trong đoạn chữ tương ứng của biên bản có ít nhất một từ số (chữ số hoặc
     từ chỉ số) ⇒ KHÔNG tính là mất nội dung.
  - "MẤT HẲN" = không có từ số nào ⇒ lỗi thật.
Đọc bản chép đã lưu (không cần chạy lại dịch vụ).
"""
import json
import os
import re
import sys
from pathlib import Path

sys.path.insert(0, "/repo")
from tests.test_metrics import normalize_text  # noqa: E402

W = Path(os.environ.get("FLEURS_DIR", "/f"))
OUT = Path(os.environ.get("OUT_DIR", "/app/out"))
TEN = os.environ.get("TEN", "A_goc")

CHU_SO = {"không", "một", "mốt", "hai", "ba", "bốn", "tư", "năm", "lăm", "sáu", "bảy", "tám", "chín",
          "mười", "mươi", "trăm", "nghìn", "ngàn", "triệu", "tỷ", "tỉ", "linh", "lẻ", "chục", "chục",
          "không", "phẩy"}


def la_so(w):
    return bool(re.search(r"\d", w)) or w in CHU_SO


def tok(s):
    return normalize_text(s or "").split()


def canh_chinh(ref, hyp):
    """Trả danh sách (i, j1, j2) cho mỗi từ tham chiếu: đoạn biên bản ứng với nó."""
    import difflib
    sm = difflib.SequenceMatcher(None, ref, hyp)
    ra = [None] * len(ref)
    for tag, i1, i2, j1, j2 in sm.get_opcodes():
        if tag == "equal":
            for k in range(i2 - i1):
                ra[i1 + k] = (j1 + k, j1 + k + 1)
        elif tag == "replace":
            n = max(1, i2 - i1)
            for k in range(i2 - i1):
                a = j1 + (j2 - j1) * k // n
                b = j1 + (j2 - j1) * (k + 1) // n
                ra[i1 + k] = (a, max(b, a + 1))
        elif tag == "delete":
            for k in range(i1, i2):
                ra[k] = (j1, j1)
        # insert: không thuộc từ tham chiếu nào
    return ra


kq = json.loads((OUT / f"fleurs_hyp_{TEN}.json").read_text(encoding="utf-8"))
tong = mat = doc_khac = 0
vi_du = []
for it in kq:
    p = W / "ref" / f"{it['ten']}.txt"
    if not p.exists():
        continue
    ref, hyp = tok(p.read_text(encoding="utf-8")), tok(it["hyp"])
    cc = canh_chinh(ref, hyp)
    for i, w in enumerate(ref):
        if not la_so(w):
            continue
        tong += 1
        j1, j2 = cc[i] or (0, 0)
        doan = hyp[j1:j2]
        if any(x == w for x in doan):
            mat += 1
        elif any(la_so(x) for x in doan):
            doc_khac += 1
            if len(vi_du) < 6:
                vi_du.append(f"{w} → \"{' '.join(doan) or '(trống)'}\"")
        else:
            if len(vi_du) < 6:
                vi_du.append(f"{w} → \"{' '.join(doan) or '(trống)'}\" (KHÔNG có từ số nào)")

print(f"nhóm SỐ (biến thể {TEN}) — {tong} token tham chiếu là số/chữ số")
print(f"  khớp nguyên   : {mat}")
print(f"  đọc KHÁC dạng : {doc_khac}  ← KHÔNG tính là lỗi mất nội dung")
print(f"  MẤT HẲN       : {tong - mat - doc_khac}")
print(f"  ví dụ         : {' · '.join(vi_du) or '—'}")
print("XONG-NHOM-SO")
