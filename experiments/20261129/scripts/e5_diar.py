#!/usr/bin/env python3
"""E5 — phân vai người nói trên B06/B07.

Chuẩn: segments (start_s, end_s, speaker) trong references/<B0x>/<id>.timestamps.json (lấy từ nguồn, chưa duyệt).
Hệ thống: (1) lượt nói của bộ phân vai (`result.speakers` của tác vụ ASR) → DER (pyannote.metrics);
          (2) segment đã lưu trong cuộc họp (đã gán người nói) → tỉ lệ âm tiết được gán đúng người nói:
              căn chỉnh âm tiết chuẩn–hệ thống (rapidfuzz editops, như vn_eval2), lấy các cặp khớp/thay thế,
              ánh xạ nhãn tối ưu (Hungarian) rồi đếm cặp đúng.
Dùng: e5_diar.py <run_id>...   (run_id của lượt đường tệp qua sản phẩm, có asr_task_id và meeting_id)
"""
import csv
import json
import sys
from collections import Counter
from pathlib import Path

import numpy as np
import requests
from pyannote.core import Annotation, Segment
from pyannote.metrics.diarization import DiarizationErrorRate
from rapidfuzz.distance import Levenshtein
from scipy.optimize import linear_sum_assignment

sys.path.insert(0, str(Path(__file__).resolve().parent))
import exp_lib as L  # noqa: E402

PD = Path("/home/ptpm/thesis_transfer/Phase18B_Experiment_Assets/Public_Datasets/references")
norm = L.vn_eval2.normalize


def ref_of(dataset, sample):
    return json.load(open(PD / dataset / f"{sample}.timestamps.json", encoding="utf-8"))["segments"]


def word_speaker_acc(ref_segs, hyp_segs):
    rt, rs = [], []
    for s in ref_segs:
        for t in norm(s["text"]).split():
            rt.append(t)
            rs.append(s["speaker"])
    ht, hs = [], []
    for s in hyp_segs:
        for t in norm(s.get("text") or "").split():
            ht.append(t)
            hs.append(s.get("speaker") or "?")
    ops = Levenshtein.editops(rt, ht)
    # cặp (i_ref, j_hyp) khớp hoặc thay thế: đi theo editops
    pairs, i, j = [], 0, 0
    for op in list(ops) + [None]:
        si, dj = (op.src_pos, op.dest_pos) if op else (len(rt), len(ht))
        while i < si and j < dj:
            pairs.append((i, j))
            i += 1
            j += 1
        if op is None:
            break
        if op.tag == "replace":
            pairs.append((i, j))
            i += 1
            j += 1
        elif op.tag == "delete":
            i += 1
        else:
            j += 1
    R = sorted(set(rs))
    H = sorted(set(hs))
    C = np.zeros((len(R), len(H)), dtype=int)
    for a, b in pairs:
        C[R.index(rs[a]), H.index(hs[b])] += 1
    ri, ci = linear_sum_assignment(-C)
    correct = int(C[ri, ci].sum())
    return dict(aligned_pairs=len(pairs), correct=correct, acc=correct / len(pairs) if pairs else None,
                mapping={R[a]: H[b] for a, b in zip(ri, ci)}, ref_labels=R, hyp_labels=H,
                confusion=C.tolist())


def main(run_ids):
    rows = {r["run_id"]: r for r in csv.DictReader(open(L.RUNS, encoding="utf-8")) if r["status"] == "completed"}
    out = []
    for rid in run_ids:
        r = rows[rid]
        ref = ref_of(r["dataset"], r["sample_id"])
        task = requests.get(f"{L.ASR}/transcription_tasks/{r['asr_task_id']}", timeout=60).json()
        turns = (task.get("result") or {}).get("speakers") or []
        R, Hy = Annotation(), Annotation()
        for k, s in enumerate(ref):  # khóa track riêng: các đoạn chuẩn có thể chồng nhau
            R[Segment(float(s["start_s"]), float(s["end_s"])), k] = s["speaker"]
        for k, t in enumerate(turns):
            Hy[Segment(float(t["start"]), float(t["end"])), k] = t["speaker"]
        sad = dict(ref_speech_s=round(R.get_timeline().support().duration(), 1),
                   hyp_speech_s=round(Hy.get_timeline().support().duration(), 1),
                   overlap_s=round(R.get_timeline().support().crop(Hy.get_timeline().support()).duration(), 1))
        der = {}
        for collar in (0.0, 0.25):
            m = DiarizationErrorRate(collar=collar, skip_overlap=False)
            comp = m(R, Hy, detailed=True)
            der[f"collar_{collar}"] = {k: round(float(v), 4) for k, v in comp.items()}
        segs = L.api("GET", f"/api/transcription/{r['meeting_id']}").json().get("segments") or []
        wa = word_speaker_acc(ref, segs)
        res = dict(run_id=rid, dataset=r["dataset"], sample_id=r["sample_id"], meeting_id=r["meeting_id"],
                   n_ref_speakers=len({s["speaker"] for s in ref}),
                   n_hyp_speakers_diarization=len({t["speaker"] for t in turns}),
                   n_hyp_speakers_segments=len({s.get("speaker") for s in segs}),
                   der=der, speech_activity=sad, word_speaker=wa)
        tot = Counter()
        for t in turns:
            tot[t["speaker"]] += float(t["end"]) - float(t["start"])
        res["hyp_speaker_time_s"] = {k: round(v, 1) for k, v in tot.items()}
        out.append(res)
        print(json.dumps({k: res[k] for k in ("run_id", "n_ref_speakers", "n_hyp_speakers_diarization",
                                              "n_hyp_speakers_segments")}, ensure_ascii=False),
              "DER(c0)", der["collar_0.0"]["diarization error rate"],
              "DER(c.25)", der["collar_0.25"]["diarization error rate"], "word_spk_acc", round(wa["acc"], 4))
    (L.EXP / "logs" / "E5_diarization.json").write_text(json.dumps(out, ensure_ascii=False, indent=1))


if __name__ == "__main__":
    main(sys.argv[1:])
