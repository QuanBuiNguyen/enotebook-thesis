"""Thư viện chung cho Giao việc B: chạy ASR (qua API sản phẩm hoặc gọi thẳng ASR với đúng
các trường backend Go gửi), chấm bằng vn_eval2 (bản khóa, chép vào scoring/), ghi runs.csv.

Không sửa dịch vụ nào. Chỉ đọc/ghi qua API công khai của hệ thống.
"""
from __future__ import annotations

import csv
import json
import os
import re
import sys
import time
import uuid
from datetime import datetime, timezone
from pathlib import Path

import requests
import urllib3

urllib3.disable_warnings()

EXP = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(EXP / "scoring"))
import vn_eval2  # noqa: E402

API = os.environ.get("ENB_API_BASE", "https://127.0.0.1:8443")
ASR = os.environ.get("ASR_URL", "http://127.0.0.1:2001")
ASR_LOG = Path("/var/lib/docker/volumes/cohere_streaming_web_asr-logs/_data/cohere_transcribe.log")
COMMIT = "a685406"  # từ 30/11 01:04: bản sửa D3 (ASR build lại, image 5580202104ee). Trước đó: dc4f4dc (29/11 07:52–30/11 01:04), a759c31
RUNS = EXP / "runs.csv"

COLS = [
    "run_id", "experiment", "dataset", "sample_id", "split", "pipeline", "preset_id", "gating",
    "min_chunk_s", "vad_threshold", "silence_threshold", "chunk_size", "chunk_overlap", "use_vad",
    "use_diarization", "repeat", "snr_db", "n_ref_words", "H", "S", "D", "I", "WER", "n_ref_chars",
    "CER", "audio_s", "proc_s", "rtf", "latency_partial_p50", "latency_partial_p95",
    "latency_commit_p50", "latency_commit_p95", "commit", "started_at", "status", "note",
    "asr_task_id", "meeting_id", "n_vad_segments", "n_chunks", "gating_log", "wall_s",
]


def now_iso():
    return datetime.now(timezone.utc).astimezone().isoformat(timespec="seconds")


# ---------------------------------------------------------------- API sản phẩm
_tok = None


def token():
    global _tok
    if _tok is None:
        for _ in range(5):  # giới hạn tần suất đăng nhập (429, scope login_ip): chờ đúng retry_after rồi thử lại
            r = requests.post(f"{API}/api/login", json={"username": os.environ["ENB_API_USER"],
                              "password": os.environ["ENB_API_PASS"]}, verify=False, timeout=30)
            if r.status_code != 429:
                break
            time.sleep(int(r.json().get("retry_after", 60)) + 2)
        r.raise_for_status()
        _tok = r.json()["token"]
    return _tok


def api(method, path, **kw):
    kw.setdefault("timeout", 120)
    h = kw.pop("headers", {})
    h["Authorization"] = "Bearer " + token()
    r = requests.request(method, API + path, headers=h, verify=False, **kw)
    return r


def get_preset(pid):
    r = api("GET", f"/api/user-configs/{pid}")
    r.raise_for_status()
    return r.json()


def go_form_fields(cfg):
    """Bản chép 1-1 của asrConfigFormFields() (backend/internal/handlers/meeting_handler.go):
    cùng tên trường, cùng định dạng số (%.2f / %.1f), cùng use_enhancement = EffectiveFileEnhancement."""
    b = lambda v: "true" if v else "false"  # noqa: E731
    f1 = lambda v: f"{float(v):.1f}"  # noqa: E731
    return [
        ("language", cfg["language"]),
        ("phrase_list", cfg.get("phrase_list", "")),
        ("use_diarization", b(cfg["use_diarization"])),
        ("use_vad", b(cfg["use_vad"])),
        ("use_dedup", b(cfg["use_dedup"])),
        ("use_enhancement", b(cfg["use_enhancement"] or cfg["use_spectral_gating"])),
        ("use_webrtc_ns", b(cfg["use_webrtc_ns"])),
        ("use_spectral_gating", b(cfg["use_spectral_gating"])),
        ("use_postprocess", b(cfg["use_postprocess"])),
        ("postprocess_model", cfg["postprocess_model"]),
        ("use_dual_model", b(cfg["use_dual_model"])),
        ("dual_model_strategy", cfg["dual_model_strategy"]),
        ("vad_threshold", f"{float(cfg['vad_threshold']):.2f}"),
        ("chunk_size", f1(cfg["chunk_size"])),
        ("min_chunk_size", f1(cfg["min_chunk_size"])),
        ("chunk_overlap", f1(cfg["chunk_overlap"])),
        ("silence_threshold", f1(cfg["silence_threshold"])),
        ("buffer_max_duration", f1(cfg["buffer_max_duration"])),
        ("force_commit_timeout", f1(cfg["force_commit_timeout"])),
        ("dedup_overlap", f1(cfg["dedup_overlap"])),
        ("diarization_interval", f1(cfg["diarization_interval"])),
        ("diarization_min_audio", f1(cfg["diarization_min_audio"])),
        ("min_speakers", str(int(cfg["min_speakers"]))),
        ("max_speakers", str(int(cfg["max_speakers"]))),
        ("punctuation", "true"),
    ]


def wait_asr_task(task_id, timeout_s=7200, poll=0.25):
    t0 = time.time()
    while True:
        r = requests.get(f"{ASR}/transcription_tasks/{task_id}", timeout=30)
        j = r.json()
        if j.get("status") in ("completed", "failed"):
            return j
        if time.time() - t0 > timeout_s:
            return {"status": "timeout", **j}
        time.sleep(poll)


def run_direct(wav, cfg, filename=None):
    """Gọi thẳng /transcribe_file_async (điểm cuối backend dùng cho tác vụ tệp) với đúng
    các trường go_form_fields(cfg). Trả (task_dict, fields, wall_s)."""
    fields = go_form_fields(cfg)
    t0 = time.time()
    with open(wav, "rb") as fh:
        r = requests.post(f"{ASR}/transcribe_file_async", data=fields,
                          files={"file": (filename or Path(wav).name, fh, "audio/wav")}, timeout=600)
    if r.status_code >= 400:
        return {"status": "failed", "error": f"HTTP {r.status_code}: {r.text[:300]}"}, fields, time.time() - t0
    tid = r.json()["task_id"]
    task = wait_asr_task(tid)
    return task, fields, time.time() - t0


def run_product(wav, preset_id, title, poll=2.0, timeout_s=7200):
    """Đường tệp sản phẩm: POST /api/meetings/transcribe-async (config_id) → chờ meeting completed →
    GET /api/transcription/:id. Trả dict có meeting, task(ASR), segments, wall_s."""
    t0 = time.time()
    with open(wav, "rb") as fh:
        r = api("POST", "/api/meetings/transcribe-async", data={"config_id": str(preset_id), "title": title},
                files={"file": (Path(wav).name, fh, "audio/wav")}, timeout=600)
    if r.status_code >= 400:
        return {"status": "failed", "error": f"HTTP {r.status_code}: {r.text[:300]}", "wall_s": time.time() - t0}
    m = r.json()
    mid, tid = m["ID"], m["TaskID"]
    while True:
        mm = api("GET", f"/api/meetings/{mid}").json()
        st = mm.get("status") or mm.get("Status")
        if st in ("completed", "failed"):
            break
        if time.time() - t0 > timeout_s:
            st = "timeout"
            break
        time.sleep(poll)
    wall = time.time() - t0
    task = requests.get(f"{ASR}/transcription_tasks/{tid}", timeout=30).json()
    tr = api("GET", f"/api/transcription/{mid}").json()
    return {"status": st, "meeting_id": mid, "task_id": tid, "task": task, "meeting": mm,
            "segments": tr.get("segments") or [], "text": tr.get("text", ""), "wall_s": wall}


def segments_text(segs):
    return "\n".join((s.get("text") or "").strip() for s in segs if (s.get("text") or "").strip())


# ---------------------------------------------------------------- bằng chứng log
_LOG_RE = re.compile(r"^\[(\d{4}-\d\d-\d\d \d\d:\d\d:\d\d)\]")


def asr_log_excerpt(task_id, created_at, completed_at):
    """Các dòng log ASR từ lúc tác vụ tạo đến lúc xong (log ghi giờ UTC của container)."""
    if not ASR_LOG.exists() or created_at is None:
        return [], None, None, None
    lo = datetime.fromtimestamp(created_at - 1, timezone.utc).strftime("%Y-%m-%d %H:%M:%S")
    hi = datetime.fromtimestamp((completed_at or time.time()) + 1, timezone.utc).strftime("%Y-%m-%d %H:%M:%S")
    out = []
    size = ASR_LOG.stat().st_size
    with open(ASR_LOG, "rb") as fh:
        fh.seek(max(0, size - 8_000_000))
        for raw in fh:
            line = raw.decode("utf-8", "replace").rstrip("\n")
            mt = _LOG_RE.match(line)
            if mt and lo <= mt.group(1) <= hi:
                out.append(line)
    # trích các dấu hiệu tham số hiệu lực cho đúng task_id
    gating = any(f"Task {task_id}: Applying audio enhancement" in l for l in out)
    nseg = nch = None
    hit = False
    for l in out:
        if f"Task {task_id}: Using VAD chunking" in l:
            hit = True
        elif hit and "VAD detected" in l:
            mm = re.search(r"VAD detected (\d+) speech segments, built (\d+) chunks", l)
            if mm:
                nseg, nch = int(mm.group(1)), int(mm.group(2))
            break
    return out, gating, nseg, nch


# ---------------------------------------------------------------- chấm & ghi
def score(ref_text, hyp_text):
    return vn_eval2.score_pair(ref_text, hyp_text)


def append_row(row):
    new = not RUNS.exists()
    with open(RUNS, "a", newline="", encoding="utf-8") as fh:
        w = csv.DictWriter(fh, fieldnames=COLS, extrasaction="ignore")
        if new:
            w.writeheader()
        w.writerow({k: ("" if row.get(k) is None else row.get(k)) for k in COLS})


def done_ids():
    if not RUNS.exists():
        return set()
    with open(RUNS, encoding="utf-8") as fh:
        return {r["run_id"] for r in csv.DictReader(fh) if r["status"] == "completed"}


def record(run_id, meta, cfg, ref_text, hyp_text, task, wall_s, audio_s, started_at, status=None, note="",
           meeting_id=None, extra_log=None):
    """Chấm + lưu hyp/ref/log + ghi một dòng runs.csv."""
    (EXP / "hyp").mkdir(exist_ok=True)
    (EXP / "ref").mkdir(exist_ok=True)
    (EXP / "logs").mkdir(exist_ok=True)
    st = status or task.get("status")
    row = dict(meta)
    row.update(run_id=run_id, commit=COMMIT, started_at=started_at, status=st, note=note,
               asr_task_id=task.get("task_id"), meeting_id=meeting_id, wall_s=round(wall_s, 3),
               audio_s=round(audio_s, 3))
    if cfg is not None:
        row.update(preset_id=cfg.get("id"), gating=bool(cfg["use_enhancement"] or cfg["use_spectral_gating"]),
                   min_chunk_s=cfg["min_chunk_size"], vad_threshold=cfg["vad_threshold"],
                   silence_threshold=cfg["silence_threshold"], chunk_size=cfg["chunk_size"],
                   chunk_overlap=cfg["chunk_overlap"], use_vad=cfg["use_vad"],
                   use_diarization=cfg["use_diarization"])
    lines, gat, nseg, nch = asr_log_excerpt(task.get("task_id"), task.get("created_at"), task.get("completed_at"))
    row.update(gating_log=gat, n_vad_segments=nseg, n_chunks=nch)
    if task.get("created_at") and task.get("completed_at"):
        row["proc_s"] = round(task["completed_at"] - task["created_at"], 3)
        row["rtf"] = round(row["proc_s"] / audio_s, 5) if audio_s else None
    log = {"run_id": run_id, "meta": meta, "preset": cfg, "task_id": task.get("task_id"),
           "task_status": task.get("status"), "task_error": task.get("error"),
           "created_at": task.get("created_at"), "completed_at": task.get("completed_at"),
           "asr_log": lines}
    if extra_log:
        log.update(extra_log)
    (EXP / "logs" / f"{run_id}.json").write_text(json.dumps(log, ensure_ascii=False, indent=1), encoding="utf-8")
    if ref_text is not None:
        (EXP / "ref" / f"{run_id}.txt").write_text(ref_text, encoding="utf-8")
    if hyp_text is not None:
        (EXP / "hyp" / f"{run_id}.txt").write_text(hyp_text, encoding="utf-8")
    if st == "completed" and ref_text is not None:
        sc = score(ref_text, hyp_text or "")
        w, c = sc["wer"], sc["cer"]
        row.update(n_ref_words=w["N_ref"], H=w["H"], S=w["S"], D=w["D"], I=w["I"], WER=w["rate"],
                   n_ref_chars=c["N_ref"], CER=c["rate"])
        if not sc["crosscheck"]["wer_total_errors_match"]:
            row["note"] = (row["note"] + "; jiwer total mismatch").strip("; ")
    append_row(row)
    return row
