# Gaps & Next Actions (Thesis-Oriented)

Không phải roadmap production chung — ưu tiên **viết luận văn có bằng chứng**.

Complexity: **S** small · **M** medium · **L** large

---

## P0 — cần trước khi viết luận văn (accuracy)

| ID | Description | Why needed | Est. | Acceptance criteria |
|----|-------------|------------|------|---------------------|
| P0-1 | Chuẩn hóa wording realtime: single Cohere; dual forced off | Tránh sai kỹ thuật nghiêm trọng | S | Thesis sections cite `realtime_adapter.py` L128–137; no “dual realtime concurrent” claim |
| P0-2 | Tách “model loaded” vs “model used in path” cho Gipformer | Audit model trung thực | S | Model table with columns Load/Used-realtime/Used-file |
| P0-3 | Ghi rõ hardware đo: RTX 4090 hiện tại vs RTX 3060 trong doc cũ | Không trộn số liệu | S | Every perf table includes GPU model + SHA |
| P0-4 | Gỡ/đánh dấu DOCUMENT-ONLY cho P95/WER/RTF/50–80 | Không đưa số không có raw | S | Claims tagged C or removed pending rerun |
| P0-5 | Ghi SessionManager max_sessions=12 vs compose 50 | Capacity claim | S | Text matches code evidence |
| P0-6 | Translation: disclose onnx-int8 fail → torch | Runtime honesty | S | Deployment chapter matches logs |
| P0-7 | Survey đúng repo path `/mnt/usb/huong/...` không nhầm `/home/phudu` | Version drift | S | Thesis cites HEAD `5b2574b` |

---

## P1 — cần cho thực nghiệm

| ID | Description | Why needed | Est. | Acceptance criteria |
|----|-------------|------------|------|---------------------|
| P1-1 | Tạo dataset tiếng Việt cố định (audio+transcript) có license rõ | WER/CER | M | ≥N clips documented; manifest JSON |
| P1-2 | Chạy `scripts/asr_benchmark.py` trên HEAD+image hiện tại | WER/CER/RTF offline | M | Raw CSV + SHA + GPU in `docs/thesis-audit/results/` |
| P1-3 | Đo latency realtime P50/P95/P99 với định nghĩa thống nhất | Latency chapter | M | Script output + method paragraph |
| P1-4 | Đo memory: idle / per-session / concurrency 1..12 | Capacity | M | Table vs SessionManager limit |
| P1-5 | Ablation VAD/dedup/diarization/postprocess | Contribution analysis | L | One controlled matrix |
| P1-6 | File dual-model vs Cohere-only WER | Justify Gipformer chapter | M | Side-by-side raw results |
| P1-7 | Diarization eval nếu có labeled set | Else mark qualitative | M/L | DER or explicit “no labeled set” |

---

## P2 — nên có để demo đồ án

| ID | Description | Why needed | Est. | Acceptance criteria |
|----|-------------|------------|------|---------------------|
| P2-1 | Demo script: realtime meeting + screenshots | Defense demo | S | Checklist reproducible |
| P2-2 | Demo file upload async + summary | End-to-end story | S | Meeting with summary row |
| P2-3 | Demo translation page | Feature breadth | S | History row without secrets |
| P2-4 | Demo speaker rename/enroll | Diarization UX | M | Profile+embedding counts increase |
| P2-5 | Short architecture poster from audit Mermaid | Presentation | S | Matches RUNTIME diagram |

---

## P3 — hướng phát triển (không bắt buộc implement)

| ID | Description | Why needed | Est. | Acceptance criteria |
|----|-------------|------------|------|---------------------|
| P3-1 | Wire compose env `MAX_SESSIONS`/`MODEL_NAME`/`USE_DIARIZATION` into argparse | Config truth | M | Env changes reflected in logs |
| P3-2 | Fix NLLB onnx-int8 or change health to report actual backend | Ops honesty | M | Health matches runtime backend |
| P3-3 | Enforce or remove unused feature flags | Reduce false claims | M | Flags either gate code or deleted from docs |
| P3-4 | Prometheus metrics matching Grafana JSON **or** delete Grafana claim | Monitoring story | L | Either live scrape or doc “not deployed” |
| P3-5 | Close host publish of 8080/2001/2002 (nginx-only) | Security hardening | M | `ss` shows only 8443 public |
| P3-6 | Re-enable dual realtime experimentally (if thesis wants contribution) | Research novelty | L | New results + flag; do not silently claim |
| P3-7 | TEN VAD integration or remove from design docs | Consistency | M | One VAD story |

---

## Suggested writing order for thesis

1. Current architecture (use `00`, `01`, `04`) — READY.  
2. ASR pipeline truth (`02`) — READY with dual caveat.  
3. API/data (`03`) — READY.  
4. Experiments (`06` plan → new results) — **NOT READY** until P1.  
5. Discussion of gaps (`05`) — READY and valuable.  
6. Future work (`08` P3) — READY as proposals.
