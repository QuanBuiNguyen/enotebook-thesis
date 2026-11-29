#!/usr/bin/env python3
"""E4 — chấm bản nháp / phiên âm lại và tính độ trễ hiển thị từ raw/realtime/<run_id>.json.

Độ trễ của một sự kiện = t_nhận − (t0 + τ), τ = thời điểm (trong âm thanh) của mẫu cuối cùng mà sự kiện bao phủ.
Gửi 1× theo lịch tuyệt đối nên mẫu ở vị trí τ được phát lúc t0 + τ.

Cách xác định τ:
  (A) căn chỉnh (ƯỚC LƯỢNG): lấy 3 âm tiết cuối (sau chuẩn hóa VN-EVAL-2) của văn bản sự kiện, tìm lần xuất hiện muộn nhất trong
      dòng thời gian từ của bản phiên âm lại cùng âm thanh (đường tệp, có mốc start/end từng từ), với điều kiện
      τ ≤ âm thanh đã gửi + 5 s, rồi kẹp τ := min(τ, âm thanh đã gửi) vì
      chưa gửi thì chưa thể được bao phủ. Áp dụng cho cả chữ tạm (buffer_transcription) và dòng chốt (lines).
      Sự kiện không khớp được thì bỏ và đếm.
  (B) chỉ cho dòng chốt: τ = trường `end` của dòng (format_time = cắt về giây nguyên) ⇒ τ_thật ∈ [end, end+1),
      nên giá trị (B) là CẬN TRÊN, lệch tối đa 1 s.
"""
import json
import sys
from pathlib import Path

import numpy as np

sys.path.insert(0, str(Path(__file__).resolve().parent))
import exp_lib as L  # noqa: E402

norm = L.vn_eval2.normalize


def hms(s):
    p = [int(x) for x in str(s).split(":")]
    return p[0] * 3600 + p[1] * 60 + p[2] if len(p) == 3 else None


def timeline(words, segments):
    """Dòng thời gian âm tiết. Đường tệp hiện trả `words` rỗng ⇒ nội suy tuyến tính theo số âm tiết trong
    từng segment [start, end] của bản phiên âm lại (sai số trong phạm vi một segment, segment ≤ ~10 s)."""
    toks = []
    if words:
        for w in words:
            for t in norm(w["text"]).split():
                toks.append((t, float(w["end"])))
        return toks, "words"
    for sg in segments or []:
        q = norm(sg.get("text") or "").split()
        a, b = float(sg["start"]), float(sg["end"])
        for i, t in enumerate(q):
            toks.append((t, a + (i + 1) / len(q) * (b - a)))
    return toks, "segments_interpolated"


def locate(text, toks, limit, k=3):
    q = norm(text).split()
    if not q:
        return None
    q = q[-k:]
    best = None
    n = len(q)
    words = [t for t, _ in toks]
    for i in range(len(toks) - n + 1):
        if toks[i + n - 1][1] > limit:
            break
        if words[i:i + n] == q:
            best = toks[i + n - 1][1]
    return best


def pctl(v, p):
    return round(float(np.percentile(v, p)), 3) if v else None


def analyze(run_id):
    d = json.loads((L.EXP / "raw" / "realtime" / f"{run_id}.json").read_text(encoding="utf-8"))
    toks, tl_src = timeline(d.get("upgrade_task_words"), (d.get("upgrade") or {}).get("segments"))
    t0 = d["t0"]
    part_A, comm_A, comm_B = [], [], []
    n_part = n_comm_lines = miss_part = miss_comm = 0
    last_buf = None
    for e in d["events"]:
        m = e["msg"]
        sent = e["sent_audio_s"]
        lim = sent + 5.0  # nội suy có thể lệch vài giây; τ sau đó bị kẹp về ≤ âm thanh đã gửi
        buf = (m.get("buffer_transcription") or "").strip()
        if buf and buf != last_buf:
            n_part += 1
            tau = locate(buf, toks, lim)
            if tau is None:
                miss_part += 1
            else:
                part_A.append(e["t_recv"] - (t0 + min(tau, sent)))
        last_buf = buf
        for ln in m.get("lines") or []:
            if not (ln.get("text") or "").strip():
                continue
            n_comm_lines += 1
            end = hms(ln.get("end"))
            if end is not None:
                comm_B.append(e["t_recv"] - (t0 + end))
            tau = locate(ln["text"], toks, lim)
            if tau is None:
                miss_comm += 1
            else:
                comm_A.append(e["t_recv"] - (t0 + min(tau, sent)))
    return d, dict(timeline_source=tl_src, n_partial_events=n_part, partial_unmatched=miss_part, n_commit_lines=n_comm_lines,
                   commit_unmatched=miss_comm,
                   partial_p50=pctl(part_A, 50), partial_p95=pctl(part_A, 95),
                   commit_p50=pctl(comm_A, 50), commit_p95=pctl(comm_A, 95),
                   commit_lineend_p50=pctl(comm_B, 50), commit_lineend_p95=pctl(comm_B, 95),
                   partial_lat=part_A, commit_lat=comm_A, commit_lineend_lat=comm_B)


if __name__ == "__main__":
    d, r = analyze(sys.argv[1])
    print(json.dumps({k: v for k, v in r.items() if not k.endswith("_lat")}, ensure_ascii=False))
