#!/usr/bin/env python3
"""E7 — hiệu năng đường tệp (preset id1, gọi thẳng /transcribe_file_async với đúng trường backend gửi).

A. RTF theo độ dài: A01 0–60 s, 0–300 s, 0–900 s; mỗi độ dài 3 lượt tuần tự.
B. Tải đồng thời: N ∈ {1, 2, 4} tác vụ A01 0–300 s gửi cùng lúc (mỗi N lặp 2 lần). Máy chủ có 2 worker tác vụ tệp
   (`NUM_WORKERS = 2`, server/cohere_server.py:754) ⇒ với N=4, 2 tác vụ phải xếp hàng.
Bộ nhớ GPU: lấy mẫu `nvidia-smi --query-compute-apps` 0,25 s/lần cho PID của tiến trình ASR trong suốt mỗi lượt;
báo nền (trước lượt) và đỉnh. Tải CPU (loadavg) ghi trước mỗi lượt.
"""
import json
import subprocess
import sys
import threading
import time
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import exp_lib as L  # noqa: E402

W = Path("/home/ptpm/thesis_transfer/work")
SRC = "/home/ptpm/thesis_transfer/Phase18B_Experiment_Assets/audio/test2_eval_0_900.wav"
ASR_PID = subprocess.run(["docker", "inspect", "-f", "{{.State.Pid}}", "cohere-asr-v2"], capture_output=True,
                         text=True).stdout.strip()


def cut(sec):
    p = W / f"A01_first{sec}.wav"
    if not p.exists():
        subprocess.run(["ffmpeg", "-hide_banner", "-loglevel", "error", "-y", "-i", SRC, "-af", f"atrim=end={sec}",
                        "-c:a", "pcm_s16le", str(p)], check=True)
    return str(p)


def gpu_mem():
    out = subprocess.run(["nvidia-smi", "--query-compute-apps=pid,used_memory", "--format=csv,noheader,nounits"],
                         capture_output=True, text=True).stdout
    for line in out.splitlines():
        pid, mem = [x.strip() for x in line.split(",")]
        if pid == ASR_PID:
            return int(mem)
    return None


class GpuSampler(threading.Thread):
    def __init__(self):
        super().__init__(daemon=True)
        self.peak, self.stop = 0, False

    def run(self):
        while not self.stop:
            m = gpu_mem()
            if m:
                self.peak = max(self.peak, m)
            time.sleep(0.25)


def load():
    return open("/proc/loadavg").read().split()[:3]


def one(wav, cfg, out):
    t0 = time.time()
    task, fields, wall = L.run_direct(wav, cfg)
    out.append({"task_id": task.get("task_id"), "status": task.get("status"), "created_at": task.get("created_at"),
                "completed_at": task.get("completed_at"), "submit_t": t0, "wall_s": wall,
                "duration_sec": (task.get("result") or {}).get("duration_sec")})


def main():
    cfg = L.get_preset(1)
    res = {"asr_pid": ASR_PID, "gpu_idle_MiB": gpu_mem(), "A": [], "B": []}
    for sec in (60, 300, 900):
        wav = cut(sec)
        for r in (1, 2, 3):
            ld = load()
            s = GpuSampler()
            s.start()
            out = []
            one(wav, cfg, out)
            s.stop = True
            s.join()
            t = out[0]
            proc = t["completed_at"] - t["created_at"]
            item = dict(len_s=sec, rep=r, load=ld, proc_s=round(proc, 3), rtf=round(proc / sec, 5),
                        gpu_peak_MiB=s.peak, status=t["status"], task_id=t["task_id"])
            res["A"].append(item)
            print("A", json.dumps(item))
            L.append_row(dict(run_id=f"E7A_len{sec}_r{r}", experiment="E7", dataset="A01", sample_id=f"A01_0_{sec}",
                              split="full", pipeline="file", preset_id=1, gating=True, min_chunk_s=cfg["min_chunk_size"],
                              repeat=r, audio_s=sec, proc_s=round(proc, 3), rtf=round(proc / sec, 5), commit=L.COMMIT,
                              started_at=L.now_iso(), status=t["status"], asr_task_id=t["task_id"],
                              note=f"load={'/'.join(ld)}; gpu_peak_MiB={s.peak}"))
            time.sleep(3)
    wav = cut(300)
    for n in (1, 2, 4):
        for r in (1, 2):
            ld = load()
            s = GpuSampler()
            s.start()
            out = []
            th = [threading.Thread(target=one, args=(wav, cfg, out)) for _ in range(n)]
            t0 = time.time()
            for x in th:
                x.start()
            for x in th:
                x.join()
            s.stop = True
            s.join()
            makespan = max(o["completed_at"] for o in out) - min(o["created_at"] for o in out)
            per = sorted(round(o["completed_at"] - o["created_at"], 2) for o in out)
            item = dict(n=n, rep=r, load=ld, makespan_s=round(makespan, 2), per_task_s=per,
                        throughput_audio_s_per_s=round(n * 300 / makespan, 2), gpu_peak_MiB=s.peak,
                        statuses=[o["status"] for o in out])
            res["B"].append(item)
            print("B", json.dumps(item))
            for i, o in enumerate(out):
                L.append_row(dict(run_id=f"E7B_n{n}_r{r}_t{i + 1}", experiment="E7", dataset="A01", sample_id="A01_0_300",
                                  split="full", pipeline="file", preset_id=1, repeat=r, audio_s=300,
                                  proc_s=round(o["completed_at"] - o["created_at"], 3),
                                  rtf=round((o["completed_at"] - o["created_at"]) / 300, 5), commit=L.COMMIT,
                                  started_at=L.now_iso(), status=o["status"], asr_task_id=o["task_id"],
                                  note=f"concurrent={n}; makespan_s={makespan:.2f}; gpu_peak_MiB={s.peak}; load={'/'.join(ld)}"))
            time.sleep(5)
    (L.EXP / "logs" / "E7_perf.json").write_text(json.dumps(res, indent=1))


if __name__ == "__main__":
    main()
