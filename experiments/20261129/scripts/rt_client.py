#!/usr/bin/env python3
"""E4 — client thời gian thực thay trình duyệt, theo đúng giao thức của backend/public/static/js/app.js:

  1. POST /api/meetings {title, config_id}                       (giống form "Cuộc họp mới")
  2. WS  /api/ws/transcribe?meeting_id=..&config_id=..&token=..   (connectWebSocket)
  3. Mỗi khung = 128 mẫu PCM16 16 kHz (một lần process() của AudioWorklet = 8 ms), gói nhị phân:
       uint32 LE độ dài metadata | metadata JSON {sampleRate,user_id,record_id,finalized} | PCM16 LE
     Gửi đúng nhịp 1× theo lịch tuyệt đối t0 + k·8 ms (không trôi).
  4. Dừng: khung rỗng finalized=true, đóng WS sau 750 ms              (stopBtn.onclick)
  5. Tải bản ghi lên /api/files/upload (trình duyệt gửi webm/opus từ MediaRecorder; ở đây mã hóa
     cùng âm thanh sang webm/opus bằng ffmpeg), PUT trạng thái completed, POST /retranscribe.
  6. Chờ phiên âm lại xong (status rời 'upgrading').

Ghi: mọi tin nhận (thời điểm nhận, vị trí âm thanh đã gửi), bản nháp (segment đã lưu sau khi đóng WS,
trước khi phiên âm lại ghi đè), bản phiên âm lại, các mốc thời gian.
"""
import argparse
import asyncio
import json
import ssl
import subprocess
import sys
import time
from pathlib import Path

import numpy as np
import soundfile as sf
import websockets

sys.path.insert(0, str(Path(__file__).resolve().parent))
import exp_lib as L  # noqa: E402

ap = argparse.ArgumentParser()
ap.add_argument("--wav", required=True)
ap.add_argument("--run-id", required=True)
ap.add_argument("--config", type=int, default=9)
ap.add_argument("--frame", type=int, default=128)
a = ap.parse_args()

OUT = L.EXP / "raw" / "realtime"
OUT.mkdir(parents=True, exist_ok=True)
pcm, sr = sf.read(a.wav, dtype="int16")
assert sr == 16000 and pcm.ndim == 1, (sr, pcm.shape)
audio_s = len(pcm) / sr
SR = 16000


def frame_msg(samples, rec_id, finalized=False):
    meta = json.dumps({"sampleRate": 16000, "user_id": "admin", "record_id": rec_id, "finalized": finalized},
                      separators=(",", ":")).encode()
    return len(meta).to_bytes(4, "little") + meta + samples.astype("<i2").tobytes()


async def main():
    started_at = L.now_iso()
    tok = L.token()
    r = L.api("POST", "/api/meetings", json={"title": f"EXPB {a.run_id}", "config_id": str(a.config)})
    r.raise_for_status()
    m = r.json()
    mid = m.get("id") or m.get("ID")
    rec_id = f"rec_{int(time.time() * 1000)}"
    url = f"wss://127.0.0.1:8443/api/ws/transcribe?meeting_id={mid}&config_id={a.config}&token={tok}"
    ctx = ssl.create_default_context()
    ctx.check_hostname = False
    ctx.verify_mode = ssl.CERT_NONE
    events = []
    state = {"t0": None, "sent_samples": 0}
    fdur = a.frame / SR
    async with websockets.connect(url, ssl=ctx, max_size=None, ping_interval=20) as ws:
        async def recv():
            try:
                async for msg in ws:
                    t = time.time()
                    try:
                        d = json.loads(msg)
                    except Exception:
                        d = {"_raw": str(msg)[:200]}
                    events.append({"t_recv": t, "sent_audio_s": state["sent_samples"] / SR, "msg": d})
            except websockets.ConnectionClosed:
                pass

        rtask = asyncio.create_task(recv())
        await asyncio.sleep(0.3)  # trình duyệt: WS mở trước rồi mới tạo AudioContext/worklet
        t0 = time.time()
        state["t0"] = t0
        n = len(pcm) // a.frame + (1 if len(pcm) % a.frame else 0)
        late_max = 0.0
        for k in range(n):
            due = t0 + k * fdur
            d = due - time.time()
            if d > 0:
                await asyncio.sleep(d)
            else:
                late_max = max(late_max, -d)
            chunk = pcm[k * a.frame:(k + 1) * a.frame]
            await ws.send(frame_msg(chunk, rec_id))
            state["sent_samples"] = k * a.frame + len(chunk)
        t_stop = time.time()
        await ws.send(frame_msg(np.zeros(0, dtype=np.int16), rec_id, finalized=True))
        await asyncio.sleep(0.75)
        await ws.close()
        t_closed = time.time()
        await asyncio.wait_for(rtask, 10)
    await asyncio.sleep(3.0)  # flushPending() chạy trong defer của handler khi WS đóng
    draft = L.api("GET", f"/api/transcription/{mid}").json()
    # bản ghi gửi lên như trình duyệt (webm/opus)
    webm = OUT / f"{a.run_id}.webm"
    subprocess.run(["ffmpeg", "-hide_banner", "-loglevel", "error", "-y", "-i", a.wav, "-c:a", "libopus",
                    "-b:a", "128k", str(webm)], check=True)
    with open(webm, "rb") as fh:
        up = L.api("POST", "/api/files/upload", data={"meeting_id": str(mid)},
                   files={"file": (f"ban-ghi-{mid}-EXPB-{a.run_id}.webm", fh, "audio/webm")}, timeout=600)
    up_status = up.status_code
    webm.unlink()
    L.api("PUT", f"/api/meetings/{mid}", json={"status": "completed",
                                                "end_time": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())})
    t_re = time.time()
    re = L.api("POST", f"/api/meetings/{mid}/retranscribe")
    re_j = re.json() if re.headers.get("content-type", "").startswith("application/json") else {"text": re.text[:300]}
    st = None
    while time.time() - t_re < 3600:
        mm = L.api("GET", f"/api/meetings/{mid}").json()
        st = mm.get("status") or mm.get("Status")
        if st not in ("upgrading", "processing"):
            break
        await asyncio.sleep(0.5)
    t_up_done = time.time()
    up_tr = L.api("GET", f"/api/transcription/{mid}").json()
    up_task = None
    if re_j.get("task_id"):
        import requests
        up_task = requests.get(f"{L.ASR}/transcription_tasks/{re_j['task_id']}", timeout=30).json()
    res = {"run_id": a.run_id, "meeting_id": mid, "config_id": a.config, "wav": a.wav, "audio_s": audio_s,
           "frame_samples": a.frame, "t0": t0, "t_stop": t_stop, "t_closed": t_closed, "send_late_max_s": late_max,
           "events": events, "draft": draft, "upload_status": up_status, "retranscribe_resp": re_j,
           "t_retranscribe_post": t_re, "t_upgrade_done": t_up_done, "upgrade_status": st, "upgrade": up_tr,
           "upgrade_task": {k: v for k, v in (up_task or {}).items() if k != "result"},
           "upgrade_task_words": ((up_task or {}).get("result") or {}).get("words"),
           "started_at": started_at}
    (OUT / f"{a.run_id}.json").write_text(json.dumps(res, ensure_ascii=False), encoding="utf-8")
    print(json.dumps({"run_id": a.run_id, "meeting": mid, "events": len(events), "draft_segs": len(draft.get("segments") or []),
                      "upgrade_status": st, "upgrade_wait_s": round(t_up_done - t_stop, 2), "late_max": round(late_max, 4)}))


asyncio.run(main())
