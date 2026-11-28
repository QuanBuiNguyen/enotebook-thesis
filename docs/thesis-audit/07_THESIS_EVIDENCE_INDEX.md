# Thesis Evidence Index

Mỗi nhận định → nguồn bằng chứng.  
Classes: **CODE-CONFIRMED** · **RUNTIME-CONFIRMED** · **DOCUMENT-ONLY**

---

## Kiến trúc

| Claim | Evidence |
|-------|----------|
| Browser → Nginx:8443 → Go:8080 → ASR:2001 | `deploy/nginx/enotebook-https.conf`; `docker-compose.yml`; `ss`/`docker ps` RUNTIME |
| Chroma internal-only | `docker inspect enotebook-chroma` Ports null; compose no host publish |
| Translation :2002 | compose + health RUNTIME |
| Compose project root | container label `com.docker.compose.project.working_dir=/mnt/usb/huong/cohere_streaming_web` |

---

## Công nghệ

| Claim | Evidence |
|-------|----------|
| Go Fiber backend | `backend/go.mod`; `cmd/main.go` |
| HTMX + Alpine UI | `backend/public/index.html` lines ~8–10 |
| FastAPI ASR | `server/cohere_server.py` `app = FastAPI` |
| SQLite GORM | `internal/database/db.go`; RUNTIME `/app/data/enotebook.db` |
| JWT HS256 72h | `internal/services/auth_service.go` GenerateToken |

---

## ASR

| Claim | Evidence |
|-------|----------|
| Model CohereLabs/cohere-transcribe-03-2026 | RUNTIME `/health`; load logs |
| Device CUDA RTX 4090 | nvidia-smi; ASR log “GPU: NVIDIA GeForce RTX 4090” |
| Gipformer ONNX at `/models/gipformer-65m` | directory listing; log “Gipformer model loaded successfully” |
| Silero VAD | `chunk_builder.py` import; log “Silero VAD loaded” |
| PyAnnote community-1 | `diarization.py` + historical load log |
| sherpa-onnx Gipformer | `gipformer_backend.py`; `requirements.txt` sherpa-onnx |

---

## Realtime

| Claim | Evidence |
|-------|----------|
| Audio 16 kHz PCM Int16 framed WS | `app.js` 683, 849–860 |
| Go injects flags | `meeting_handler.go` ~773–781 |
| Always RealtimeTranscriber path | `cohere_server.py` create_adapter; STATUS/comments |
| Dual realtime forced to Cohere | `server/realtime_adapter.py` L128–137 |
| Dedup used in sessions | ASR log `use_dedup=True` |
| max_sessions=12 | log “SessionManagerV2 initialized: max_sessions=12”; `session_manager_v2.py` default |

---

## Diarization

| Claim | Evidence |
|-------|----------|
| Streaming diarization implemented | `cohere_asr/streaming_diarization.py` |
| Optional per session | metadata `use_diarization`; historical False counts |
| Processor lazy-loads PyAnnote | logs Aug 29 load sequence |
| Auto turn boundary signaling | commits `5bc8c56`, handler side effects CODE |

---

## Data model

| Claim | Evidence |
|-------|----------|
| Tables list + counts | SQLite PRAGMA + COUNT RUNTIME (see 03) |
| Transcript fields text/segments/speakers | `models/transcript.go` + PRAGMA |
| ASR config feature columns | `user_asr_configs` PRAGMA |
| AI summaries exist | COUNT=5 |

---

## Deployment

| Claim | Evidence |
|-------|----------|
| Images/tags/status | `docker ps`, `docker images` |
| TLS self-signed CN IP | `openssl x509 -in certs/enotebook.crt` |
| Health endpoints | curl RUNTIME |
| Env names | `docker inspect` + `.env.example` (values redacted) |
| Git HEAD production | `git rev-parse` in compose dir |

---

## Security

| Claim | Evidence |
|-------|----------|
| Unauthenticated API rejected | curl `/api/meetings` → 401 |
| WS token query supported | middleware + app.js |
| Host-exposed ASR/backend ports | `ss -lntp` |
| Secrets in env | names present; values `<REDACTED>` |
| Self-signed TLS | cert issuer=subject |
| Chroma not on host | OBSERVED |

---

## Performance

| Claim | Evidence |
|-------|----------|
| Process GPU ~4.7 GiB | nvidia-smi |
| ASR RSS ~3.0 GiB in `/metrics` | curl metrics |
| Headline P95/WER/RTF numbers | **DOCUMENT-ONLY** `docs/thesis/*`, `README.md` |
| Scripts exist to measure | `tests/benchmark_realtime_simple.py`, `scripts/asr_benchmark.py` |
| Capacity 50–80 | DOCUMENT-ONLY + **contradicted** by max_sessions=12 |

---

## Git evolution (selected commits)

Useful for “quá trình xây dựng” (from `git log`; messages only):

| Theme | Example commits |
|-------|-----------------|
| Init | `f4e1bb1 init` |
| Diarization / pyannote 4 | `8fffe06`, `c558ecd`, `8921196`, `6660973` |
| Chroma | `606f1f3`, `8921196` |
| VAD / streaming stability | `6fa0c20`, `746662d`, `aa12537` |
| Translation / NLLB | `91f2305`, `5f7bb7d`, `605aa26` |
| UI redesign | `0e1bc34`, `e5ff3ac` |
| Dual/realtime adapter | `99e151e` (realtime_adapter) |
| Thesis docs | `b0a235a` |
| Current HEAD | `5b2574b Update asr_config_handler.go` |

Total commits observed ≈ 279 on branch.
