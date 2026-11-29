#!/bin/bash
# Vòng 3: chạy lại trên bản sửa D3 (commit a685406). Tuần tự, một tác vụ một lúc. Quy tắc chọn và tập hiệu chỉnh không đổi.
set -a; . /root/.enb_api.env; set +a
cd /home/ptpm/thesis_transfer/thesis_experiments_20261129
V=/home/ptpm/thesis_transfer/venv/bin/python
A=/home/ptpm/thesis_transfer/Phase18B_Experiment_Assets
load() { echo "$(date -Is) load=$(cut -d' ' -f1-3 /proc/loadavg) $*"; }
for r in 1 2; do load "E0g r$r"; $V scripts/run_one.py --run-id E0g_A01_id1_r$r --exp E0 --dataset A01 --sample A01_0_900 --split full --wav $A/audio/test2_eval_0_900.wav --ref $A/reference_approved_0_900.txt --preset 1 --repeat $r --via product; done
md5sum hyp/E0f_A01_id1_r1.txt hyp/E0g_A01_id1_r*.txt
load "E1g A01/B06/B07"; $V scripts/run_batch.py --manifest manifests/A01_test.jsonl --preset 1 --exp E1 --prefix E1g_id1 --via product
$V scripts/run_batch.py --manifest manifests/B06B07.jsonl --preset 1 --exp E1 --prefix E1g_id1 --via product
for m in B09 C VIVOS_test FLEURS_test; do load "E1g $m"; $V scripts/run_batch.py --manifest manifests/$m.jsonl --preset 1 --exp E1 --prefix E1g_id1; done
for p in 1 10 11 12 13 14 15 16 17 18 19; do for m in A01_tune VIVOS_tune FLEURS_dev; do
  load "E2g p$p $m"; $V scripts/run_batch.py --manifest manifests/$m.jsonl --preset $p --exp E2 --prefix E2g_p$p
done; done
B=$($V scripts/select_best.py E2g); load "E2g best=$B"
for P in $(printf "%s\n" $B 14 15 17 | awk '!s[$0]++'); do
  load "E2gtest p$P"
  $V scripts/run_batch.py --manifest manifests/A01_test.jsonl --preset $P --exp E2 --prefix E2gtest_p$P --via product
  $V scripts/run_batch.py --manifest manifests/B06B07.jsonl --preset $P --exp E2 --prefix E2gtest_p$P --via product
  for m in B09 C VIVOS_test FLEURS_test; do $V scripts/run_batch.py --manifest manifests/$m.jsonl --preset $P --exp E2 --prefix E2gtest_p$P; done
done
for p in 1 10; do load "E3g clean p$p"; $V scripts/run_batch.py --manifest manifests/E3_clean.jsonl --preset $p --exp E3 --prefix E3g_p${p}_clean --snr clean; done
# E3 nhiễu chỉ chạy nếu văn bản sạch của id1/id10 khác vòng 2 (dc4f4dc)
ND=0; for f in hyp/E3g_p*_clean_*.txt; do o=${f/E3g_/E3f_}; cmp -s "$f" "$o" || { echo "khác: $f"; ND=$((ND+1)); }; done
load "E3g clean khác vòng 2: $ND tệp"
if [ "$ND" -gt 0 ]; then
for p in 1 10; do for n in demand_omeeting white; do for s in 20 10 5; do
  load "E3g p$p $n $s"; $V scripts/run_batch.py --manifest manifests/E3_clean.jsonl --preset $p --exp E3 --prefix E3g_p${p}_${n}_snr$s --snr $s --wav-override-dir /home/ptpm/thesis_transfer/data_prepared/E3/${n}_snr$s
done; done; done
fi
load DONE
