#!/usr/bin/env python3
"""NHÓM 4 (phần cuối) — PILOT NHẠC KHÔNG LỜI.

Câu hỏi phải trả lời (docs/ke-hoach-sua-asr-2026-10-04.md):
  1. VAD có NHẬN NHẦM nhạc là tiếng nói không? (lưu span + xác suất cao nhất)
  2. Đường tệp còn sinh chữ bịa trên nhạc không? (số từ, và WER trên điều kiện CÓ lời)
  3. **Chốt chống mất nội dung**: cổng không-lời có ĐÁNH RƠI lời nói thật khi lời NHỎ / khi có nhạc nền không?

Điều kiện dựng từ audio THẬT (FLEURS mẫu 1) + nhạc tổng hợp; tham chiếu FLEURS giữ nguyên nên chấm được WER.

Chạy trong container một-lần (mount repo /repo, FLEURS /f, CSDL /data, ra /app/out).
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
W = Path(os.environ.get("FLEURS_DIR", "/f"))
OUT = Path(os.environ.get("OUT_DIR", "/app/out"))
D = OUT / "nhom4_nhac"


def nhac(giay, seed=11):
    """Nhạc không lời tổng hợp: vòng hợp âm + hoà âm có bao hình."""
    rng = np.random.default_rng(seed)
    n = int(giay * SR)
    t = np.arange(n) / SR
    hop_am = [262, 330, 392, 349, 294, 330, 262, 220]
    y = np.zeros(n)
    for k, f0 in enumerate(hop_am):
        bd, kt = int(k * n / len(hop_am)), int((k + 1) * n / len(hop_am))
        tt = t[bd:kt]
        bao = np.minimum(1.0, np.minimum(tt - tt[0], tt[-1] - tt) * 4.0)
        for h, a in ((1, 1.0), (2, 0.45), (3, 0.22), (5, 0.1)):
            y[bd:kt] += a * np.sin(2 * np.pi * f0 * h * tt) * bao
    y += 0.02 * rng.standard_normal(n)
    return (y / (np.max(np.abs(y)) + 1e-9) * 0.3).astype("float32")


def doc_wav(p):
    y, _ = sf.read(str(p), dtype="float32", always_2d=False)
    if y.ndim > 1:
        y = y.mean(axis=1)
    return y.astype("float32")


def truong_cau_hinh():
    c = sqlite3.connect(DB)
    c.row_factory = sqlite3.Row
    r = c.execute("select * from user_asr_configs where id=?", (CONFIG_ID,)).fetchone()
    c.close()
    c = dict(r or {})
    return [("language", str(c.get("language") or "vi")), ("phrase_list", ""),
            ("use_diarization", "false"), ("use_vad", "true"),
            ("use_dedup", str(bool(c.get("use_dedup", True))).lower()),
            ("use_enhancement", str(bool(c.get("use_enhancement", False))).lower()),
            ("use_postprocess", "false"),
            ("vad_threshold", f"{float(c.get('vad_threshold') or 0.38):.2f}"),
            ("chunk_size", f"{float(c.get('chunk_size') or 3.0):.1f}"),
            ("min_chunk_size", f"{float(c.get('min_chunk_size') or 3.5):.1f}"),
            ("silence_threshold", f"{float(c.get('silence_threshold') or 0.6):.1f}"),
            ("punctuation", "true")]


def goi_tep(ds):
    b = "----n4m" + os.urandom(6).hex()
    out = b""
    for p in ds:
        out += (f"--{b}\r\nContent-Disposition: form-data; name=\"files\"; filename=\"{p.name}\"\r\n"
                "Content-Type: audio/wav\r\n\r\n").encode() + p.read_bytes() + b"\r\n"
    for k, v in truong_cau_hinh():
        out += f"--{b}\r\nContent-Disposition: form-data; name=\"{k}\"\r\n\r\n{v}\r\n".encode()
    out += f"--{b}--\r\n".encode()
    req = urllib.request.Request(ASR, data=out, method="POST",
                                 headers={"Content-Type": "multipart/form-data; boundary=" + b})
    with urllib.request.urlopen(req, timeout=1800) as r:
        j = json.loads(r.read().decode())
    return {Path(x.get("filename", "")).stem: (x.get("transcript") or "").strip()
            for x in j.get("results", [])}


def main():
    D.mkdir(parents=True, exist_ok=True)
    loi = doc_wav(W / "wav" / "1.wav")            # lời nói thật (11,3s)
    nh = nhac(len(loi) / SR)
    cond = {
        "im_lang": np.zeros(len(loi), dtype="float32"),
        "nhac": nh,
        "loi_+_nhac": (loi + 0.5 * nh) / 1.5,      # lời nói trên nhạc nền
        "loi_nho_-30dB": loi * (10 ** (-30 / 20.0)),
        "loi_nho_+_nhac": ((loi * (10 ** (-20 / 20.0))) + 0.5 * nh) / 1.5,
        "loi_sach": loi,
    }
    for ten, y in cond.items():
        sf.write(str(D / f"{ten}.wav"), y, SR, subtype="PCM_16")

    # ── 1. VAD báo gì trên từng điều kiện ──
    from cohere_asr.vad_utils import SileroVAD
    v = SileroVAD(threshold=0.38)
    print("=== 1. VAD (threshold 0.38) ===")
    print(f"{'điều kiện':<18}{'số span':>8}{'giây có lời':>12}{'p_max':>8}")
    vad_kq = {}
    for ten, y in cond.items():
        sp = v.detect(y)
        giay = sum((s["end"] - s["start"]) for s in sp) / SR
        p = 0.0
        try:
            p = float(v.get_speech_probability(y))
        except Exception:
            pass
        vad_kq[ten] = {"span": len(sp), "giay": round(giay, 2), "pmax": round(p, 3)}
        print(f"{ten:<18}{len(sp):>8}{giay:>12.2f}{p:>8.3f}")

    # ── 2. Đường tệp: số từ + WER (tham chiếu FLEURS mẫu 1 cho các điều kiện CÓ lời) ──
    hyp = goi_tep(sorted(D.glob("*.wav")))
    ref = (W / "ref" / "1.txt").read_text(encoding="utf-8").strip()
    print("\n=== 2. ĐƯỜNG TỆP (sau bản vá chặn không-lời) ===")
    print(f"{'điều kiện':<18}{'số từ':>7}{'WER':>8}  biên bản")
    for ten in cond:
        t = hyp.get(ten, "")
        n = len(normalize_text(t).split())
        kt = ""
        if "loi_sach" in ten or "loi_+" in ten or "loi_nho" in ten:
            kt = f"{calculate_wer(normalize_text(ref), normalize_text(t)).get('wer', 0.0):>7.2f}%"
        print(f"{ten:<18}{n:>7}{kt:>8}  {t[:60]}")

    (OUT / "nhom4_nhac_ket_qua.json").write_text(
        json.dumps({"vad": vad_kq, "hyp": hyp}, ensure_ascii=False, indent=1), encoding="utf-8")
    print("\nXONG-PILOT-NHAC")


if __name__ == "__main__":
    main()
