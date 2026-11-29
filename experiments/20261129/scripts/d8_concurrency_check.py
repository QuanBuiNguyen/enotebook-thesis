#!/usr/bin/env python3
"""D8 sau sửa: 1 lần 2 tác vụ + 1 lần 4 tác vụ đồng thời (A01 300 s, id1, gọi thẳng ASR). Chỉ xác nhận không sập."""
import json
import subprocess
import threading
import time

import e7_perf as P
import exp_lib as L


def restarts():
    return subprocess.run(["docker", "inspect", "-f", "{{.RestartCount}} {{.State.StartedAt}}", "cohere-asr-v2"],
                          capture_output=True, text=True).stdout.strip()


cfg = L.get_preset(1)
wav = P.cut(300)
res = {"commit": L.COMMIT, "truoc": restarts(), "lan": []}
for n in (2, 4):
    out, ld = [], P.load()
    s = P.GpuSampler(); s.start()
    th = [threading.Thread(target=P.one, args=(wav, cfg, out)) for _ in range(n)]
    for x in th:
        x.start()
    for x in th:
        x.join()
    s.stop = True; s.join()
    done = [o for o in out if o.get("completed_at") and o.get("created_at")]
    item = {"n": n, "load": ld, "trang_thai": [o["status"] for o in out], "so_ket_qua": len(out),
            "xu_ly_s": sorted(round(o["completed_at"] - o["created_at"], 2) for o in done),
            "makespan_s": round(max(o["completed_at"] for o in done) - min(o["created_at"] for o in done), 2) if done else None,
            "gpu_peak_MiB": s.peak, "restart_sau": restarts()}
    res["lan"].append(item); print(json.dumps(item, ensure_ascii=False))
    time.sleep(5)
res["sau"] = restarts()
(L.EXP / "logs" / "D8_concurrency_check.json").write_text(json.dumps(res, ensure_ascii=False, indent=1))
print(res["truoc"], "->", res["sau"])
