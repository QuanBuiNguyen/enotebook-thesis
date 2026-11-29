"""Quy tắc chọn (định trước khi chạy giai đoạn 2): preset có WER GỘP nhỏ nhất trên toàn bộ tập hiệu chỉnh
(A01 0–312,7 s + VIVOS 152 câu + FLEURS dev). Hòa thì chọn preset có WER A01_tune nhỏ hơn, rồi id nhỏ hơn."""
import json
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import agg  # noqa: E402

PREFIX = sys.argv[1] if len(sys.argv) > 1 else "E2"
rows, _ = agg.load()
res = []
for p in (1, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19):
    v = [r for r in rows if r["run_id"].startswith(f"{PREFIX}_p{p}_") and r["split"] == "tune"]
    if len(v) != 514:
        continue
    t = agg.pooled(v)
    a = agg.pooled([r for r in v if r["dataset"] == "A01"])
    res.append((t["WER"], a["WER"], p))
res.sort()
out = {"rule": __doc__.strip(), "ranking": [{"preset": p, "tune_WER": w, "A01_tune_WER": a} for w, a, p in res],
       "best": res[0][2]}
(Path(__file__).resolve().parents[1] / "logs" / f"{PREFIX}_selection.json").write_text(json.dumps(out, indent=1, ensure_ascii=False))
print(res[0][2])
