#!/usr/bin/env python3
"""NHÓM 3 — biên phiên và kết thúc. Dựng 5 ca từ audio THẬT (bộ 30 mẫu tiếng Việt) rồi chạy CẢ HAI ĐƯỜNG
trên cùng tệp, phát 1×, để trả lời: mất câu cuối? mất ở biên? lặp đoạn? dedup có xoá câu LẶP THẬT không?
kích thước gói có ảnh hưởng? nói liên tục vượt trần khung có mất chữ?

Ca:
  1 c1_dung_ngay     — cắt audio ngay sau tiếng cuối (điểm lặng cuối), đóng kết nối NGAY, chờ 3s
  2 c2_duoi_ngan     — cùng audio đó + 0,5s im lặng ở đuôi rồi mới đóng  ⇒ so với ca 1 xem có cần đuôi không
  3 c3_lap_that      — X + 0,15s + X  (X = 10s lời nói THẬT, lặp y hệt) ⇒ dedup KHÔNG được xoá lần 2
  4 c4_lien_tuc      — 60s lời nói gần như liên tục (khoảng lặng dài co còn 0,25s), GÓI 0,5s
  5 c5_goi_nho       — cùng audio ca 1 nhưng GÓI 0,02s                        ⇒ so với ca 1 (gói 0,1s)

Đo cho mỗi ca: số từ (realtime vs đường tệp), % 5-gram của ĐƯỜNG TỆP có mặt trong biên bản realtime,
đoạn thiếu dài nhất ở vị trí nào (đầu/giữa/cuối ⇒ bắt "mất câu cuối"), và với ca 3 là SỐ LẦN lặp.
Chuẩn đối chiếu là chính đường tệp trên cùng audio (không phải bản ghi tay), nên gọi đúng tên, không thay DER.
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
import websockets

sys.path.insert(0, "/repo")
try:
    from tests.test_metrics import calculate_wer, normalize_text  # noqa: F401
except Exception:
    def normalize_text(t):
        return re.sub(r"\s+", " ", (t or "").strip().lower())

BASE = os.environ.get("ENOTEBOOK_BASE", "http://127.0.0.1:8080")
WS_URL = os.environ.get("ENOTEBOOK_WS", "ws://127.0.0.1:8080/api/ws/transcribe")
CONFIG_ID = int(os.environ.get("CONFIG_ID", "10"))
DB = os.environ.get("ENOTEBOOK_DB", "/data/enotebook.db")
WAV = Path(os.environ.get("WAV_DIR", "/app/wav30"))
OUT = Path(os.environ.get("BIEN_DIR", "/app/out/bien"))
NHAN = re.compile(r"speaker[_ ]*\d+", re.IGNORECASE)
NHAN_DAU = re.compile(r"^\s*speaker[_ ]*\d+\s*:?\s*", re.IGNORECASE | re.MULTILINE)


def tok(t):
    return normalize_text(NHAN.sub(" ", NHAN_DAU.sub("", t or ""))).split()


def frame(meta, audio):
    mj = json.dumps(meta).encode()
    return struct.pack("<I", len(mj)) + mj + audio


def tao_cuoc_hop(title):
    req = urllib.request.Request(BASE + "/api/meetings", data=json.dumps({"title": title}).encode(),
                                 method="POST", headers={"Content-Type": "application/json",
                                                         "Authorization": "Bearer " + TOKEN})
    body = json.load(urllib.request.urlopen(req, timeout=60))
    return body.get("id") or body.get("ID")


def doc_bien_ban(mid, tries=40):
    for _ in range(tries):
        con = sqlite3.connect(DB)
        row = con.execute("select text from transcripts where meeting_id = ? order by id desc limit 1",
                          (mid,)).fetchone()
        con.close()
        if row and row[0] and len(row[0].strip()) > 5:
            return row[0]
        time.sleep(1.5)
    return ""


def tai_len(mid, wav_path):
    b = "----enoteup" + uuid.uuid4().hex
    buf = b""
    buf += f"--{b}\r\nContent-Disposition: form-data; name=\"meeting_id\"\r\n\r\n{mid}\r\n".encode()
    buf += (f"--{b}\r\nContent-Disposition: form-data; name=\"file\"; filename=\"{wav_path.name}\"\r\n"
            "Content-Type: audio/wav\r\n\r\n").encode()
    buf += wav_path.read_bytes()
    buf += f"\r\n--{b}--\r\n".encode()
    req = urllib.request.Request(BASE + "/api/files/upload", data=buf, method="POST",
                                 headers={"Content-Type": "multipart/form-data; boundary=" + b,
                                          "Authorization": "Bearer " + TOKEN})
    urllib.request.urlopen(req, timeout=300)


def chay_lai_batch(mid):
    req = urllib.request.Request(BASE + f"/api/meetings/{mid}/retranscribe", data=b"", method="POST",
                                 headers={"Authorization": "Bearer " + TOKEN})
    urllib.request.urlopen(req, timeout=120)
    for _ in range(200):
        con = sqlite3.connect(DB)
        r = con.execute("select status from meetings where id = ?", (mid,)).fetchone()
        con.close()
        if r and r[0] in ("completed", "failed"):
            return r[0]
        time.sleep(2)
    return "timeout"


async def phat(mid, wav_bytes, frame_s, cho_s):
    """Phát 1× qua tuyến Go rồi đóng sau `cho_s` giây (mô phỏng người dùng bấm Dừng)."""
    step = int(frame_s * 16000) * 2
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
        total = max(1, len(wav_bytes) // step)
        for i in range(total):
            await ws.send(frame({"sampleRate": 16000}, wav_bytes[i * step:(i + 1) * step]))
            dt = t0 + (i + 1) * frame_s - time.time()
            if dt > 0:
                await asyncio.sleep(dt)
        await asyncio.sleep(max(0.0, cho_s))
        rt.cancel()


def doan_thieu(a, b, n=5):
    """Đoạn dài nhất của `a` (đường tệp) không có trong `b` (realtime) + vị trí tương đối."""
    if len(a) < n:
        return 0, "", 0.0
    gb = set(tuple(b[i:i + n]) for i in range(len(b) - n + 1))
    dai, bat_dau, vi_tri = 0, 0, 0.0
    i = 0
    while i <= len(a) - n:
        if tuple(a[i:i + n]) not in gb:
            j = i
            while j <= len(a) - n and tuple(a[j:j + n]) not in gb:
                j += 1
            if j - i > dai:
                dai, bat_dau = j - i, i
            i = j + 1
        else:
            i += 1
    if dai:
        vi_tri = 100.0 * bat_dau / max(1, len(a) - n)
    return dai + n - 1, " ".join(a[bat_dau:bat_dau + min(dai + n - 1, 12)]), vi_tri


def duoi_co(tp, rt, k):
    """k từ CUỐI của đường tệp có xuất hiện ở BẤT KỲ ĐÂU trong biên bản realtime (phép kiểm 'mất câu cuối')."""
    if len(tp) < k or len(rt) < k:
        return None
    g = set(tuple(rt[i:i + k]) for i in range(len(rt) - k + 1))
    return tuple(tp[-k:]) in g


def rt_ket_o(tp, rt):
    """Biên bản realtime kết thúc tương ứng vị trí nào (%) của biên bản đường tệp (thấp ⇒ hụt đuôi)."""
    for k in (10, 6, 3, 1):
        if len(rt) < k:
            continue
        g = tuple(rt[-k:])
        for j in range(len(tp) - k, -1, -1):
            if tuple(tp[j:j + k]) == g:
                return 100.0 * (j + k) / max(1, len(tp))
    return None


def phu(a, b, n=5):
    if len(a) < n:
        return 100.0
    g = set(tuple(b[i:i + n]) for i in range(len(b) - n + 1))
    return 100.0 * sum(1 for i in range(len(a) - n + 1) if tuple(a[i:i + n]) in g) / (len(a) - n + 1)


def lap_lai(a, n=6):
    """Số lần lặp của n-gram giữa biên bản (dấu hiệu nội dung bị lặp)."""
    if len(a) < n:
        return 0
    from collections import Counter
    g = [tuple(a[i:i + n]) for i in range(len(a) - n + 1)]
    return sum(v - 1 for v in Counter(g).values() if v > 1)


SECRET = os.environ["JWT_SECRET"]
TOKEN = jwt.encode({"user_id": 1, "username": "admin", "role": "admin", "org_id": 1,
                    "exp": int(time.time()) + 10800}, SECRET, algorithm="HS256")
if isinstance(TOKEN, bytes):
    TOKEN = TOKEN.decode()

import librosa  # noqa: E402
import numpy as np  # noqa: E402
import soundfile as sf  # noqa: E402


def nap(p):
    y, _ = librosa.load(str(p), sr=16000, mono=True)
    return y


def im16(y):
    return (np.clip(y, -1.0, 1.0) * 32767.0).astype("<i2").tobytes()


def rms_khung(y, khung=0.1):
    h = int(khung * 16000)
    n = len(y) // h
    return np.sqrt(np.mean(y[:n * h].reshape(n, h) ** 2, axis=1) + 1e-12)


def cat_ngay_sau_tieng_cuoi(y, tu_s, den_s, khung=0.1):
    r = rms_khung(y)
    i0, i1 = int(tu_s / khung), min(int(den_s / khung), len(r))
    doan = r[i0:i1]
    if len(doan) == 0:
        return int(den_s * 16000)
    nguong = 0.02 * float(np.max(r))
    idx = np.where(doan > nguong)[0]
    cuoi = i0 + (int(idx[-1]) if len(idx) else len(doan) - 1)
    return min(len(y), int((cuoi + 2) * khung * 16000))  # +0,2s


def co_khoang_lang(y, khung=0.1, ti_le=0.02, dai_nhat=0.25):
    """Co các khoảng lặng dài hơn 0,6s xuống 0,25s ⇒ lời nói gần như liên tục."""
    r = rms_khung(y)
    nguong = ti_le * float(np.max(r))
    h = int(khung * 16000)
    ra, i, im = [], 0, False
    while i < len(r):
        if r[i] < nguong:
            j = i
            while j < len(r) and r[j] < nguong:
                j += 1
            giu = int(dai_nhat / khung) if (j - i) * khung > 0.6 else (j - i)
            ra.append(np.zeros(giu * h, dtype=y.dtype))
            i = j
        else:
            ra.append(y[i * h:(i + 1) * h])
            i += 1
    if im is False and len(y) % h:
        ra.append(y[len(r) * h:].copy())
    return np.concatenate(ra)


def main():
    OUT.mkdir(parents=True, exist_ok=True)
    m3, m9 = nap(WAV / "3.wav"), nap(WAV / "9.wav")
    y3 = m3[int(10 * 16000):]
    t_cut = cat_ngay_sau_tieng_cuoi(m3, 40, 50)
    c1 = m3[int(10 * 16000):t_cut]
    c2 = np.concatenate([c1, np.zeros(int(0.5 * 16000), dtype=np.float32)])
    X = m3[int(10 * 16000):int(20 * 16000)]
    c3 = np.concatenate([X, np.zeros(int(0.15 * 16000), dtype=np.float32), X])
    c4 = co_khoang_lang(m9[int(10 * 16000):int(70 * 16000)])
    c5 = c1
    ca = [
        ("c1_dung_ngay", c1, 0.1, 3.0, "cắt ngay sau tiếng cuối, đóng kết nối ngay"),
        ("c2_duoi_ngan", c2, 0.1, 3.0, "thêm 0,5s im lặng ở đuôi"),
        ("c3_lap_that", c3, 0.1, 3.0, "10s lời nói THẬT lặp y hệt (dedup phải giữ lần 2)"),
        ("c4_lien_tuc", c4, 0.5, 3.0, "60s nói gần như liên tục, GÓI 0,5s"),
        ("c5_goi_nho", c5, 0.02, 3.0, "cùng audio ca 1, GÓI 0,02s"),
    ]
    chon = [x for x in os.environ.get("CA", "").split(",") if x.strip()]
    if chon:
        ca = [c for c in ca if c[0] in chon]
    ket, ids = [], []
    for ten, y, fr, cho, mo in ca:
        p = OUT / f"{ten}.wav"
        sf.write(str(p), y, 16000, subtype="PCM_16")
        print(f"\n▶ {ten}: {len(y)/16000:.1f}s · gói {fr}s · {mo}", flush=True)
        mid = tao_cuoc_hop(f"KT-BIEN-{ten}")
        ids.append(mid)
        asyncio.run(phat(mid, im16(y), fr, cho))
        rt = doc_bien_ban(mid)
        try:
            tai_len(mid, p)
            time.sleep(2)
            st = chay_lai_batch(mid)
            tp = doc_bien_ban(mid) if st == "completed" else ""
        except Exception as e:
            tp, st = "", f"lỗi {str(e)[:40]}"
        trt, ttp = tok(rt), tok(tp)
        (OUT / f"{ten}.rt.txt").write_text(rt or "", encoding="utf-8")
        (OUT / f"{ten}.tp.txt").write_text(tp or "", encoding="utf-8")
        dai, doan, vt = doan_thieu(ttp, trt) if ttp else (0, "", 0.0)
        cuoi3 = duoi_co(ttp, trt, 3) if ttp else None
        cuoi6 = duoi_co(ttp, trt, 6) if ttp else None
        cuoi10 = duoi_co(ttp, trt, 10) if ttp else None
        ket_o = rt_ket_o(ttp, trt) if ttp else None
        ket.append((ten, len(trt), len(ttp), phu(ttp, trt) if ttp else 0.0, dai, vt, doan,
                    lap_lai(trt), lap_lai(ttp), ttp[-8:], trt[-8:],
                    (cuoi3, cuoi6, cuoi10, ket_o)))
        print(f"   realtime {len(trt)} từ ‖ đường tệp {len(tp and ttp or [])} từ · {st}", flush=True)

    print("\n" + "=" * 100, flush=True)
    print(f"{'ca':<14}{'RT từ':>6}{'TP từ':>7}{'phủ 5-gram':>12}{'thiếu dài':>10}{'ở vị trí':>10}{'lặp RT':>8}{'lặp TP':>8}")
    for k in ket:
        print(f"{k[0]:<14}{k[1]:>6}{k[2]:>7}{k[3]:>11.1f}%{k[4]:>10}{k[5]:>9.0f}%{k[7]:>8}{k[8]:>8}")
    print("\n--- đoạn thiếu dài nhất (của ĐƯỜNG TỆP, không có trong realtime) ---", flush=True)
    for ten, nrt, ntp, p, dai, vt, doan, *_ in ket:
        if dai:
            print(f"   {ten}: {dai} từ ở {vt:.0f}% → \"{doan[:110]}\"")
    print("\n--- 8 từ CUỐI (hiển thị, không phải phép kiểm) ---", flush=True)
    for k in ket:
        print(f"   {k[0]}: tệp=[{' '.join(k[9])}]")
        print(f"   {'':<14}realtime=[{' '.join(k[10])}]")
    print("\n--- mất câu cuối? (đuôi của ĐƯỜNG TỆP có trong biên bản realtime) ---", flush=True)
    print(f"{'ca':<14}{'3 từ cuối':>11}{'6 từ cuối':>11}{'10 từ cuối':>12}{'RT kết ở':>10}")
    for k in ket:
        ten, c = k[0], k[11]
        f = lambda v: "?" if v is None else ("CÓ" if v else "KHÔNG")
        print(f"{ten:<14}{f(c[0]):>11}{f(c[1]):>11}{f(c[2]):>12}"
              f"{(f'{c[3]:.0f}%' if c[3] is not None else '?'):>10}")
    print("\n--- ca 3 (lặp thật): số lần lặp 6-gram (dedup KHÔNG được xoá lần 2) ---", flush=True)
    for ten, nrt, ntp, p, dai, vt, doan, lrt, ltp, *_ in ket:
        if ten == "c3_lap_that":
            print(f"   realtime lặp {lrt} · đường tệp lặp {ltp} (lặp thật ⇒ kỳ vọng cả hai ≥1)")
    print(f"\nCác cuộc họp thử (xoá sau khi chấm): {ids}")
    print("XONG-NHOM3")


if __name__ == "__main__":
    main()
