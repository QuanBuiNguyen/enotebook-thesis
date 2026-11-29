"""Dựng manifest (jsonl) cho từng bộ: dataset, sample_id, split, wav, ref_text, audio_s."""
import csv
import json
import random
import sys
from pathlib import Path

import soundfile as sf

EXP = Path(__file__).resolve().parents[1]
A = Path("/home/ptpm/thesis_transfer/Phase18B_Experiment_Assets")
PD = A / "Public_Datasets"
OUT = EXP / "manifests"
SEED = 20261129


def w(name, rows):
    with open(OUT / f"{name}.jsonl", "w", encoding="utf-8") as fh:
        for r in rows:
            r["audio_s"] = round(sf.info(r["wav"]).duration, 3)
            fh.write(json.dumps(r, ensure_ascii=False) + "\n")
    print(name, len(rows), round(sum(r["audio_s"] for r in rows) / 60, 2), "min")


P = Path("/home/ptpm/thesis_transfer/data_prepared/A01")
w("A01_tune", [dict(dataset="A01", sample_id="A01_0_312.724", split="tune", wav=str(P / "A01_tune_0_312.724.wav"),
                    ref=(P / "A01_tune.ref.txt").read_text(encoding="utf-8"))])
w("A01_test", [dict(dataset="A01", sample_id="A01_312.724_900", split="test", wav=str(P / "A01_test_312.724_900.wav"),
                    ref=(P / "A01_test.ref.txt").read_text(encoding="utf-8"))])
w("B06B07", [dict(dataset=g, sample_id=s, split="test", wav=str(PD / "processed" / g / f"{s}.wav"),
                  ref="\n".join(x["text"] for x in json.load(open(PD / "references" / g / f"{s}.timestamps.json"))["segments"]))
             for g, s in (("B06", "viet_3"), ("B07", "viet_1"))])
b09 = sorted(p.stem for p in (PD / "processed" / "B09").glob("*.wav"))
w("B09", [dict(dataset="B09", sample_id=s, split="test", wav=str(PD / "processed" / "B09" / f"{s}.wav"),
               ref=(PD / "references" / "B09" / f"{s}.original.txt").read_text(encoding="utf-8").strip()) for s in b09])
w("C", [dict(dataset="C", sample_id=c, split="test", wav=str(PD / "functional_fixtures" / c / f"{c}.wav"),
             ref=(PD / "references" / c / f"{c}.original.txt").read_text(encoding="utf-8").strip()) for c in
        ("C01", "C02", "C03", "C04", "C05")])
F = Path("/home/ptpm/thesis_transfer/data_fleurs")
T = Path("/home/ptpm/thesis_transfer/datasets_dl/google__fleurs/data/vi_vn")
for split, tag in (("dev", "tune"), ("test", "test")):
    rows = []
    for line in open(T / f"{split}.tsv", encoding="utf-8"):
        c = line.rstrip("\n").split("\t")
        rows.append(dict(dataset="FLEURS", sample_id=c[1].removesuffix(".wav"), split=tag, wav=str(F / split / c[1]),
                         ref=c[2], fleurs_id=c[0]))
    w(f"FLEURS_{split}", rows)

V = Path("/home/ptpm/thesis_transfer/data_vivos/vivos")
if V.exists():
    def vivos(split):
        out = []
        for line in open(V / split / "prompts.txt", encoding="utf-8"):
            uid, txt = line.strip().split(" ", 1)
            spk = uid.split("_")[0]
            out.append(dict(dataset="VIVOS", sample_id=uid, wav=str(V / split / "waves" / spk / f"{uid}.wav"), ref=txt))
        return out
    test = vivos("test")
    for r in test:
        r["split"] = "test"
    w("VIVOS_test", test)
    train = vivos("train")
    k = round(0.2 * len(test))  # 152 = 20% cỡ tập test, lấy từ train để giữ nguyên 760 câu test
    pick = sorted(random.Random(SEED).sample(range(len(train)), k))
    tune = [train[i] for i in pick]
    for r in tune:
        r["split"] = "tune"
    w("VIVOS_tune", tune)
