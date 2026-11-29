#!/bin/bash
# E4: phiên thời gian thực qua WS của trình duyệt, preset id9, commit dc4f4dc. Tuần tự, ghi tải CPU trước mỗi phiên.
set -a; . /root/.enb_api.env; set +a
cd /home/ptpm/thesis_transfer/thesis_experiments_20261129
V=/home/ptpm/thesis_transfer/venv/bin/python
A=/home/ptpm/thesis_transfer/Phase18B_Experiment_Assets
P=$A/Public_Datasets/processed
for spec in "A01 $A/audio/test2_eval_0_900.wav" "B06 $P/B06/viet_3.wav" "B07 $P/B07/viet_1.wav"; do
  set -- $spec
  for r in 1 2 3; do
    rid=E4_${1}_id9_r$r
    [ -f raw/realtime/$rid.json ] && continue
    { date -Is; uptime; top -b -n1 -o %CPU | sed -n 7,17p; nvidia-smi --query-gpu=utilization.gpu,memory.used --format=csv,noheader; } > logs/E4_load_$rid.txt
    echo "$(date -Is) $rid load=$(cut -d' ' -f1-3 /proc/loadavg)"
    $V scripts/rt_client.py --wav $2 --run-id $rid 2>&1 | tail -1
    sleep 5
  done
done
echo "$(date -Is) DONE"
