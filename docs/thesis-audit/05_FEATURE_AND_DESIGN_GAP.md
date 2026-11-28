# Feature & Design Gap Matrix

Status vocabulary (only):  
`RUNTIME-CONFIRMED` | `IMPLEMENTED-NOT-RUNTIME-VERIFIED` | `PARTIAL` | `DESIGN-ONLY` | `DEAD/LEGACY` | `NOT-FOUND` | `BROKEN`

---

## Master matrix

| Feature | Design claim | Code status | Runtime status | Evidence | Gap | Thesis implication |
|---------|--------------|-------------|----------------|----------|-----|--------------------|
| Realtime transcription | Core | IMPLEMENTED | RUNTIME-CONFIRMED (path+historical sessions) | WS code; ASR logs; nginx UI | — | Safe to describe architecture |
| File transcription | Core | IMPLEMENTED | PARTIAL (task logs historically) | `/transcribe_file*` | Need controlled demo run for thesis screenshots | Demo evidence |
| Async file transcription | Core | IMPLEMENTED | PARTIAL | workers+tasks API | same | |
| VAD Silero | Default | IMPLEMENTED | RUNTIME-CONFIRMED | Silero load log | — | OK |
| VAD TEN | Alternative | DEAD/LEGACY | NOT-FOUND in path | `ten_vad.py`; form unused | Design overclaims TEN | Do not claim production TEN |
| Dual-model realtime | Cohere+Gipformer | PARTIAL (forced cohere) | BROKEN vs design | `realtime_adapter.py` 128–137 | Major mismatch | Must state single-model realtime |
| Gipformer loaded | Yes | IMPLEMENTED | RUNTIME-CONFIRMED | load log + ONNX files | Loaded ≠ used in realtime | Distinguish load vs inference |
| Dual-model file | Yes | IMPLEMENTED | IMPLEMENTED-NOT-RUNTIME-VERIFIED | DualModelEngine | Re-verify with logged strategy | Experimental chapter |
| Dedup streaming | Yes | IMPLEMENTED | RUNTIME-CONFIRMED sessions | logs use_dedup=True | Flag can disable | OK with config note |
| Token commitment | Yes | IMPLEMENTED | IMPLEMENTED-NOT-RUNTIME-VERIFIED | `token_committer.py` | No metric proof | Describe algorithm, measure later |
| Diarization PyAnnote | On | IMPLEMENTED | PARTIAL | lazy load historically; many sessions False | Config/default inconsistency | Qualify “optional / config-dependent” |
| Speaker memory Chroma | Yes | IMPLEMENTED | PARTIAL | chroma up; embeddings in SQLite; query quiet | Activity unproven this boot | Architecture yes; efficacy rerun |
| Noise enhancement WebRTC | Yes | IMPLEMENTED | PARTIAL | default often false | Same flag ≠ spectral gating file | Clarify dual mechanisms |
| VN postprocess | Yes | IMPLEMENTED | PARTIAL/RUNTIME file Tourmii | logs + `text_postprocess.py` | Streaming uses lighter path | Split light vs heavy |
| Meeting management | Yes | IMPLEMENTED | RUNTIME-CONFIRMED | DB 6 meetings; UI hits | — | OK |
| Transcript persistence | Yes | IMPLEMENTED | RUNTIME-CONFIRMED | transcripts=6 | — | OK |
| Notes | Yes | IMPLEMENTED | RUNTIME-CONFIRMED | notes=2 | — | OK |
| AI summary | Yes | IMPLEMENTED | RUNTIME-CONFIRMED rows | summaries=5 | Quality NOT VERIFIED | Usable existence ≠ quality eval |
| Action items | Yes | IMPLEMENTED | PARTIAL | API+summary JSON | — | Demo with sample |
| Translation NLLB | Yes | IMPLEMENTED | RUNTIME-CONFIRMED up; **onnx broken** | health+logs | Backend mismatch | Disclose torch fallback |
| ASR presets | Yes | IMPLEMENTED | RUNTIME-CONFIRMED | 6 configs | dual flags inert when use_dual=0 | |
| AI provider config | Yes | IMPLEMENTED | RUNTIME-CONFIRMED | 1 provider row | secrets present | Don’t publish keys |
| Admin users / orgs | Yes | IMPLEMENTED | RUNTIME-CONFIRMED | 2 users / 1 org | — | OK |
| JWT auth | Yes | IMPLEMENTED | RUNTIME-CONFIRMED | 401/login 200 | — | OK |
| HTTPS | Yes | IMPLEMENTED | RUNTIME-CONFIRMED | self-signed | Browser trust warning | Note self-signed |
| Metrics ASR JSON | Basic | IMPLEMENTED | RUNTIME-CONFIRMED | `/metrics` | Not Prometheus | Don’t claim Grafana live |
| Grafana | Monitoring | DESIGN-ONLY / PARTIAL JSON | NOT-FOUND live | `monitoring/grafana-dashboard.json` | Metrics names missing | Design-only |
| Feature flags | Rollout | PARTIAL enforce | RUNTIME flags listed | feature_flags.py | Several flags unused | Honest enforcement table |
| Correction / active learning | Pipeline | PARTIAL | PARTIAL | corrections=1; export deferred | STATUS.md deferred | Limited evidence |
| Export DOCX | Yes | IMPLEMENTED | IMPLEMENTED-NOT-RUNTIME-VERIFIED | handler | — | Demo |
| Kubernetes | Deploy option | DEAD/LEGACY yaml | NOT-FOUND running | `k8s/deployment-v2.yaml` | Compose is actual | Don’t claim K8s prod |
| Capacity 50–80 sessions | Claim | CONTRADICTED | SessionManager **12** | session_manager_v2.py | Compose MAX_SESSIONS unused | Must correct capacity claim |

---

## Các bất nhất quan trọng

1. **Realtime dual-model:** tài liệu/STATUS nói dual realtime OK; code ép `dual_*`→`cohere`.  
2. **MAX_SESSIONS:** compose 50 vs code default **12**.  
3. **Translation backend:** health `onnx-int8` vs log torch fallback.  
4. **Hardware in thesis:** RTX 3060 claimed measurements vs production **RTX 4090**.  
5. **Benchmark numbers:** present in README/thesis; **no raw result artifacts** in repo.  
6. **TEN VAD:** documented alternative; not in realtime path.  
7. **Grafana:** JSON references Prometheus metrics ASR does not expose.  
8. **USE_DIARIZATION / MODEL_NAME env:** set in compose; argparse may not bind them (CLI defaults dominate).  
9. **STATUS.md Dual realtime ⚠️ “Chạy realtime OK”** overstates concurrent dual inference.

---

## Legacy / dead code

| Item | Path | Note |
|------|------|------|
| TEN VAD selection | `ten_vad.py` + file form | Not passed into engine |
| `web/live_transcription.html` | demo | Not Fiber production UI |
| `k8s/deployment-v2.yaml` | unused on this host | |
| Grafana dashboard | metrics absent | |
| Correction dataset export route | commented in `main.go` | |
| `/home/phudu/cohere_streaming_web` | older HEAD | risk of surveying wrong tree |

---

## Design-only features

- Custom vocabulary / hotwords as production feature (research docs; STATUS marks ❌).  
- ChunkFormer / Nemotron (research).  
- Prometheus/Grafana operational monitoring.  
- Multi-GPU scaling claims.  
- Concurrent dual realtime merge quality.

---

## Runtime-only differences

- Host GPU class (4090) ≠ thesis measurement GPU (3060).  
- Translation actually torch after onnx failure.  
- ASR process holds ~4.7 GiB VRAM idle-ish with models loaded.  
- Host ports 8080/2001/2002 exposed beyond nginx.
