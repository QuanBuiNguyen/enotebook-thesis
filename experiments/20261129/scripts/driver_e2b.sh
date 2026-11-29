#!/bin/bash
# E2 giai đoạn 2: đổi từng tham số quanh id14, chạy SAU khi driver E2a/E1 kết thúc (một tác vụ một lúc).
set -a; . /root/.enb_api.env; set +a
cd /home/ptpm/thesis_transfer/thesis_experiments_20261129
V=/home/ptpm/thesis_transfer/venv/bin/python
while kill -0 $(cat logs/driver_e2a_e1.pid) 2>/dev/null; do sleep 10; done
for p in 15 16 17 18 19; do
  for m in A01_tune VIVOS_tune FLEURS_dev; do
    echo "$(date -Is) E2b preset=$p $m"; $V scripts/run_batch.py --manifest manifests/$m.jsonl --preset $p --exp E2 --prefix E2_p$p
  done
done
echo "$(date -Is) DONE"
