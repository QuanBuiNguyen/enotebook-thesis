#!/bin/bash
# E2 giai đoạn 1 (lưới gating × min_chunk trên tập hiệu chỉnh) rồi E1 (id1 trên tập kiểm thử). Tuần tự.
set -a; . /root/.enb_api.env; set +a
cd /home/ptpm/thesis_transfer/thesis_experiments_20261129
V=/home/ptpm/thesis_transfer/venv/bin/python
for p in 1 10 11 12 13 14; do
  for m in A01_tune VIVOS_tune FLEURS_dev; do
    echo "$(date -Is) E2a preset=$p $m"; $V scripts/run_batch.py --manifest manifests/$m.jsonl --preset $p --exp E2 --prefix E2_p$p
  done
done
echo "$(date -Is) E1 long-form product"
$V scripts/run_batch.py --manifest manifests/A01_test.jsonl --preset 1 --exp E1 --prefix E1_id1 --via product
$V scripts/run_batch.py --manifest manifests/B06B07.jsonl --preset 1 --exp E1 --prefix E1_id1 --via product
for m in B09 VIVOS_test FLEURS_test; do
  echo "$(date -Is) E1 $m"; $V scripts/run_batch.py --manifest manifests/$m.jsonl --preset 1 --exp E1 --prefix E1_id1
done
echo "$(date -Is) E1 equivalence B09 product x10"
$V scripts/run_batch.py --manifest manifests/B09.jsonl --preset 1 --exp E1eq --prefix E1eq_id1_product --via product --limit 10
echo "$(date -Is) DONE"
