"""Đo WER ĐƯỜNG REALTIME (qua tuyến Go /api/ws/transcribe) — dùng cho A/B 'Cụm từ ưu tiên'.

Vì sao cần: bộ đo cũ chỉ chấm đường tải tệp; đường realtime mới chỉ được kiểm bằng mắt
("nhận ra tên Đại tướng") chứ chưa có số. Harness này chấm cùng 30 mẫu wav+ref như bộ đo đường tệp.

Cách làm mỗi mẫu:
  1. tạo cuộc họp qua API (có tên riêng để dễ dọn),
  2. mở WS tới tuyến GO, phát WAV theo ĐÚNG thời gian thực (khung 0,1s),
  3. chờ chốt cuộc họp rồi ĐỌC BIÊN BẢN TỪ CSDL (đúng thứ người dùng thấy),
  4. chấm WER bằng thước dự án (tests/test_metrics.py) + tỉ lệ khớp TÊN RIÊNG.

LABEL=off|on. Với 'on': ghi cụm từ (sinh từ chính 30 bản tham chiếu) vào CSDL cấu hình — có
SAO LƯU + ĐỌC LẠI — và LUÔN khôi phục giá trị gốc khi kết thúc (kể cả khi lỗi).
"""
import asyncio
import io
import json
import uuid
import os
import re
import sqlite3
import struct
import sys
import time
import unicodedata
import urllib.request
from collections import Counter
from pathlib import Path

import jwt
import websockets

BASE = os.environ.get("ENOTEBOOK_BASE", "http://127.0.0.1:8080")
WS_URL = os.environ.get("ENOTEBOOK_WS", "ws://127.0.0.1:8080/api/ws/transcribe")
CONFIG_ID = int(os.environ.get("CONFIG_ID", "10"))
LABEL = os.environ.get("LABEL", "off")
DB = os.environ.get("ENOTEBOOK_DB", "/data/enotebook.db")
WAV = Path(os.environ.get("WAV_DIR", "/app/wav30"))
REFS = Path(os.environ.get("REF_DIR", "/app/refs30"))
OUT = Path(os.environ.get("OUT_DIR", "/app/out"))
FRAME = 0.1
LIMIT = int(os.environ.get("SAMPLE_LIMIT", "0")) or 30
SAMPLE_LIST = [int(x) for x in os.environ.get("SAMPLE_LIST", "").replace(" ", "").split(",") if x]
TITLE_TAG = os.environ.get("TITLE_TAG", "KT-WER-REALTIME-" + LABEL)

for candidate in ("/app", "/repo", "/mnt/repo"):
    if Path(candidate, "tests", "test_metrics.py").exists():
        sys.path.insert(0, candidate)
        print(f"   (thước đo: {candidate}/tests/test_metrics.py)", flush=True)
        break
try:
    from tests.test_metrics import calculate_wer, normalize_text  # noqa: E402
except ModuleNotFoundError:
    print("   (KHÔNG thấy tests/test_metrics.py — dùng thước rút gọn)", flush=True)

    def normalize_text(text):
        text = unicodedata.normalize("NFC", text).lower()
        text = re.sub(r"[^\w\sà-ỹ]", " ", text)
        return re.sub(r"\s+", " ", text).strip()

    def _lev(a, b):
        prev = list(range(len(b) + 1))
        for i, ca in enumerate(a, 1):
            cur = [i]
            for j, cb in enumerate(b, 1):
                cur.append(min(prev[j] + 1, cur[j - 1] + 1, prev[j - 1] + (ca != cb)))
            prev = cur
        return prev[-1]

    def calculate_wer(reference, hypothesis):
        r, h = reference.split(), hypothesis.split()
        if not r:
            return {"wer": 0.0 if not h else 100.0}
        return {"wer": round(100.0 * _lev(r, h) / len(r), 2)}


def ref_text(n):
    for cand in (REFS / f"{n}.txt", REFS / f"{n}.ref.txt", REFS / f"ref{n}.txt"):
        if cand.exists():
            return cand.read_text(encoding="utf-8", errors="replace")
    hits = sorted(REFS.glob(f"*{n}*"))
    return hits[0].read_text(encoding="utf-8", errors="replace") if hits else ""


def build_phrase_list(limit=30):
    counter = Counter()
    for n in range(1, 31):
        for m in re.finditer(r"\b([A-ZÀ-Ỹ][a-zà-ỹ]+(?:\s+[A-ZÀ-Ỹ][a-zà-ỹ]+){1,3})\b", ref_text(n)):
            phrase = m.group(1).strip()
            if len(phrase) >= 6:
                counter[phrase] += 1
    return [p for p, c in counter.most_common(limit) if c >= 2]


def name_hits(ref, hyp):
    def strip(s):
        s = unicodedata.normalize("NFD", s.lower())
        s = "".join(ch for ch in s if unicodedata.category(ch) != "Mn")
        return re.sub(r"[^a-z0-9 ]+", " ", s).replace("đ", "d")

    names = set()
    for m in re.finditer(r"\b([A-ZÀ-Ỹ][a-zà-ỹ]+(?:\s+[A-ZÀ-Ỹ][a-zà-ỹ]+){1,3})\b", ref):
        names.add(strip(m.group(1)).strip())
    if not names:
        return 0, 0
    h = strip(hyp)
    return sum(1 for nm in names if nm and nm in h), len(names)


# ─── cấu hình: sao lưu + đọc lại; khôi phục khi kết thúc ─────────────────────
def set_config_phrases(value):
    con = sqlite3.connect(DB)
    old = con.execute("select phrase_list from user_asr_configs where id = ?", (CONFIG_ID,)).fetchone()
    con.execute("update user_asr_configs set phrase_list = ? where id = ?", (value, CONFIG_ID))
    con.commit()
    now = con.execute("select phrase_list from user_asr_configs where id = ?", (CONFIG_ID,)).fetchone()
    con.close()
    assert (now[0] or "") == (value or ""), "đọc lại không khớp sau khi ghi"
    return old[0] if old else ""


def read_transcript(mid, tries=45):
    for _ in range(tries):
        con = sqlite3.connect(DB)
        row = con.execute("select text from transcripts where meeting_id = ? order by id desc limit 1",
                          (mid,)).fetchone()
        con.close()
        if row and row[0] and len(row[0].strip()) > 10:
            return row[0]
        time.sleep(1.5)
    return ""


UPGRADE = os.environ.get("UPGRADE", "0") == "1"


def upload_audio(mid, wav_path):
    """Tải bản ghi âm gốc lên cuộc họp (giống FE khi bấm dừng ghi âm)."""
    b = "----enoteup" + uuid.uuid4().hex
    buf = io.BytesIO()
    buf.write(f"--{b}\r\nContent-Disposition: form-data; name=\"meeting_id\"\r\n\r\n{mid}\r\n".encode())
    buf.write(f"--{b}\r\nContent-Disposition: form-data; name=\"file\"; filename=\"{wav_path.name}\"\r\n"
              "Content-Type: audio/wav\r\n\r\n".encode())
    buf.write(wav_path.read_bytes())
    buf.write(f"\r\n--{b}--\r\n".encode())
    req = urllib.request.Request(BASE + "/api/files/upload", data=buf.getvalue(), method="POST",
                                 headers={"Content-Type": "multipart/form-data; boundary=" + b,
                                          "Authorization": "Bearer " + token})
    with urllib.request.urlopen(req, timeout=300) as r:
        return r.status


def retranscribe(mid):
    """Kích hoạt nâng cấp chất lượng: re-ASR bản ghi gốc bằng đường tệp (batch full-context)."""
    req = urllib.request.Request(BASE + f"/api/meetings/{mid}/retranscribe", data=b"", method="POST",
                                 headers={"Authorization": "Bearer " + token})
    with urllib.request.urlopen(req, timeout=120) as r:
        return json.loads(r.read().decode())


def wait_upgrade(mid, tries=300):
    for _ in range(tries):
        con = sqlite3.connect(DB)
        row = con.execute("select status from meetings where id = ?", (mid,)).fetchone()
        con.close()
        if row and row[0] == "completed":
            return "completed"
        if row and row[0] == "failed":
            return "failed"
        time.sleep(2)
    return "timeout"


secret = os.environ["JWT_SECRET"]
token = jwt.encode(
    {"user_id": 1, "username": "admin", "role": "admin", "org_id": 1, "exp": int(time.time()) + 7200},
    secret, algorithm="HS256")


def read_wav(path):
    import librosa
    import numpy as np

    y, _ = librosa.load(path, sr=16000, mono=True)
    return (np.clip(y, -1.0, 1.0) * 32767.0).astype("<i2").tobytes()


def frame(meta, audio):
    mj = json.dumps(meta).encode()
    return struct.pack("<I", len(mj)) + mj + audio


def create_meeting(title):
    req = urllib.request.Request(
        BASE + "/api/meetings", data=json.dumps({"title": title}).encode(), method="POST",
        headers={"Content-Type": "application/json", "Authorization": "Bearer " + token})
    body = json.load(urllib.request.urlopen(req, timeout=60))
    return body.get("id") or body.get("ID")


async def stream_sample(mid, audio):
    secs = len(audio) / 32000
    step = int(FRAME * 16000) * 2
    url = f"{WS_URL}?meeting_id={mid}&config_id={CONFIG_ID}&token={token}"

    async def recv_loop(ws):
        try:
            async for _ in ws:
                pass
        except Exception:
            pass

    async with websockets.connect(url, max_size=20 * 1024 * 1024) as ws:
        rt = asyncio.create_task(recv_loop(ws))
        t0 = time.time()
        total = max(1, len(audio) // step)
        speed = float(os.environ.get("SPEED", "1"))  # >1 = phát nhanh hơn thời gian thực (ASR RTF ~0,07 nên còn kịp)
        # Cho phép chọn engine / cách xử lý mức theo TỪNG PHIÊN qua metadata khung đầu (để A/B không phải
        # tạo lại container): HARNESS_ENGINE=cohere|nemotron, HARNESS_ROLLING_LEVEL=0|1
        extra = {}
        if os.environ.get("HARNESS_ENGINE"):
            extra["asr_engine"] = os.environ["HARNESS_ENGINE"]
        if os.environ.get("HARNESS_ROLLING_LEVEL"):
            extra["rolling_level"] = os.environ["HARNESS_ROLLING_LEVEL"]
        for i in range(total):
            try:
                await ws.send(frame({"sampleRate": 16000, **extra}, audio[i * step:(i + 1) * step]))
            except Exception as e:
                # Máy chủ đóng TCP ở CUỐI file mà không kèm close frame (đã gặp với phiên ~104 phút):
                # nếu đã gửi gần hết audio thì coi như kết thúc bình thường, KHÔNG bỏ cả lượt đo —
                # biên bản vẫn được đọc và chấm.
                ratio = (i + 1) / total
                if ratio > 0.9:
                    print(f"   (kết nối đóng ở {ratio * 100:.0f}% audio — coi như kết thúc, vẫn chấm)", flush=True)
                    break
                raise
            dt = t0 + (i + 1) * FRAME / speed - time.time()
            if dt > 0:
                await asyncio.sleep(dt)
        try:
            await asyncio.sleep(12.0)  # chờ chốt biên bản cuối
        except Exception:
            pass
        rt.cancel()
    return secs


async def run_one(n):
    wav = WAV / f"{n}.wav"
    if not wav.exists():
        return None
    mid = create_meeting(f"{TITLE_TAG} mẫu {n}")
    audio = read_wav(str(wav))
    secs = await stream_sample(mid, audio)
    hyp = read_transcript(mid)
    upgraded = None
    if UPGRADE:
        try:
            upload_audio(mid, wav)
            time.sleep(2)
            retranscribe(mid)
            st = wait_upgrade(mid)
            if st == "completed":
                upgraded = read_transcript(mid)
            else:
                print(f"   (nâng cấp mẫu {n}: {st})", flush=True)
        except Exception as e:
            print(f"   (nâng cấp mẫu {n} lỗi: {str(e)[:90]})", flush=True)
    return {"meeting_id": mid, "secs": round(secs, 1), "hyp": hyp, "upgraded": upgraded}


print(f"=== ĐO WER ĐƯỜNG REALTIME · config_id={CONFIG_ID} · chiều {LABEL.upper()} · {LIMIT} mẫu ===", flush=True)
phrases = build_phrase_list()
orig = None
try:
    if LABEL == "on":
        orig = set_config_phrases(", ".join(phrases))
        print(f"   đã ghi {len(phrases)} cụm vào cấu hình (gốc: {orig!r} — sẽ khôi phục)", flush=True)
    else:
        orig = set_config_phrases("")
        print("   cấu hình để TRỐNG cụm từ (chiều đối chứng)", flush=True)

    OUT.mkdir(parents=True, exist_ok=True)
    results, meetings = [], []
    for n in (SAMPLE_LIST or list(range(1, LIMIT + 1))):
        ref = ref_text(n)
        if not ref.strip():
            print(f"   mẫu {n:2d}: bỏ qua (không có bản tham chiếu)", flush=True)
            continue
        t0 = time.time()
        try:
            got = asyncio.run(run_one(n))
        except Exception as e:
            print(f"   mẫu {n:2d}: LỖI {str(e)[:70]}", flush=True)
            continue
        if not got:
            continue
        meetings.append(got["meeting_id"])
        hyp = re.sub(r"\s+", " ", got["hyp"] or "").strip()
        (OUT / f"rt_{LABEL}_{n}.txt").write_text(hyp, encoding="utf-8")
        wer = calculate_wer(normalize_text(ref), normalize_text(hyp)).get("wer", 0.0)
        ok, tot = name_hits(ref, hyp)
        row = {"n": n, "wer": wer, "names_ok": ok, "names_all": tot,
               "words": len(normalize_text(hyp).split()), "meeting_id": got["meeting_id"]}
        line = (f"   mẫu {n:2d}: REALTIME WER {wer:6.2f}% · tên {ok}/{tot} · "
                f"{len(normalize_text(hyp).split()):5d} từ")
        up = got.get("upgraded")
        if up is not None:
            up = re.sub(r"\s+", " ", up).strip()
            (OUT / f"rt_{LABEL}_{n}_upgraded.txt").write_text(up, encoding="utf-8")
            uwer = calculate_wer(normalize_text(ref), normalize_text(up)).get("wer", 0.0)
            uok, utot = name_hits(ref, up)
            row.update({"up_wer": uwer, "up_names_ok": uok, "up_names_all": utot,
                        "up_words": len(normalize_text(up).split())})
            line += (f"  ‖  NÂNG CẤP WER {uwer:6.2f}% · tên {uok}/{utot} · "
                     f"{len(normalize_text(up).split()):5d} từ")
        results.append(row)
        print(line + f" · {got['secs']:4.1f}s audio · {time.time() - t0:4.1f}s", flush=True)

    if results:
        wers = [r["wer"] for r in results]
        print("\n══ TỔNG ══", flush=True)
        print(f"   chiều {LABEL.upper()}: WER trung bình {sum(wers) / len(wers):.2f}% · "
              f"{sum(r['words'] for r in results)} từ · "
              f"tên riêng {sum(r['names_ok'] for r in results)}/{sum(r['names_all'] for r in results)}", flush=True)
        ups = [r["up_wer"] for r in results if "up_wer" in r]
        if ups:
            print(f"   SAU NÂNG CẤP: WER trung bình {sum(ups) / len(ups):.2f}% · "
                  f"{sum(r.get('up_words', 0) for r in results)} từ · "
                  f"tên riêng {sum(r.get('up_names_ok', 0) for r in results)}/{sum(r.get('up_names_all', 0) for r in results)}",
                  flush=True)
        with open(OUT / f"rt_{LABEL}_summary.json", "w", encoding="utf-8") as f:
            json.dump({"label": LABEL, "config_id": CONFIG_ID, "phrases": phrases if LABEL == "on" else [],
                       "results": results, "meetings": meetings}, f, ensure_ascii=False)
        print(f"   (đã ghi {OUT}/rt_{LABEL}_summary.json · cuộc họp thử: {meetings})", flush=True)
finally:
    if orig is not None:
        back = set_config_phrases(orig or "")
        print(f"   đã KHÔI PHỤC cấu hình (giá trị cũ vừa bị thay: {back!r})", flush=True)
