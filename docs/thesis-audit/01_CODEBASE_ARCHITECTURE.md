# Codebase Architecture — Current State

**Repo:** `/mnt/usb/huong/cohere_streaming_web`  
**HEAD:** `5b2574b4921f2c5c82e8f5ffc969c38774799213` (`master`)  
**Survey:** 2026-09-13 UTC

---

## 1. Directory map

| Path | Role | Size (approx) |
|------|------|---------------|
| `backend/` | Go Fiber app + embedded/static UI | ~14 MB (+ binary `backend/server`) |
| `server/` | Python FastAPI ASR + translation server sources | ~176 KB |
| `cohere_asr/` | ASR pipeline library | ~292 KB |
| `web/` | Legacy/demo live HTML + worklet | ~48 KB |
| `deploy/nginx/` | HTTPS nginx conf | |
| `docs/` | Design/thesis/research HTML+MD | ~1.4 MB |
| `tests/` | Python/JS unit & benchmark scripts | ~356 KB |
| `scripts/` | Deploy, thesis helpers, asr_benchmark | |
| `models/gipformer-65m/` | ONNX int8 RNNT artifacts (untracked) | ~70 MB |
| `.hf-cache/` | HF model cache (untracked) | ~11 GB |
| `certs/` | Self-signed TLS (untracked) | |
| `k8s/` | Legacy `deployment-v2.yaml` | DESIGN/LEGACY |
| `monitoring/` | `grafana-dashboard.json` without live Prometheus | PARTIAL |
| `utils/` | Python logger helpers | |

---

## 2. Technology stack (CODE-CONFIRMED)

| Layer | Tech | Evidence |
|-------|------|----------|
| Frontend | HTMX, Alpine.js, Chart.js, AudioWorklet, MediaRecorder | `backend/public/index.html`, `static/js/app.js` |
| Backend | Go 1.25, Fiber v2, GORM, glebarez SQLite, JWT | `backend/go.mod`, `cmd/main.go` |
| ASR | Python, FastAPI, Uvicorn, torch/transformers, sherpa-onnx, pyannote, Silero, chromadb | `requirements.txt`, `server/cohere_server.py` |
| Translation | FastAPI NLLB-200 distilled 600M | `server/translation_server.py`, `Dockerfile.translation` |
| Vector DB | ChromaDB 1.4.0 | `docker-compose.yml` |
| Edge | Nginx 1.27 Alpine TLS | `deploy/nginx/enotebook-https.conf` |
| Orchestration | Docker Compose | `docker-compose.yml` |

---

## 3. Frontend

| Item | Detail | Evidence |
|------|--------|----------|
| Entry HTML | `backend/public/index.html` served as static `/` | `main.go` Static |
| JS | `backend/public/static/js/app.js` | |
| Auth | Login POST `/api/login`; JWT in client; WS `?token=` | `app.js` ~792 |
| Mic | `getUserMedia` → `AudioContext({sampleRate:16000})` | `app.js` 674–685 |
| Worklet | `audio-capture-processor` mono downmix | `audio_processor_worklet.js` |
| MediaRecorder | Optional local recording | `app.js` 714–728 |
| WS | `wss://host/api/ws/transcribe?meeting_id&config_id&token` | `app.js` 792 |
| Encoding | Float32 → Int16 PCM; frame `[len][JSON meta][pcm]` | `app.js` 849–860 |
| UI pattern | HTMX partials into `#main-area`; Alpine state | `index.html` |

`web/live_transcription.html` = alternate/demo surface (not the production Fiber UI).

---

## 4. Go backend

| Item | Symbol / path |
|------|----------------|
| Entry | `backend/cmd/main.go` `main()` |
| Framework | Fiber v2 |
| Config | `internal/config/config.go` |
| DB init | `internal/database/db.go` AutoMigrate |
| Auth | `AuthMiddleware`, `RequireRole`, `AuthService` JWT HS256 72h |
| WS handlers | `MeetingHandler.StreamTranscription`, `WatchRoom` |
| STT client | `internal/stt/stt_client.go` |
| Translation | `services/translation_client.go` |
| AI | `services/ai_service.go` OpenAI-compatible chat |
| Speaker memory | `services/speaker_memory_service.go` Chroma v2 + SQLite |

Route registration: `cmd/main.go` ~126–257 (public `/health`, `/api/login`; protected group). Full inventory: see `03_API_DATA_MODEL_CURRENT.md`.

---

## 5. Python ASR

| Item | Detail |
|------|--------|
| Entry | `python3 -m server.cohere_server` (`Dockerfile` CMD) |
| App | `server/cohere_server.py` `app = FastAPI(lifespan=lifespan)` ~L652 |
| Lifespan | Load Cohere, eager Gipformer, warmup, async workers |
| Realtime path | Always `RealtimeTranscriberAdapter` / `RealtimeTranscriber` |
| Feature flags | `server/feature_flags.py` — only `enable_streaming_dedup` strongly enforced on WS |
| Session limit | `SessionManagerV2(max_sessions=12)` default — **not** reading compose `MAX_SESSIONS` |

---

## 6. Database

| Item | Value |
|------|-------|
| Engine | SQLite |
| Path (container) | `/app/data/enotebook.db` (`DATABASE_PATH`) |
| Volume | `cohere_streaming_web_backend-data` |
| ORM | GORM AutoMigrate of models under `backend/internal/models/` |

---

## 7. ChromaDB

| Aspect | Status |
|--------|--------|
| Container | `enotebook-chroma` image `chromadb/chroma:1.4.0` |
| Network | Compose network only; **host port not published** |
| ASR use | `cohere_asr/speaker_memory.py` via `CHROMA_URL` |
| Go use | `SpeakerMemoryService` Chroma v2 HTTP API |
| Runtime activity this boot | NOT VERIFIED (no Chroma query lines in ASR log sample) |

---

## 8. Translation

| Aspect | Detail |
|--------|--------|
| Service | `enotebook-translation` `:2002` |
| Model | `facebook/nllb-200-distilled-600M` |
| Configured backend | `NLLB_BACKEND=onnx-int8` |
| Actual boot | ONNX int8 load fails (`torch` missing `int4`) → **torch fallback** (RUNTIME log) |
| Health JSON | still reports `"backend":"onnx-int8","ready":true` (config echo; misleading) |

---

## 9. External AI

Configured via env `AI_BASE_URL` / `AI_API_KEY` / `AI_MODEL` and per-user `a_iprovider_configs` (1 row in DB). Used for summary, action items, AI transcript correction, optional translate/OCR assist. **Values redacted; presence only.**

---

## 10. Dependencies (selected)

**Python (`requirements.txt`):** fastapi 0.115.9, silero-vad 6.2.1, webrtc-noise-gain 1.3.0, pyannote.audio≥4.0.7, speechbrain 1.1.0, transformers≥5.4, sherpa-onnx 1.13.3, chromadb 1.0.8, …

**Go (`go.mod`):** fiber v2.52.0, gorm, glebarez/sqlite, golang-jwt, gorilla/websocket, …

---

## 11. Entrypoints

```text
Browser static  ← enotebook-backend:8080 (/public)
Go process      ← /app/enotebook-backend
ASR             ← python3 -m server.cohere_server --host 0.0.0.0 --port 2001
Translation     ← translation_server (Dockerfile.translation)
Nginx           ← nginx -c /etc/nginx/nginx.conf listen 8443 ssl
```

---

## 12. Mermaid architecture (implementation)

```mermaid
flowchart LR
  subgraph FE[Frontend]
    HTML[index.html]
    APP[app.js]
    AW[AudioWorklet]
  end
  subgraph BE[Go Fiber]
    API[REST /api]
    WS1[/ws/transcribe]
    WS2[/ws/watch]
    SVC[Services]
    DB[(SQLite)]
  end
  subgraph PY[ASR FastAPI]
    WSasr[/asr]
    RT[RealtimeTranscriber]
    FILE[/transcribe_file*]
  end
  HTML --> APP --> AW
  APP --> API
  APP --> WS1
  WS1 --> WSasr --> RT
  API --> FILE
  SVC --> DB
```

---

## 13. Key file/symbol evidence index

| Claim | Path | Symbol |
|-------|------|--------|
| Fiber entry | `backend/cmd/main.go` | `main` |
| WS proxy | `backend/internal/handlers/meeting_handler.go` | `StreamTranscription` |
| Metadata inject | same ~773–781 | `use_dual_model`, `use_diarization`, … |
| Dual force realtime | `server/realtime_adapter.py` L128–137 | force `dual_*`→`cohere` |
| ASR lifespan | `server/cohere_server.py` L607–649 | `lifespan` |
| Chunk VAD | `cohere_asr/chunk_builder.py` | `StreamingVADChunkBuilder` |
| Dedup | `cohere_asr/deduplication.py` | `StreamingDeduplicator` |
| Token commit | `cohere_asr/token_committer.py` | `TokenCommitter` |
| Diarization | `cohere_asr/streaming_diarization.py` | `StreamingDiarization` |
| VN postprocess | `cohere_asr/text_postprocess.py` | `postprocess_text` |
| Feature flags | `server/feature_flags.py` | `FeatureFlagManager` |
