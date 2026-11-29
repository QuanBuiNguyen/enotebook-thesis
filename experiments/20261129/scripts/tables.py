"""Sinh bảng Markdown từ runs.csv cho summary.md. WER/CER là WER GỘP (Σlỗi/Σtừ)."""
import hashlib
import json
import random
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import agg  # noqa: E402

EXP = agg.EXP
rows, allrows = agg.load()
P = agg.pct


def sel(prefix, dataset=None, split=None):
    out = [r for r in rows if r["run_id"].startswith(prefix + "_")]
    if dataset:
        out = [r for r in out if r["dataset"] == dataset]
    if split:
        out = [r for r in out if r["split"] == split]
    return out


def line(name, v, extra=""):
    p = agg.pooled(v)
    rtf = "—" if p["rtf"] is None else f"{p['rtf']:.4f}".replace(".", ",")
    return (f"| {name} | {p['n']} | {p['words']} | {P(p['WER'])} | {P(p['CER'])} | {p['S']} | {p['D']} | {p['I']} | "
            f"{p['audio_s']:.1f} | {p['proc_s']:.1f} | {rtf} |{extra}")


HDR = "| Nhóm | Số mẫu | Số từ chuẩn | WER | CER | S | D | I | Âm thanh (s) | Xử lý (s) | RTF |\n|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|"


def boot(a, b, n=2000, seed=20261129):
    """Bootstrap ghép cặp theo mẫu: phân phối ΔWER gộp (b − a). Trả (Δ, lo95, hi95, P(Δ<0))."""
    ka = {r["sample_id"]: r for r in a}
    kb = {r["sample_id"]: r for r in b}
    ids = sorted(set(ka) & set(kb))
    ids = [i for i in ids if agg.f(ka[i]["n_ref_words"]) > 0]
    ea = [agg.f(ka[i]["S"]) + agg.f(ka[i]["D"]) + agg.f(ka[i]["I"]) for i in ids]
    eb = [agg.f(kb[i]["S"]) + agg.f(kb[i]["D"]) + agg.f(kb[i]["I"]) for i in ids]
    nw = [agg.f(ka[i]["n_ref_words"]) for i in ids]
    rng = random.Random(seed)
    m = len(ids)
    ds = []
    for _ in range(n):
        idx = [rng.randrange(m) for _ in range(m)]
        N = sum(nw[i] for i in idx)
        ds.append((sum(eb[i] for i in idx) - sum(ea[i] for i in idx)) / N)
    ds.sort()
    d0 = (sum(eb) - sum(ea)) / sum(nw)
    return d0, ds[int(0.025 * n)], ds[int(0.975 * n) - 1], sum(1 for x in ds if x < 0) / n, m


def e0():
    out = ["| run_id | Đường | WER | CER | S | D | I | proc_s | RTF | md5 văn bản (thô) | md5 sau chuẩn hóa |", "|---|---|---:|---:|---:|---:|---:|---:|---:|---|---|"]
    sys.path.insert(0, str(EXP / "scoring"))
    import vn_eval2
    for rid in ("E0_A01_id1_r1", "E0_A01_id1_r2", "E0_A01_id1_r3", "E0_A01_id1_direct"):
        r = next(x for x in rows if x["run_id"] == rid)
        t = (EXP / "hyp" / f"{rid}.txt").read_text(encoding="utf-8")
        out.append(f"| {rid} | {'gọi thẳng ASR' if 'direct' in rid else 'API sản phẩm'} | {P(float(r['WER']))} | {P(float(r['CER']))} | {r['S']} | {r['D']} | {r['I']} | {r['proc_s']} | {r['rtf']} | "
                   f"`{hashlib.md5(t.encode()).hexdigest()[:10]}` | `{hashlib.md5(vn_eval2.normalize(t).encode()).hexdigest()[:10]}` |")
    return "\n".join(out)


def boundary_ops(run_id, w=2):
    """Số thao tác sửa (S/D/I) có vị trí phía hệ thống nằm trong ±w âm tiết quanh ranh giới segment của hệ thống."""
    from rapidfuzz.distance import Levenshtein
    import exp_lib as L
    norm = L.vn_eval2.normalize
    ref = norm((EXP / "ref" / f"{run_id}.txt").read_text(encoding="utf-8")).split()
    hyp_raw = (EXP / "hyp" / f"{run_id}.txt").read_text(encoding="utf-8")
    hyp = norm(hyp_raw).split()
    bounds, k = [], 0
    for ln in hyp_raw.splitlines():
        k += len(norm(ln).split())
        bounds.append(k)
    bounds = bounds[:-1]
    c = {"S": 0, "D": 0, "I": 0}
    for op in Levenshtein.editops(ref, hyp):
        if any(abs(op.dest_pos - b) <= w for b in bounds):
            c[{"replace": "S", "delete": "D", "insert": "I"}[op.tag]] += 1
    return c, len(bounds)


def e2test(base="E1_id1", tuned="E2test_p17"):
    print("| Bộ | Số mẫu | Số từ | WER cơ sở (id1) | WER hiệu chỉnh | Δ (điểm) | S cơ sở→hiệu chỉnh | D | I | Bootstrap 95% Δ | P(Δ<0) |")
    print("|---|---:|---:|---:|---:|---:|---|---|---|---|---:|")
    for ds in ("A01", "B06", "B07", "B09", "VIVOS", "FLEURS"):
        a, b = sel(base, ds), sel(tuned, ds)
        if not a or not b:
            continue
        pa, pb = agg.pooled(a), agg.pooled(b)
        bs = "—"
        pr = "—"
        if len(a) >= 20:
            d0, lo, hi, p, m = boot(a, b)
            bs = f"[{100*lo:+.2f}; {100*hi:+.2f}]".replace(".", ",")
            pr = f"{p:.3f}".replace(".", ",")
        print(f"| {ds} | {pa['n']} | {pa['words']} | {P(pa['WER'])} | {P(pb['WER'])} | {str(round(100*(pb['WER']-pa['WER']),2)).replace('.',',')} | "
              f"{pa['S']}→{pb['S']} | {pa['D']}→{pb['D']} | {pa['I']}→{pb['I']} | {bs} | {pr} |")


if __name__ == "__main__":
    what = sys.argv[1]
    if what == "e0":
        print(e0())
    elif what == "e1":
        print(HDR)
        pre = sys.argv[2] if len(sys.argv) > 2 else "E1_id1"
        for ds in ("A01", "B06", "B07", "B09", "VIVOS", "FLEURS"):
            v = sel(pre, ds)
            if v:
                print(line(ds, v))
    elif what == "e2test":
        e2test(*sys.argv[2:4]) if len(sys.argv) > 3 else e2test()
    elif what == "bound":
        for rid in sys.argv[2:]:
            print(rid, *boundary_ops(rid))
    elif what == "e2tune":
        print("| Preset | Khử nhiễu | min_chunk (s) | vad_thr | silence (s) | " + " | ".join(
            f"WER {d}" for d in ("A01", "VIVOS", "FLEURS")) + " | **WER gộp tập hiệu chỉnh** | S | D | I |")
        print("|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|")
        pre = sys.argv[3] if len(sys.argv) > 3 else "E2"
        for p in sys.argv[2].split(","):
            v = sel(f"{pre}_p{p}", split="tune")
            if not v:
                continue
            r0 = v[0]
            per = [P(agg.pooled([x for x in v if x["dataset"] == d])["WER"]) for d in ("A01", "VIVOS", "FLEURS")]
            t = agg.pooled(v)
            print(f"| id{p} | {'bật' if r0['gating'] == 'True' else 'tắt'} | {r0['min_chunk_s']} | {r0['vad_threshold']} | {r0['silence_threshold']} | "
                  + " | ".join(per) + f" | **{P(t['WER'], 3)}** ({t['words']} từ) | {t['S']} | {t['D']} | {t['I']} |")
