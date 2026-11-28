# Test & Benchmark Evidence Audit

**Rule:** Documentation numbers ≠ experimental evidence unless raw results + method + hardware + SHA exist.

---

## 1. Existing tests (inventory)

### Python unit/integration (`tests/`)

| File | Focus |
|------|-------|
| `test_chunk_builder.py` | VAD chunking |
| `test_deduplication.py`, `test_dedup_normalize.py` | Dedup |
| `test_token_committer.py` | Commitment |
| `test_realtime_transcriber.py` | Realtime pipeline units |
| `test_streaming_*.py` | session/processor/diarization/vad/config |
| `test_transcription_engine.py` | Engine |
| `test_feature_flags.py` | Flags |
| `test_session_manager_v2.py` | Sessions |
| `test_speaker_*.py` | Memory/split/growth |
| `test_ws_handler.py` | WS helpers |
| `test_noise_gain.py` | Enhancement |
| `test_file_api_isolation.py` | File API |
| `test_integration.py` | Integration |
| `test_metrics.py` | Metrics helpers |
| `test_ab_testing.py` | A/B |
| `test_baseline.py` | Baseline |
| `test_dataset_runner.py` | Dataset runner |
| `test_load_testing.py` | Load (script; not run in this audit) |
| `test_realtime_config_validate.py` | Config validation |
| `verify_bubble_*.js` | UI bubble logic |

### Go tests (`backend/internal/...*_test.go`)

Auth, AI, ASR-related helpers, meeting, merge segments, speaker memory, templates render, translation client, corrections, etc.

**This survey did not execute the test suites** (read-only; avoid heavy GPU load).

---

## 2. Benchmark scripts

| Script | Claimed purpose |
|--------|-----------------|
| `tests/benchmark_realtime_simple.py` | Realtime latency / memory |
| `tests/benchmark_baseline.py` | Baseline |
| `tests/benchmark_configs.py` | Config sweeps |
| `tests/benchmark_history.py` | History |
| `tests/profile_realtime.py` | Profiling |
| `tests/parameter_tuner.py` | Tuning |
| `tests/compare_wer_cer.py` | WER/CER |
| `tests/compare_to_ground_truth.py` | GT compare |
| `scripts/asr_benchmark.py` | Manifest WER/CER/latency/RTF |

---

## 3. Datasets / raw results

| Asset | Status |
|-------|--------|
| Checked-in raw JSON/CSV result files for P95/WER claims | **NOT FOUND** in repo (excluding HF cache) |
| Ground-truth audio corpus path | **NOT VERIFIED** / not packaged in tree surveyed |
| `logs/` directory | present; not a structured benchmark archive |

---

## 4. Documented performance claims — evidence level

Evidence levels:  
**A** raw+reproducible · **B** result file incomplete method · **C** documentation-only · **D** contradicted by code/runtime

| Metric | Claimed value | Evidence source | Level | Reproducible? | Current validity | Need rerun? |
|--------|---------------|-----------------|-------|---------------|------------------|-------------|
| Latency P50 | ~200 ms | thesis / README / cites `benchmark_realtime_simple.py` | **C** | No raw | Unknown on RTX 4090 / HEAD `5b2574b` | **YES** |
| Latency P95 | ~380 ms | same | **C** | No raw | Unknown | **YES** |
| Latency P99 | ~580 ms | same | **C** | No raw | Unknown | **YES** |
| Error rate / WER | ~0.43% | thesis cites `asr_benchmark.py` + compare scripts | **C** | No raw + dataset missing | Unknown; also ambiguous “error rate” vs WER | **YES** |
| Memory/session | ~394 MB (peak ~450) | thesis | **C** | No raw | `/metrics` shows ~3016 MB process RSS — **not same metric** | **YES** |
| RTF | ~0.04x | thesis | **C** | No raw | Unknown (offline vs streaming confusion risk) | **YES** |
| Sessions/GPU | 50–80 | thesis estimate from 394MB on 32GB | **D** vs runtime | N/A | SessionManager **max=12**; GPU is 24GB 4090 | **YES** (measure concurrency) |
| Hardware for claims | RTX 3060 (thesis Ch.1) | docs | **C** | — | Production is **RTX 4090** | Must restate hardware |

---

## 5. Reproducibility checklist (currently missing)

For any future claim to reach level **A**, capture:

- Git SHA  
- Container image IDs  
- Host GPU/driver/CUDA  
- Model IDs + revisions  
- ASR config JSON (flags, chunk, VAD)  
- Dataset name, clip count, language  
- Exact command lines  
- Raw CSV/JSON outputs  
- Aggregation notebook/script version  

---

## 6. Kế hoạch thực nghiệm cho đồ án (CHƯA CHẠY)

Đề xuất tối thiểu (P1):

1. **WER/CER** offline file path on fixed Vietnamese meeting set (with/without postprocess; Cohere vs dual file).  
2. **Realtime latency** P50/P95/P99: speech onset / chunk ready → first committed text (define one definition and stick to it).  
3. **RTF** offline file transcription wall time / audio duration.  
4. **GPU memory**: idle loaded models; +N concurrent realtime sessions (N=1,2,4,8,12).  
5. **CPU/RAM** host + container `docker stats`.  
6. **File transcription time** vs duration tiers (1/5/15/30 min).  
7. **Concurrency ceiling** until SessionManager rejects or latency SLO breaks.  
8. **Diarization** DER/JER if labeled multi-speaker set exists; else qualitative only.  
9. **Noise conditions** clean / office / overlapping speech.  
10. **Ablations:** VAD on/off, dedup on/off, diarization on/off, enhancement on/off.

**Do not invent numbers.** Attach raw outputs under e.g. `docs/thesis-audit/results/` in a later phase.

---

## 7. What may be stated now

- Benchmark **harnesses exist** in-repo (CODE-CONFIRMED).  
- Historical claims appear in `docs/thesis/*`, `README.md`, research HTML.  
- **No** level-A evidence located for the headline numeric claims on current HEAD/hardware.
