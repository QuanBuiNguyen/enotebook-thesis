"""Tổng hợp runs.csv: WER/CER GỘP (Σlỗi/Σtừ chuẩn) theo nhóm. Mỗi run_id lấy dòng completed cuối cùng."""
import csv
import sys
from collections import OrderedDict, defaultdict
from pathlib import Path

EXP = Path(__file__).resolve().parents[1]


def load(path=EXP / "runs.csv"):
    rows = OrderedDict()
    allrows = []
    with open(path, encoding="utf-8") as fh:
        for r in csv.DictReader(fh):
            allrows.append(r)
            if r["status"] == "completed":
                rows[r["run_id"]] = r
    return list(rows.values()), allrows


def f(x):
    return float(x) if x not in ("", None, "None") else 0.0


def pooled(rows):
    n = sum(f(r["n_ref_words"]) for r in rows if r["n_ref_words"] not in ("", "0"))
    s = sum(f(r["S"]) for r in rows if r["n_ref_words"] not in ("", "0"))
    d = sum(f(r["D"]) for r in rows if r["n_ref_words"] not in ("", "0"))
    i = sum(f(r["I"]) for r in rows if r["n_ref_words"] not in ("", "0"))
    nc = sum(f(r["n_ref_chars"]) for r in rows if r["n_ref_chars"] not in ("", "0"))
    # CER cần số lỗi ký tự: suy ra từ CER×N_chars từng mẫu (CER lưu 6 chữ số ⇒ làm tròn lại về số nguyên)
    ce = sum(round(f(r["CER"]) * f(r["n_ref_chars"])) for r in rows if r["n_ref_chars"] not in ("", "0"))
    audio = sum(f(r["audio_s"]) for r in rows)
    proc = sum(f(r["proc_s"]) for r in rows)
    return dict(n=len(rows), words=int(n), S=int(s), D=int(d), I=int(i),
                WER=(s + d + i) / n if n else None, chars=int(nc), CER=ce / nc if nc else None,
                audio_s=audio, proc_s=proc, rtf=proc / audio if audio else None)


def group(rows, key):
    g = defaultdict(list)
    for r in rows:
        g[key(r)].append(r)
    return g


def pct(x, nd=2):
    return "—" if x is None else f"{100 * x:.{nd}f}".replace(".", ",")


if __name__ == "__main__":
    rows, _ = load()
    pref = sys.argv[1] if len(sys.argv) > 1 else ""
    sel = [r for r in rows if r["run_id"].startswith(pref)]
    for k, v in sorted(group(sel, lambda r: ("_".join(r["run_id"].split("_")[:2]), r["dataset"], r["split"])).items()):
        p = pooled(v)
        print(k, p["n"], p["words"], "WER", pct(p["WER"]), "CER", pct(p["CER"]), "S/D/I", p["S"], p["D"], p["I"],
              "RTF", None if p["rtf"] is None else round(p["rtf"], 4))
