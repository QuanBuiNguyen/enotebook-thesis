#!/usr/bin/env python3
"""PILOT BA CHẾ ĐỘ cho ca "không lời / lời nhỏ trên nhạc" — đo lại cho ĐÚNG phép đo.

Sửa hai lỗi phép đo của pilot trước (2026-10-04):
  (1) `get_speech_probability` cũ dừng sớm khi vượt threshold và reset mỗi cửa sổ ⇒ không phải cực đại thật.
      Nay dùng `speech_prob_series` (chuỗi liên tục từng khung) và báo max/p90/p50.
  (2) Pilot trước dò VAD trên audio CHƯA chuẩn hoá, còn đường tệp chuẩn hoá ĐỈNH trước VAD ⇒ nay đo cả hai
      và lấy bản chuẩn hoá làm số chính (đúng đầu vào của sản phẩm).

Ba chế độ (cùng audio, cùng cấu hình):
  M1 use_vad=true                    — baseline: cắt theo vùng VAD
  M2 use_vad=false                   — tắt cắt VAD (cổng bổ sung vẫn bật)
  M3 use_vad=false + cổng TẮT (env)   — giải mã toàn tệp: đo ASR cứu được bao nhiêu lời, bịa thêm bao nhiêu

Chạy: docker run --rm --network host --env-file .env -v <repo>:/repo:ro -v <fleurs>:/f:ro \
        -v cohere_streaming_web_backend-data:/data -v <out>:/app/out \
        -e CHE_DO=1,2 -e ENOTEBOOK_RT_TRACE=1 -e ENOTEBOOK_RT_TRACE_DIR=/app/out/trace \
        --entrypoint python3 cohere-asr:v2.0.0 -u /repo/scripts/pilot_ba_che_do.py
"""
import json
import os
import re
import sqlite3
import sys
import urllib.request
from pathlib import Path

import numpy as np
import soundfile as sf

sys.path.insert(0, "/repo")
from tests.test_metrics import calculate_wer, normalize_text  # noqa: E402

SR = 16000
DB = os.environ.get("ENOTEBOOK_DB", "/data/enotebook.db")
ASR = os.environ.get("ASR_URL", "http://127.0.0.1:2001/transcribe_file")
CONFIG_ID = int(os.environ.get("CONFIG_ID", "10"))
CHE_DO = [int(x) for x in os.environ.get("CHE_DO", "1,2").split(",")]
W = Path(os.environ.get("FLEURS_DIR", "/f"))
OUT = Path(os.environ.get("OUT_DIR", "/app/out"))
D = OUT / "pilot3"
MAU = [int(x) for x in os.environ.get("MAU", "1,5,9").split(",")]
AMPLIFY = float(os.environ.get("AMPLIFY", "0.9"))  # chuẩn hoá đỉnh như đường tệp


def doc_wav(p):
    y, _ = sf.read(str(p), dtype="float32", always_2d=False)
    return (y.mean(axis=1) if y.ndim > 1 else y).astype("float32")


def nhac(giay, seed=11):
    rng = np.random.default_rng(seed)
    n = int(giay * SR)
    t = np.arange(n) / SR
    hop = [262, 330, 392, 349, 294, 330, 262, 220]
    y = np.zeros(n)
    for k, f0 in enumerate(hop):
        bd, kt = int(k * n / len(hop)), int((k + 1) * n / len(hop))
        tt = t[bd:kt]
        bao = np.minimum(1.0, np.minimum(tt - tt[0], tt[-1] - tt) * 4.0)
        for h, a in ((1, 1.0), (2, 0.45), (3, 0.22), (5, 0.1)):
            y[bd:kt] += a * np.sin(2 * np.pi * f0 * h * tt) * bao
    y += 0.02 * rng.standard_normal(n)
    return (y / (np.max(np.abs(y)) + 1e-9) * 0.3).astype("float32")


def quat(giay, seed=7):
    rng = np.random.default_rng(seed)
    n = int(giay * SR)
    X = np.fft.rfft(rng.standard_normal(n))
    fr = np.fft.rfftfreq(n, 1 / SR)
    X = X / np.maximum(fr, 1.0) ** 0.7
    X[fr > 1200] *= np.exp(-(fr[fr > 1200] - 1200) / 800)
    y = np.fft.irfft(X, n)
    y = y / (np.max(np.abs(y)) + 1e-9)
    return (y * 0.35).astype("float32")


def chuan_hoa(y):
    """Chuẩn hoá đỉnh giống đường tệp (đường tệp chia cho đỉnh rồi nhân hệ số khuếch đại)."""
    d = float(np.max(np.abs(y)))
    return (y / d * AMPLIFY).astype("float32") if d > 0 else y


def truong(use_vad):
    c = sqlite3.connect(DB)
    c.row_factory = sqlite3.Row
    r = c.execute("select * from user_asr_configs where id=?", (CONFIG_ID,)).fetchone()
    c.close()
    c = dict(r or {})
    return [("language", str(c.get("language") or "vi")), ("phrase_list", ""),
            ("use_diarization", "false"), ("use_vad", "true" if use_vad else "false"),
            ("use_dedup", str(bool(c.get("use_dedup", True))).lower()),
            ("use_enhancement", "false"), ("use_postprocess", "false"),
            ("vad_threshold", f"{float(c.get('vad_threshold') or 0.38):.2f}"),
            ("chunk_size", f"{float(c.get('chunk_size') or 3.0):.1f}"),
            ("min_chunk_size", f"{float(c.get('min_chunk_size') or 3.0):.1f}"),
            ("silence_threshold", f"{float(c.get('silence_threshold') or 0.6):.1f}"),
            ("punctuation", "true")]


def goi(ds, use_vad):
    b = "----p3" + os.urandom(6).hex()
    out = b""
    for p in ds:
        out += (f"--{b}\r\nContent-Disposition: form-data; name=\"files\"; filename=\"{p.name}\"\r\n"
                "Content-Type: audio/wav\r\n\r\n").encode() + p.read_bytes() + b"\r\n"
    for k, v in truong(use_vad):
        out += f"--{b}\r\nContent-Disposition: form-data; name=\"{k}\"\r\n\r\n{v}\r\n".encode()
    out += f"--{b}--\r\n".encode()
    req = urllib.request.Request(ASR, data=out, method="POST",
                                 headers={"Content-Type": "multipart/form-data; boundary=" + b})
    with urllib.request.urlopen(req, timeout=3600) as r:
        j = json.loads(r.read().decode())
    return {Path(x.get("filename", "")).stem: (x.get("transcript") or "").strip()
            for x in j.get("results", [])}


def sdi(ref, hyp):
    if not ref:
        return 0, 0, len(hyp), 0
    n, m = len(ref), len(hyp)
    d = [[0] * (m + 1) for _ in range(n + 1)]
    for i in range(n + 1):
        d[i][0] = i
    for j in range(m + 1):
        d[0][j] = j
    for i in range(1, n + 1):
        for j in range(1, m + 1):
            d[i][j] = min(d[i - 1][j] + 1, d[i][j - 1] + 1,
                          d[i - 1][j - 1] + (ref[i - 1] != hyp[j - 1]))
    i, j, S, D, I = n, m, 0, 0, 0
    while i > 0 or j > 0:
        if i > 0 and j > 0 and ref[i - 1] == hyp[j - 1] and d[i][j] == d[i - 1][j - 1]:
            i, j = i - 1, j - 1
        elif i > 0 and j > 0 and d[i][j] == d[i - 1][j - 1] + 1:
            S += 1
            i, j = i - 1, j - 1
        elif i > 0 and d[i][j] == d[i - 1][j] + 1:
            D += 1
            i -= 1
        else:
            I += 1
            j -= 1
    return S, D, I, n


def main():
    D.mkdir(parents=True, exist_ok=True)
    cond, refs, giay = {}, {}, {}

    def them(ten, y, ref=None):
        sf.write(str(D / f"{ten}.wav"), y, SR, subtype="PCM_16")
        cond[ten] = y
        giay[ten] = len(y) / SR
        if ref is not None:
            refs[ten] = ref

    for m in MAU:
        loi = doc_wav(W / "wav" / f"{m}.wav")
        rf = (W / "ref" / f"{m}.txt").read_text(encoding="utf-8").strip()
        nh = nhac(len(loi) / SR)
        them(f"m{m}_sach", loi, rf)
        them(f"m{m}_nho20", loi * (10 ** (-20 / 20.0)), rf)
        for db in (0, -10, -20):
            them(f"m{m}_nhac_{abs(db)}dB", ((loi * (10 ** (db / 20.0))) + 0.5 * nh) / 1.5, rf)
    them("nhac", nhac(60))
    them("quat", quat(60))
    them("im_lang", np.zeros(60 * SR, dtype="float32"))

    # ── xác suất VAD: chuỗi liên tục, đo trên audio THÔ và audio CHUẨN HOÁ (đầu vào thật của đường tệp) ──
    from cohere_asr.vad_utils import SileroVAD
    v = SileroVAD(threshold=0.38)
    print("=== XÁC SUẤT VAD (chuỗi liên tục từng khung; đo trên audio đã CHUẨN HOÁ ĐỈNH như đường tệp) ===")
    print(f"{'điều kiện':<18}{'p_max':>7}{'p99':>7}{'p90':>7}{'p50':>7}{'span@.38':>9}{'span@.30':>9}"
          f"{'p_max_thô':>11}")
    vad_kq = {}
    for ten, y in cond.items():
        yc = chuan_hoa(y)
        s = v.speech_prob_series(yc)
        st = v.speech_prob_series(y)
        p = dict(pmax=float(np.max(s)) if len(s) else 0.0,
                 p99=float(np.percentile(s, 99)) if len(s) else 0.0,
                 p90=float(np.percentile(s, 90)) if len(s) else 0.0,
                 p50=float(np.percentile(s, 50)) if len(s) else 0.0,
                 span38=len(SileroVAD(threshold=0.38).detect(yc)),
                 span30=len(SileroVAD(threshold=0.30).detect(yc)),
                 pmax_tho=float(np.max(st)) if len(st) else 0.0)
        vad_kq[ten] = {k: round(x, 4) for k, x in p.items()}
        print(f"{ten:<18}{p['pmax']:>7.3f}{p['p99']:>7.3f}{p['p90']:>7.3f}{p['p50']:>7.3f}"
              f"{p['span38']:>9}{p['span30']:>9}{p['pmax_tho']:>11.3f}")

    # ── ba chế độ ──
    ds = sorted(D.glob("*.wav"))
    ket = {"vad": vad_kq}
    if 1 in CHE_DO:
        h = goi(ds, use_vad=True)
        ket["M1"] = h
        print("\n=== M1: use_vad=true (baseline) ===")
        _in(cond, refs, giay, h)
    if 2 in CHE_DO:
        h = goi(ds, use_vad=False)
        ket["M2"] = h
        print("\n=== M2: use_vad=false, cổng BẬT ===")
        _in(cond, refs, giay, h)
    if 3 in CHE_DO:
        h = goi(ds, use_vad=False)
        ket["M3"] = h
        print("\n=== M3: use_vad=false, cổng TẮT (giải mã toàn tệp) ===")
        _in(cond, refs, giay, h)

    (OUT / "pilot3_ket_qua.json").write_text(json.dumps(ket, ensure_ascii=False, indent=1),
                                             encoding="utf-8")
    print("\nXONG-PILOT-3-CHE-DO")


def _in(cond, refs, giay, hyp):
    print(f"{'điều kiện':<18}{'số từ':>7}{'WER':>9}{'S/D/I':>14}{'từ/giây':>9}  đầu biên bản")
    for ten in cond:
        t = hyp.get(ten, "")
        h = normalize_text(t).split()
        w = f"{calculate_wer(normalize_text(refs[ten]), normalize_text(t)).get('wer', 0.0):>8.2f}%" \
            if ten in refs else "        "
        S, D, I, n = sdi(normalize_text(refs.get(ten, "")).split(), h)
        sdi_s = f"{S}/{D}/{I}" if ten in refs else ""
        print(f"{ten:<18}{len(h):>7}{w:>9}{sdi_s:>14}{len(h)/max(0.1, giay[ten]):>9.2f}  {t[:44]}")


if __name__ == "__main__":
    main()
