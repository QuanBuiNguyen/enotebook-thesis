"""E3 — trộn nhiễu ở SNR 20/10/5 dB.
Nhiễu: (1) DEMAND OMEETING kênh ch01 (phòng họp thật, 16 kHz, 300 s, CC BY 4.0, Zenodo 1227121);
       (2) nhiễu trắng Gauss (sinh bằng numpy, seed cố định).
Cách trộn: SNR = 10·log10(P_lời / P_nhiễu), P = công suất trung bình trên TOÀN tệp lời (gồm cả khoảng lặng).
Đoạn nhiễu lấy từ vị trí ngẫu nhiên (seed theo mẫu), lặp vòng nếu tệp lời dài hơn nhiễu.
Nếu tổng vượt biên độ 1.0 thì chia cả tín hiệu cho đỉnh/0.99 (không cắt đỉnh)."""
import json
import random
import zlib
from pathlib import Path

import numpy as np
import soundfile as sf

EXP = Path(__file__).resolve().parents[1]
OUT = Path("/home/ptpm/thesis_transfer/data_prepared/E3")
SEED = 20261129
NOISE = Path("/home/ptpm/thesis_transfer/datasets_dl/demand/x/OMEETING/ch01.wav")
SNRS = (20, 10, 5)

vivos = [json.loads(x) for x in open(EXP / "manifests" / "VIVOS_test.jsonl", encoding="utf-8")]
pick = sorted(random.Random(SEED).sample(range(len(vivos)), 100))
rows = [vivos[i] for i in pick] + [json.loads(x) for x in open(EXP / "manifests" / "A01_tune.jsonl", encoding="utf-8")]
for r in rows:
    r["split"] = "test" if r["dataset"] == "VIVOS" else "tune"
demand, nsr = sf.read(NOISE, dtype="float64")
assert nsr == 16000
log = []
for r in rows:
    x, sr = sf.read(r["wav"], dtype="float64")
    assert sr == 16000
    if x.ndim > 1:
        x = x.mean(axis=1)
    ps = np.mean(x ** 2)
    sid_seed = SEED ^ zlib.crc32(r["sample_id"].encode())
    rng = np.random.default_rng(sid_seed)
    off = int(rng.integers(0, len(demand)))
    meet = np.resize(np.roll(demand, -off), len(x))
    white = np.random.default_rng(sid_seed + 1).standard_normal(len(x))
    for name, n in (("demand_omeeting", meet), ("white", white)):
        pn = np.mean(n ** 2)
        for snr in SNRS:
            g = np.sqrt(ps / (pn * 10 ** (snr / 10)))
            y = x + g * n
            peak = np.max(np.abs(y))
            scale = 0.99 / peak if peak > 0.99 else 1.0
            y = y * scale
            d = OUT / f"{name}_snr{snr}"
            d.mkdir(parents=True, exist_ok=True)
            sf.write(d / f"{r['sample_id']}.wav", y, 16000, subtype="PCM_16")
            real = 10 * np.log10(ps / np.mean((g * n) ** 2))
            log.append(dict(sample_id=r["sample_id"], noise=name, snr_target=snr, snr_realised=round(float(real), 3),
                            noise_offset_samples=off if name.startswith("demand") else None, gain=float(g),
                            post_scale=float(scale), seed=int(sid_seed)))
with open(EXP / "manifests" / "E3_clean.jsonl", "w", encoding="utf-8") as fh:
    for r in rows:
        fh.write(json.dumps(r, ensure_ascii=False) + "\n")
(EXP / "logs" / "E3_mix_log.json").write_text(json.dumps(log, indent=0))
print(len(rows), "mẫu;", len(log), "tệp trộn")
