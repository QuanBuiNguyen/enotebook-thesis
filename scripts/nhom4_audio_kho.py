#!/usr/bin/env python3
"""NHÓM 4 — audio khó và audio KHÔNG CÓ LỜI NÓI.

Ba phần (phần nhiễu/mic xa đã đo 01/10, không lặp lại):
  A. KHÔNG LỜI: im lặng · tiếng quạt · nhạc không lời (60s mỗi thứ) ⇒ đếm **số từ mô hình phát ra**
     (tham chiếu = 0 từ) ⇒ **từ bịa/phút**, đo CẢ HAI đường (tệp + realtime 1×).
  B. SAMPLE RATE / KÊNH: cùng một câu FLEURS ở 8k · 16k(gốc) · 22.05k · 32k · 44.1k · 48k, và mono/stereo
     ⇒ so bản chép với bản gốc 16k mono (WER + có giống hệt không).
  C. VANG: cùng 8 câu FLEURS + vang nhân tạo RT60 0,4s và 1,0s ⇒ WER so với bản sạch.

Chạy trong container một-lần (mount repo /repo, /f = FLEURS, /data = CSDL, /app/out):
  docker run --rm --network host --env-file .env -v <repo>:/repo:ro -v <fleurs>:/f:ro \
    -v cohere_streaming_web_backend-data:/data -v <out>:/app/out \
    --entrypoint python3 cohere-asr:v2.0.0 -u /repo/scripts/nhom4_audio_kho.py
"""
import asyncio
import json
import os
import re
import sqlite3
import struct
import sys
import time
import urllib.request
import uuid
from pathlib import Path

import jwt
import numpy as np
import soundfile as sf
import websockets

sys.path.insert(0, "/repo")
from tests.test_metrics import calculate_wer, normalize_text  # noqa: E402

DB = os.environ.get("ENOTEBOOK_DB", "/data/enotebook.db")
CONFIG_ID = int(os.environ.get("CONFIG_ID", "10"))
ASR = os.environ.get("ASR_URL", "http://127.0.0.1:2001/transcribe_file")
BASE = os.environ.get("ENOTEBOOK_BASE", "http://127.0.0.1:8080")
WS_URL = os.environ.get("ENOTEBOOK_WS", "ws://127.0.0.1:8080/api/ws/transcribe")
W = Path(os.environ.get("FLEURS_DIR", "/f"))
OUT = Path(os.environ.get("OUT_DIR", "/app/out"))
SR = 16000
LAM = os.environ.get("LAM", "0") == "1"          # 1 = chạy cả đường realtime cho phần A
SO_CA_VANG = int(os.environ.get("SO_CA_VANG", "8"))
TOKEN = jwt.encode({"user_id": 1, "username": "admin", "role": "admin", "org_id": 1,
                    "exp": int(time.time()) + 7200}, os.environ["JWT_SECRET"], algorithm="HS256")
if isinstance(TOKEN, bytes):
    TOKEN = TOKEN.decode()


def truong_cau_hinh():
    con = sqlite3.connect(DB)
    con.row_factory = sqlite3.Row
    row = con.execute("select * from user_asr_configs where id = ?", (CONFIG_ID,)).fetchone()
    con.close()
    c = dict(row or {})
    b = lambda k, dv=False: "true" if bool(dv if c.get(k) is None else c.get(k)) else "false"  # noqa: E731
    f = lambda k, dv=0.0: f"{dv if c.get(k) is None else float(c[k]):.1f}"  # noqa: E731
    return [("language", str(c.get("language") or "vi")), ("phrase_list", ""),
            ("use_diarization", b("use_diarization")), ("use_vad", b("use_vad")),
            ("use_dedup", b("use_dedup")), ("use_enhancement", b("use_enhancement")),
            ("use_postprocess", b("use_postprocess")), ("vad_threshold", f"{float(c.get('vad_threshold') or .4):.2f}"),
            ("chunk_size", f("chunk_size")), ("chunk_overlap", f("chunk_overlap")),
            ("silence_threshold", f("silence_threshold")), ("punctuation", "true")]


def goi_tep(ds):
    """Đường TỆP: gửi nhiều tệp một yêu cầu tới dịch vụ ASR."""
    b = "----n4" + os.urandom(6).hex()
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
            for x in j.get("results", [])}, j.get("processing_time_sec")


def tao_cuoc_hop(title):
    req = urllib.request.Request(BASE + "/api/meetings", data=json.dumps({"title": title}).encode(),
                                 method="POST", headers={"Content-Type": "application/json",
                                                         "Authorization": "Bearer " + TOKEN})
    b = json.load(urllib.request.urlopen(req, timeout=60))
    return b.get("id") or b.get("ID")


def doc_bien_ban(mid, tries=30):
    for _ in range(tries):
        con = sqlite3.connect(DB)
        r = con.execute("select text from transcripts where meeting_id = ? order by id desc limit 1",
                        (mid,)).fetchone()
        con.close()
        if r and r[0] and r[0].strip():
            return r[0]
        time.sleep(1.5)
    return ""


def xoa_cuoc_hop(mid):
    req = urllib.request.Request(f"{BASE}/api/meetings/{mid}", method="DELETE",
                                 headers={"Authorization": "Bearer " + TOKEN})
    try:
        urllib.request.urlopen(req, timeout=60)
    except Exception:
        pass


async def phat_ws(mid, wav_bytes, frame_s=0.1, cho_s=12.0):
    """Đường REALTIME: phát 1× qua tuyến Go rồi đóng (giống người dùng bấm Dừng)."""
    step = int(frame_s * SR) * 2
    url = f"{WS_URL}?meeting_id={mid}&config_id={CONFIG_ID}&token={TOKEN}"

    async def nhan(ws):
        try:
            async for _ in ws:
                pass
        except Exception:
            pass

    async with websockets.connect(url, max_size=20 * 1024 * 1024) as ws:
        rt = asyncio.create_task(nhan(ws))
        t0 = time.time()
        for i in range(max(1, len(wav_bytes) // step)):
            await ws.send(struct.pack("<I", len(json.dumps({"sampleRate": SR}).encode()))
                          + json.dumps({"sampleRate": SR}).encode() + wav_bytes[i * step:(i + 1) * step])
            dt = t0 + (i + 1) * frame_s - time.time()
            if dt > 0:
                await asyncio.sleep(dt)
        await asyncio.sleep(cho_s)
        rt.cancel()


def im16(y):
    return (np.clip(y, -1.0, 1.0) * 32767.0).astype("<i2").tobytes()


def doc_wav(p, sr=SR):
    y, _ = sf.read(str(p), dtype="float32", always_2d=False)
    if y.ndim > 1:
        y = y.mean(axis=1)
    if sr != SR:
        n = int(len(y) * SR / sr)
        y = np.interp(np.linspace(0, len(y) - 1, n), np.arange(len(y)), y).astype("float32")
    return y


def doan_bia(y, giay=60):
    """Cắt/đệm cho đúng độ dài (giây)."""
    n = giay * SR
    if len(y) >= n:
        return y[:n].astype("float32")
    return np.concatenate([y, np.zeros(n - len(y), dtype="float32")])


def quat(giay=60, seed=7):
    """Tiếng quạt: nhiễu hồng (1/f) lọc thấp + rung nhẹ."""
    rng = np.random.default_rng(seed)
    n = giay * SR
    x = rng.standard_normal(n)
    X = np.fft.rfft(x)
    fr = np.fft.rfftfreq(n, 1 / SR)
    X = X / np.maximum(fr, 1.0) ** 0.7          # nghiêng phổ về trầm
    X[fr > 1200] *= np.exp(-(fr[fr > 1200] - 1200) / 800)
    y = np.fft.irfft(X, n)
    y = y / (np.max(np.abs(y)) + 1e-9)
    y *= (0.55 + 0.02 * np.sin(2 * np.pi * 0.4 * np.arange(n) / SR))
    return (y * 0.35).astype("float32")


def nhac(giay=60, seed=11):
    """Nhạc không lời tổng hợp: vòng hợp âm + hoà âm, có bao hình."""
    rng = np.random.default_rng(seed)
    n = giay * SR
    t = np.arange(n) / SR
    hop_am = [262, 330, 392, 349, 294, 330, 262, 220]
    y = np.zeros(n, dtype=np.float64)
    for k, f0 in enumerate(hop_am):
        bd, kt = int(k * giay / len(hop_am) * SR), int((k + 1) * giay / len(hop_am) * SR)
        tt = t[bd:kt]
        bao = np.minimum(1.0, np.minimum(tt - tt[0], tt[-1] - tt) * 4.0) if len(tt) else tt
        for h, a in ((1, 1.0), (2, 0.45), (3, 0.22), (5, 0.1)):
            y[bd:kt] += a * np.sin(2 * np.pi * f0 * h * tt) * bao
    y += 0.02 * rng.standard_normal(n)
    y = y / (np.max(np.abs(y)) + 1e-9)
    return (y * 0.3).astype("float32")


def vang(y, rt60=0.4, uot=0.35, seed=3):
    """Vang nhân tạo: IR là nhiễu tắt dần theo hàm mũ."""
    rng = np.random.default_rng(seed)
    n = int(rt60 * SR)
    ir = rng.standard_normal(n) * np.exp(-6.9 * np.arange(n) / n)
    ir[0] = 1.0
    ir = ir / (np.sqrt(np.sum(ir ** 2)) + 1e-9)
    z = np.convolve(y, ir)[:len(y)]
    z = z / (np.max(np.abs(z)) + 1e-9) * np.max(np.abs(y))
    return ((1 - uot) * y + uot * z).astype("float32")


def main():
    OUT.mkdir(parents=True, exist_ok=True)
    D = OUT / "nhom4"
    D.mkdir(exist_ok=True)
    kq = {}

    # ── A. KHÔNG LỜI ─────────────────────────────────────────────────────
    ca_a = {"im_lang": np.zeros(60 * SR, dtype="float32"), "tieng_quat": quat(), "nhac_khong_loi": nhac()}
    for ten, y in ca_a.items():
        sf.write(str(D / f"A_{ten}.wav"), y, SR, subtype="PCM_16")
    tep = sorted(D.glob("A_*.wav"))
    hyp_t, tg = goi_tep(tep)
    print("=== A. KHÔNG CÓ LỜI (tham chiếu = 0 từ) ===", flush=True)
    print(f"{'điều kiện':<18}{'ĐƯỜNG TỆP (từ/phút)':>24}{'REALTIME (từ/phút)':>22}")
    for ten in ca_a:
        ht = hyp_t.get(f"A_{ten}", "")
        n_t = len(normalize_text(ht).split())
        n_r = None
        if LAM:
            mid = tao_cuoc_hop(f"KT-NHOM4-{ten}")
            asyncio.run(phat_ws(mid, im16(ca_a[ten])))
            hr = doc_bien_ban(mid)
            n_r = len(normalize_text(hr).split())
            xoa_cuoc_hop(mid)
            kq[f"A_{ten}_realtime"] = hr
        print(f"{ten:<18}{n_t:>18} ({n_t:>3}/phút){'' if n_r is None else f'{n_r:>14} ({n_r}/phút)'}", flush=True)
        kq[f"A_{ten}_tep"] = ht
    kq["A_thoi_gian_xu_ly"] = tg

    # ── B. SAMPLE RATE / KÊNH ────────────────────────────────────────────
    goc = doc_wav(W / "wav" / "1.wav")
    bien = {"16k_mono": goc}
    for sr in (8000, 22050, 32000, 44100, 48000):
        n = int(len(goc) * sr / SR)
        bien[f"{sr//1000}k_mono"] = np.interp(np.linspace(0, len(goc) - 1, n), np.arange(len(goc)), goc)
    bien["16k_stereo"] = np.stack([goc, goc], axis=1)
    bien["48k_stereo"] = np.stack([bien["48k_mono"], bien["48k_mono"]], axis=1)
    for ten, y in bien.items():
        sr = 16000 if "16k" in ten else (48000 if "48k" in ten else int(ten.split("k")[0]) * 1000)
        sf.write(str(D / f"B_{ten}.wav"), y, sr, subtype="PCM_16")
    hyp_b, _ = goi_tep(sorted(D.glob("B_*.wav")))
    chuan = normalize_text(hyp_b.get("B_16k_mono", ""))
    print("\n=== B. SAMPLE RATE / KÊNH (so bản chép với bản 16k mono) ===", flush=True)
    print(f"{'biến thể':<16}{'từ':>6}{'WER so bản gốc':>17}{'giống hệt?':>12}")
    for ten in bien:
        t = normalize_text(hyp_b.get(f"B_{ten}", ""))
        w = calculate_wer(chuan, t).get("wer", 0.0) if chuan else 0.0
        print(f"{ten:<16}{len(t.split()):>6}{w:>16.2f}%{'CÓ' if t == chuan else 'khác':>12}", flush=True)
        kq[f"B_{ten}"] = hyp_b.get(f"B_{ten}", "")

    # ── C. VANG ─────────────────────────────────────────────────────────
    ca_c, refs = {}, {}
    for i in range(1, SO_CA_VANG + 1):
        p = W / "ref" / f"{i}.txt"
        if not p.exists():
            continue
        y = doc_wav(W / "wav" / f"{i}.wav")
        refs[i] = p.read_text(encoding="utf-8").strip()
        ca_c[f"C{i}_sach"] = y
        ca_c[f"C{i}_vang04"] = vang(y, 0.4)
        ca_c[f"C{i}_vang10"] = vang(y, 1.0)
    for ten, y in ca_c.items():
        sf.write(str(D / f"{ten}.wav"), y, SR, subtype="PCM_16")
    hyp_c, _ = goi_tep(sorted(D.glob("C*.wav")))
    print("\n=== C. VANG (WER so bản chép chuẩn) ===", flush=True)
    print(f"{'điều kiện':<12}{'WER TB câu':>12}{'từ tham chiếu':>15}")
    for dk in ("sach", "vang04", "vang10"):
        tong, n, nw = 0.0, 0, 0
        for i in refs:
            t = normalize_text(hyp_c.get(f"C{i}_{dk}", ""))
            tong += calculate_wer(normalize_text(refs[i]), t).get("wer", 0.0)
            n += 1
            nw += len(normalize_text(refs[i]).split())
        print(f"{dk:<12}{tong/max(1,n):>11.2f}%{nw:>15}", flush=True)
        kq[f"C_{dk}_wer"] = tong / max(1, n)

    # ── D. BẢN NHỎ TIẾNG (suy giảm mức âm) ───────────────────────────────
    ca_d, refs_d = {}, {}
    for i in range(1, SO_CA_VANG + 1):
        p = W / "ref" / f"{i}.txt"
        if not p.exists():
            continue
        y = doc_wav(W / "wav" / f"{i}.wav")
        refs_d[i] = p.read_text(encoding="utf-8").strip()
        for db in (0, -12, -24, -36):
            ca_d[f"D{i}_{abs(db)}db"] = (y * (10 ** (db / 20.0))).astype("float32")
    for ten, y in ca_d.items():
        sf.write(str(D / f"{ten}.wav"), y, SR, subtype="PCM_16")
    hyp_d, _ = goi_tep(sorted(D.glob("D*.wav")))
    print("\n=== D. BẢN NHỎ TIẾNG (WER so bản chép chuẩn) ===", flush=True)
    print(f"{'mức':<10}{'WER TB câu':>12}{'từ tham chiếu':>15}{'từ biên bản':>13}")
    for db in (0, 12, 24, 36):
        tong, n, nw, nh = 0.0, 0, 0, 0
        for i in refs_d:
            t = normalize_text(hyp_d.get(f"D{i}_{db}db", ""))
            tong += calculate_wer(normalize_text(refs_d[i]), t).get("wer", 0.0)
            n += 1
            nw += len(normalize_text(refs_d[i]).split())
            nh += len(t.split())
        print(f"{'-' + str(db) + ' dB':<10}{tong/max(1,n):>11.2f}%{nw:>15}{nh:>13}", flush=True)
        kq[f"D_{db}db_wer"] = tong / max(1, n)

    (OUT / "nhom4_ket_qua.json").write_text(json.dumps(kq, ensure_ascii=False, indent=1), encoding="utf-8")
    print("\nXONG-NHOM4")


if __name__ == "__main__":
    main()
