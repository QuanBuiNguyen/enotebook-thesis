#!/bin/bash
# Sau E2b: chọn preset tốt nhất trên tập hiệu chỉnh → chạy trên tập kiểm thử; rồi E3. Tuần tự, một tác vụ một lúc.
set -a; . /root/.enb_api.env; set +a
cd /home/ptpm/thesis_transfer/thesis_experiments_20261129
V=/home/ptpm/thesis_transfer/venv/bin/python
while kill -0 $(cat logs/driver_e2b.pid) 2>/dev/null; do sleep 10; done
B=$($V scripts/select_best.py); echo "$(date -Is) best preset = $B"
$V scripts/run_batch.py --manifest manifests/A01_test.jsonl --preset $B --exp E2 --prefix E2test_p$B --via product
$V scripts/run_batch.py --manifest manifests/B06B07.jsonl --preset $B --exp E2 --prefix E2test_p$B --via product
for m in B09 C VIVOS_test FLEURS_test; do
  echo "$(date -Is) E2test $m"; $V scripts/run_batch.py --manifest manifests/$m.jsonl --preset $B --exp E2 --prefix E2test_p$B
done
for p in 1 10; do
  echo "$(date -Is) E3 clean p$p"; $V scripts/run_batch.py --manifest manifests/E3_clean.jsonl --preset $p --exp E3 --prefix E3_p${p}_clean --snr clean
  for n in demand_omeeting white; do for s in 20 10 5; do
    echo "$(date -Is) E3 p$p $n $s"
    $V scripts/run_batch.py --manifest manifests/E3_clean.jsonl --preset $p --exp E3 --prefix E3_p${p}_${n}_snr$s --snr $s --wav-override-dir /home/ptpm/thesis_transfer/data_prepared/E3/${n}_snr$s
  done; done
done
echo "$(date -Is) DONE"
