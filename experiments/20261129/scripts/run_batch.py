#!/usr/bin/env python3
"""Chạy tuần tự một manifest qua đường tệp (direct = gọi ASR /transcribe_file_async với đúng trường
backend gửi; product = qua API sản phẩm). Một tác vụ một lúc. Bỏ qua run_id đã xong (chạy tiếp được)."""
import argparse
import json
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import exp_lib as L  # noqa: E402

ap = argparse.ArgumentParser()
ap.add_argument("--manifest", required=True)
ap.add_argument("--preset", type=int, required=True)
ap.add_argument("--exp", required=True)
ap.add_argument("--prefix", required=True)
ap.add_argument("--via", choices=["direct", "product"], default="direct")
ap.add_argument("--snr", default="")
ap.add_argument("--limit", type=int, default=0)
ap.add_argument("--wav-override-dir", default="", help="thư mục chứa bản wav đã trộn nhiễu, tên = sample_id.wav")
a = ap.parse_args()

cfg = L.get_preset(a.preset)
done = L.done_ids()
rows = [json.loads(x) for x in open(a.manifest, encoding="utf-8")]
if a.limit:
    rows = rows[:a.limit]
n_ok = n_fail = 0
for r in rows:
    rid = f"{a.prefix}_{r['dataset']}_{r['sample_id']}"
    if rid in done:
        continue
    wav = str(Path(a.wav_override_dir) / f"{r['sample_id']}.wav") if a.wav_override_dir else r["wav"]
    meta = dict(experiment=a.exp, dataset=r["dataset"], sample_id=r["sample_id"], split=r["split"],
                pipeline="file", repeat=1, snr_db=a.snr)
    started = L.now_iso()
    try:
        if a.via == "direct":
            task, fields, wall = L.run_direct(wav, cfg)
            segs = (task.get("result") or {}).get("segments") or []
            extra = {"via": "direct", "wav": wav, "sent_fields": fields, "n_segments": len(segs),
                     "no_speech": (task.get("result") or {}).get("no_speech")}
            mid = None
            (L.EXP / "raw" / "file").mkdir(parents=True, exist_ok=True)
            (L.EXP / "raw" / "file" / f"{rid}.json").write_text(json.dumps(task.get("result"), ensure_ascii=False),
                                                              encoding="utf-8")
        else:
            res = L.run_product(wav, a.preset, f"EXPB {rid}")
            task = res.get("task") or {"status": res.get("status"), "error": res.get("error")}
            task["status"] = res.get("status")
            segs = res.get("segments") or []
            wall = res.get("wall_s", 0)
            mid = res.get("meeting_id")
            extra = {"via": "product", "wav": wav, "n_segments": len(segs)}
        hyp = L.segments_text(segs)
        row = L.record(rid, meta, cfg, r["ref"], hyp, task, wall, r["audio_s"], started, meeting_id=mid,
                       extra_log=extra, note="" if task.get("status") == "completed" else str(task.get("error"))[:200])
        n_ok += row["status"] == "completed"
        n_fail += row["status"] != "completed"
    except Exception as e:  # lượt lỗi vẫn ghi vào bảng
        L.append_row(dict(meta, run_id=rid, status="error_client", note=repr(e)[:300], commit=L.COMMIT,
                          started_at=started, preset_id=a.preset))
        n_fail += 1
print(json.dumps({"prefix": a.prefix, "ok": n_ok, "fail": n_fail}))
