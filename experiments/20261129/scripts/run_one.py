#!/usr/bin/env python3
"""Chạy MỘT lượt đường tệp trên một mẫu và ghi runs.csv.

  --via product : POST /api/meetings/transcribe-async (config_id) — đúng đường sản phẩm.
  --via direct  : POST ASR /transcribe_file_async với đúng các trường backend gửi (go_form_fields).
  --capture     : bắt gói backend→ASR (tcpdump) để lưu các trường form thực sự được gửi.
"""
import argparse
import json
import re
import subprocess
import sys
import time
from pathlib import Path

import soundfile as sf

sys.path.insert(0, str(Path(__file__).resolve().parent))
import exp_lib as L  # noqa: E402

ap = argparse.ArgumentParser()
ap.add_argument("--run-id", required=True)
ap.add_argument("--exp", required=True)
ap.add_argument("--dataset", required=True)
ap.add_argument("--sample", required=True)
ap.add_argument("--split", required=True)
ap.add_argument("--wav", required=True)
ap.add_argument("--ref", required=True)
ap.add_argument("--preset", type=int, required=True)
ap.add_argument("--repeat", type=int, default=1)
ap.add_argument("--snr", default="")
ap.add_argument("--via", choices=["product", "direct"], default="product")
ap.add_argument("--capture", action="store_true")
ap.add_argument("--note", default="")
a = ap.parse_args()

if a.run_id in L.done_ids():
    print("skip (done)", a.run_id)
    sys.exit(0)

cfg = L.get_preset(a.preset)
ref = Path(a.ref).read_text(encoding="utf-8")
audio_s = sf.info(a.wav).duration
meta = dict(experiment=a.exp, dataset=a.dataset, sample_id=a.sample, split=a.split, pipeline="file",
            repeat=a.repeat, snr_db=a.snr)
started = L.now_iso()
cap = None
pcap = L.EXP / "logs" / f"{a.run_id}.pcap"
if a.capture:
    cap = subprocess.Popen(["tcpdump", "-i", "<cau-docker>", "-s", "0", "-U", "-w", str(pcap),
                            "tcp dst port 2001 and dst host <dia-chi-docker>"],
                           stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    time.sleep(1.5)

extra = {"via": a.via, "wav": a.wav, "ref": a.ref}
if a.via == "product":
    res = L.run_product(a.wav, a.preset, f"EXPB {a.run_id}")
    task = res.get("task") or {"status": res.get("status"), "error": res.get("error")}
    status = res.get("status")
    hyp = L.segments_text(res.get("segments") or [])
    mid = res.get("meeting_id")
    wall = res.get("wall_s", 0)
    extra.update(meeting_status=status, n_segments=len(res.get("segments") or []))
    (L.EXP / "raw").mkdir(exist_ok=True)
    (L.EXP / "raw" / f"{a.run_id}.segments.json").write_text(
        json.dumps(res.get("segments") or [], ensure_ascii=False), encoding="utf-8")
else:
    task, fields, wall = L.run_direct(a.wav, cfg)
    status = task.get("status")
    segs = (task.get("result") or {}).get("segments") or []
    hyp = L.segments_text(segs)
    mid = None
    extra.update(sent_fields=fields, n_segments=len(segs))
    (L.EXP / "raw").mkdir(exist_ok=True)
    (L.EXP / "raw" / f"{a.run_id}.result.json").write_text(
        json.dumps(task.get("result"), ensure_ascii=False), encoding="utf-8")

if cap:
    time.sleep(1)
    cap.terminate()
    cap.wait()
    # trích các trường form văn bản thực sự gửi tới ASR, so với bản chép asrConfigFormFields
    import pcap_form
    caps = pcap_form.form_fields(str(pcap))
    extra["captured_form_fields"] = caps
    extra["captured_equals_go_form_fields"] = bool(caps) and all(
        [tuple(x) for x in c["fields"]] == [tuple(x) for x in L.go_form_fields(cfg)] for c in caps)
    pcap.unlink()

row = L.record(a.run_id, meta, cfg, ref, hyp, task, wall, audio_s, started, status=status, note=a.note,
               meeting_id=mid, extra_log=extra)
print(json.dumps({k: row.get(k) for k in ["run_id", "status", "WER", "CER", "S", "D", "I", "proc_s", "rtf",
                                          "gating_log", "n_chunks", "meeting_id"]}, ensure_ascii=False))
