#!/usr/bin/env python3
"""E4 — chấm các phiên thời gian thực đã ghi ở raw/realtime/<run_id>.json và ghi runs.csv.

Mỗi phiên sinh 2 dòng:
  pipeline=realtime : bản nháp = segment đã lưu sau khi đóng WS (trước khi phiên âm lại ghi đè), theo thứ tự.
  pipeline=upgrade  : bản phiên âm lại (/retranscribe, preset file mặc định của người dùng = id1).
Độ trễ (dòng realtime):
  latency_commit_p50/p95 = t_nhận − (t0 + end) với `end` của dòng chốt (giây nguyên, cắt xuống) ⇒ CẬN TRÊN, lệch ≤ 1 s.
  Ước lượng căn chỉnh (nội suy) ghi trong note. Không có sự kiện chữ tạm ⇒ latency_partial_* để trống.
Thời gian chờ (dòng upgrade, cột proc_s/note):
  wait_from_stop = t_xong − t_dừng (gồm 0,75 s chờ đóng WS như trình duyệt, 3 s client tự chờ trước khi đọc bản nháp,
  mã hóa webm, tải lên); server_s = t_xong − t_gọi /retranscribe.
"""
import json
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import exp_lib as L  # noqa: E402
import rt_analyze as RA  # noqa: E402

A = Path("/home/ptpm/thesis_transfer/Phase18B_Experiment_Assets")
REFS = {"A01": (A / "reference_approved_0_900.txt").read_text(encoding="utf-8")}
for g, s in (("B06", "viet_3"), ("B07", "viet_1")):
    REFS[g] = "\n".join(x["text"] for x in json.load(open(A / "Public_Datasets/references" / g / f"{s}.timestamps.json",
                                                            encoding="utf-8"))["segments"])
SAMPLE = {"A01": "A01_0_900", "B06": "viet_3", "B07": "viet_1"}


def main(run_ids):
    done = L.done_ids()
    for rid in run_ids:
        d, r = RA.analyze(rid)
        ds = rid.split("_")[1]
        rep = int(rid.rsplit("_r", 1)[1])
        ref = REFS[ds]
        draft = L.segments_text((d.get("draft") or {}).get("segments") or [])
        up = L.segments_text((d.get("upgrade") or {}).get("segments") or [])
        base = dict(experiment="E4", dataset=ds, sample_id=SAMPLE[ds], split="full", repeat=rep, snr_db="")
        cfg9 = L.get_preset(9)
        ut = d.get("upgrade_task") or {}
        n_ev = len(d["events"])
        note = (f"events={n_ev}; commit_lines={r['n_commit_lines']}; partial_events={r['n_partial_events']}; "
                f"commit_lat_aligned_p50={r['commit_p50']} p95={r['commit_p95']} (unmatched {r['commit_unmatched']}); "
                f"send_late_max_s={round(d['send_late_max_s'], 4)}; meeting={d['meeting_id']}")
        task_rt = {"status": "completed" if draft else "empty_draft", "task_id": None}
        if rid + "_realtime" not in done:
            row = L.record(rid + "_realtime", dict(base, pipeline="realtime", latency_commit_p50=r["commit_lineend_p50"],
                                                   latency_commit_p95=r["commit_lineend_p95"]),
                           cfg9, ref, draft, task_rt, d["t_closed"] - d["t0"], d["audio_s"], d["started_at"],
                           status="completed", note=note, meeting_id=d["meeting_id"],
                           extra_log={"analysis": {k: v for k, v in r.items() if not k.endswith("_lat")}})
            print(rid, "draft WER", row.get("WER"), "commit_p50/p95", r["commit_lineend_p50"], r["commit_lineend_p95"])
        if rid + "_upgrade" not in done:
            wait = d["t_upgrade_done"] - d["t_stop"]
            server = d["t_upgrade_done"] - d["t_retranscribe_post"]
            cfg1 = L.get_preset(1)
            row = L.record(rid + "_upgrade", dict(base, pipeline="upgrade"), cfg1, ref, up,
                           {"status": d.get("upgrade_status"), "task_id": ut.get("task_id"),
                            "created_at": ut.get("created_at"), "completed_at": ut.get("completed_at")},
                           wait, d["audio_s"], d["started_at"], status=d.get("upgrade_status"),
                           note=f"wait_from_stop_s={wait:.2f}; server_s(retranscribe→done)={server:.2f}; "
                                f"upload_http={d.get('upload_status')}; meeting={d['meeting_id']}",
                           meeting_id=d["meeting_id"])
            print(rid, "upgrade WER", row.get("WER"), "wait", round(wait, 2), "server", round(server, 2))


if __name__ == "__main__":
    main(sys.argv[1:])
