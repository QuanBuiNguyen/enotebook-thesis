#!/bin/bash
# Chạy lại toàn bộ đường tệp trên bản đã sửa D1 (commit dc4f4dc). Tuần tự, một tác vụ một lúc.
set -a; . /root/.enb_api.env; set +a
cd /home/ptpm/thesis_transfer/thesis_experiments_20261129
V=/home/ptpm/thesis_transfer/venv/bin/python
A=/home/ptpm/thesis_transfer/Phase18B_Experiment_Assets
load() { echo "$(date -Is) load=$(cut -d' ' -f1-3 /proc/loadavg) $*"; }
for r in 1 2; do load "E0f r$r"; $V scripts/run_one.py --run-id E0f_A01_id1_r$r --exp E0 --dataset A01 --sample A01_0_900 --split full --wav $A/audio/test2_eval_0_900.wav --ref $A/reference_approved_0_900.txt --preset 1 --repeat $r --via product; done
load "E1f long"; $V scripts/run_batch.py --manifest manifests/A01_test.jsonl --preset 1 --exp E1 --prefix E1f_id1 --via product
$V scripts/run_batch.py --manifest manifests/B06B07.jsonl --preset 1 --exp E1 --prefix E1f_id1 --via product
for m in B09 VIVOS_test FLEURS_test; do load "E1f $m"; $V scripts/run_batch.py --manifest manifests/$m.jsonl --preset 1 --exp E1 --prefix E1f_id1; done
for p in 1 10 11 12 13 14 15 16 17 18 19; do for m in A01_tune VIVOS_tune FLEURS_dev; do
  load "E2f p$p $m"; $V scripts/run_batch.py --manifest manifests/$m.jsonl --preset $p --exp E2 --prefix E2f_p$p
done; done
B=$($V scripts/select_best.py E2f); load "E2f best=$B"
$V scripts/run_batch.py --manifest manifests/A01_test.jsonl --preset $B --exp E2 --prefix E2ftest_p$B --via product
$V scripts/run_batch.py --manifest manifests/B06B07.jsonl --preset $B --exp E2 --prefix E2ftest_p$B --via product
for m in B09 C VIVOS_test FLEURS_test; do load "E2ftest $m"; $V scripts/run_batch.py --manifest manifests/$m.jsonl --preset $B --exp E2 --prefix E2ftest_p$B; done
for p in 1 10; do
  load "E3f clean p$p"; $V scripts/run_batch.py --manifest manifests/E3_clean.jsonl --preset $p --exp E3 --prefix E3f_p${p}_clean --snr clean
  for n in demand_omeeting white; do for s in 20 10 5; do
    load "E3f p$p $n $s"; $V scripts/run_batch.py --manifest manifests/E3_clean.jsonl --preset $p --exp E3 --prefix E3f_p${p}_${n}_snr$s --snr $s --wav-override-dir /home/ptpm/thesis_transfer/data_prepared/E3/${n}_snr$s
  done; done
done
load DONE
