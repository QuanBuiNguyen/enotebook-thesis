#!/bin/bash
set -a; . /root/.enb_api.env; set +a
cd /home/ptpm/thesis_transfer/thesis_experiments_20261129
V=/home/ptpm/thesis_transfer/venv/bin/python
while kill -0 $(cat logs/driver_e4.pid) 2>/dev/null; do sleep 10; done
$V scripts/e4_score.py $(ls raw/realtime/ | grep -E '^E4_(A01|B06|B07)_id9_r[123]\.json$' | sed 's/\.json$//' | sort)
echo "$(date -Is) E7 start load=$(cut -d' ' -f1-3 /proc/loadavg)"
$V scripts/e7_perf.py
echo "$(date -Is) DONE"
