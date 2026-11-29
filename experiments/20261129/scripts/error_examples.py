#!/usr/bin/env python3
"""Trích ví dụ lỗi tiêu biểu theo bộ dữ liệu (E1, preset id1). Mỗi lỗi là một cụm thao tác sửa liên tiếp
(thay/xóa/chèn) trên âm tiết đã chuẩn hóa VN-EVAL-2, kèm 3 âm tiết ngữ cảnh mỗi bên.
Phân loại theo luật đơn giản, ghi rõ đây là phân loại heuristic:
  so      : cụm lỗi có chữ số hoặc từ chỉ số (một, hai, … mươi, trăm, nghìn…)
  ten_rieng: âm tiết chuẩn bị lỗi viết HOA chữ đầu trong bản chuẩn gốc và không đứng đầu câu
  thuat_ngu: âm tiết chứa ký tự không có trong chữ Việt (f, j, w, z) hoặc là từ tiếng Anh trong B09
  ranh_gioi: (chỉ bộ dài A01/B06/B07) lỗi nằm trong ±2 âm tiết quanh ranh giới segment của hệ thống
  khac
Dùng: error_examples.py <prefix> <dataset> [n=10]"""
import json
import re
import sys
from pathlib import Path

from rapidfuzz.distance import Levenshtein

sys.path.insert(0, str(Path(__file__).resolve().parent))
import agg  # noqa: E402
import exp_lib as L  # noqa: E402

norm = L.vn_eval2.normalize
NUMW = set("không một hai ba bốn năm sáu bảy tám chín mười mươi trăm nghìn ngàn triệu tỷ tỉ linh lẻ mốt tư lăm".split())


def clusters(r, h):
    ops = Levenshtein.editops(r, h)
    out, cur = [], None
    for op in ops:
        if cur and op.src_pos <= cur["r1"] + 1 and op.dest_pos <= cur["h1"] + 1:
            cur["ops"].append(op)
            cur["r1"] = max(cur["r1"], op.src_pos + (op.tag != "insert"))
            cur["h1"] = max(cur["h1"], op.dest_pos + (op.tag != "delete"))
        else:
            cur = {"ops": [op], "r0": op.src_pos, "h0": op.dest_pos,
                   "r1": op.src_pos + (op.tag != "insert"), "h1": op.dest_pos + (op.tag != "delete")}
            out.append(cur)
    return out


def cased_tokens(ref_raw):
    """Âm tiết của bản chuẩn gốc (giữ hoa thường), cùng thứ tự với normalize()."""
    toks = []
    for line in ref_raw.splitlines():
        start = True
        for w in re.findall(r"[\w]+|[.!?]", line):
            if w in ".!?":
                start = True
                continue
            for t in norm(w).split():
                toks.append((t, w[:1].isupper() and not start and not line.isupper()))  # VIVOS toàn chữ HOA
                start = False
    return toks


def main(prefix, dataset, n=10):
    rows, _ = agg.load()
    rows = [r for r in rows if r["run_id"].startswith(prefix + "_") and r["dataset"] == dataset]
    long = dataset in ("A01", "B06", "B07")
    cand = []
    for r in rows:
        ref_raw = (L.EXP / "ref" / f"{r['run_id']}.txt").read_text(encoding="utf-8")
        hyp_raw = (L.EXP / "hyp" / f"{r['run_id']}.txt").read_text(encoding="utf-8")
        R, H = norm(ref_raw).split(), norm(hyp_raw).split()
        cas = cased_tokens(ref_raw)
        caps = [c for _, c in cas] if len(cas) == len(R) else [False] * len(R)
        bounds = set()
        if long:
            k = 0
            for line in hyp_raw.splitlines():
                k += len(norm(line).split())
                bounds.add(k)
        for c in clusters(R, H):
            rs, hs = R[c["r0"]:c["r1"]], H[c["h0"]:c["h1"]]
            txt = " ".join(rs + hs)
            if re.search(r"\d", txt) or any(t in NUMW for t in rs + hs):
                cat = "so"
            elif any(caps[i] for i in range(c["r0"], min(c["r1"], len(caps)))):
                cat = "ten_rieng"
            elif re.search(r"[fjwz]", txt):
                cat = "thuat_ngu"
            elif long and any(abs(c["h0"] - b) <= 2 or abs(c["h1"] - b) <= 2 for b in bounds):
                cat = "ranh_gioi"
            else:
                cat = "khac"
            cand.append(dict(run_id=r["run_id"], sample_id=r["sample_id"], cat=cat, size=len(c["ops"]),
                             ref=" ".join(R[max(0, c["r0"] - 3):c["r0"]]) + " [" + " ".join(rs) + "] " + " ".join(R[c["r1"]:c["r1"] + 3]),
                             hyp=" ".join(H[max(0, c["h0"] - 3):c["h0"]]) + " [" + " ".join(hs) + "] " + " ".join(H[c["h1"]:c["h1"] + 3]),
                             tags="".join(sorted({o.tag[0] for o in c["ops"]}))))
    counts = {}
    for c in cand:
        counts[c["cat"]] = counts.get(c["cat"], 0) + 1
    # chọn: lần lượt mỗi loại một ví dụ (cụm lớn trước), lặp tới đủ n
    pick, order = [], ["ten_rieng", "so", "thuat_ngu", "ranh_gioi", "khac"]
    pools = {k: sorted([c for c in cand if c["cat"] == k], key=lambda c: -c["size"]) for k in order}
    while len(pick) < n and any(pools.values()):
        for k in order:
            if pools[k] and len(pick) < n:
                pick.append(pools[k].pop(0))
    return counts, pick


if __name__ == "__main__":
    counts, pick = main(sys.argv[1], sys.argv[2], int(sys.argv[3]) if len(sys.argv) > 3 else 10)
    print(json.dumps({"counts": counts, "examples": pick}, ensure_ascii=False, indent=1))
