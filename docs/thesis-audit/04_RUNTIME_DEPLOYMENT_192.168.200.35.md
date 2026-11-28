# Runtime Deployment — 192.168.200.35

**Survey timestamp:** 2026-09-13T18:11:48Z (UTC) / 2026-09-14 ~01:11 +07  
**Access:** OBSERVED on-host (Cursor on production server)  
Legend: **OBSERVED** | **INFERRED** | **NOT VERIFIED**

---

## 1. Host

| Item | Value | Class |
|------|-------|-------|
| Hostname | PTPM-V486 | OBSERVED |
| IP | 192.168.200.35/24 (eno2); Tailscale 100.86.99.124 | OBSERVED |
| OS | Ubuntu 20.04.6 LTS (Focal) | OBSERVED |
| Kernel | 5.15.0-139-generic x86_64 | OBSERVED |
| Uptime at survey | ~16 minutes (recent reboot) | OBSERVED |
| Timezone | Asia/Ho_Chi_Minh (+07) | OBSERVED |
| CPU | Intel Core i7-14700K, 28 CPUs | OBSERVED |
| RAM | 31 GiB (≈7.4 GiB used) | OBSERVED |
| Disk `/` | 916G NVMe, ~77% used | OBSERVED |
| Disk `/mnt/usb` | 916G, project root | OBSERVED |

---

## 2. GPU

| Item | Value | Class |
|------|-------|-------|
| GPU | NVIDIA GeForce RTX 4090 | OBSERVED |
| VRAM | 24564 MiB total; ~4778 MiB used | OBSERVED |
| Driver | 580.126.09 | OBSERVED |
| CUDA (nvidia-smi) | 13.0 | OBSERVED |
| Container CUDA image | 13.0.0 | OBSERVED |
| Process | PID in container python3 ASR | OBSERVED |

---

## 3. Docker

| Item | Value |
|------|-------|
| Docker Engine | 28.1.1 |
| Compose plugin (CLI) | v2.3.3 (container label reports compose 2.35.1) |
| Project | `cohere_streaming_web` |
| Compose file | `/mnt/usb/huong/cohere_streaming_web/docker-compose.yml` |
| Restart policy | `unless-stopped` all services |

### Containers

| Name | Image | Ports | Health | Mem (stats) |
|------|-------|-------|--------|-------------|
| enotebook-https | nginx:1.27-alpine | 0.0.0.0:8443→8443 | n/a | ~4.5 MiB |
| enotebook-backend | enotebook-backend:v3.0.0 | 0.0.0.0:8080→8080 | n/a | ~15.6 MiB |
| cohere-asr-v2 | cohere-asr:v2.0.0 | 0.0.0.0:2001→2001 | healthy | ~2.54 GiB |
| enotebook-translation | enotebook-translation:v1.0.0 | 0.0.0.0:2002→2002 | healthy | ~1.16 GiB |
| enotebook-chroma | chromadb/chroma:1.4.0 | **no host publish** | n/a | ~12 MiB |

### Image IDs
- `cohere-asr:v2.0.0` → `sha256:34c7c5be161e…` created 2026-08-29  
- `enotebook-backend:v3.0.0` → `sha256:fa50b9e2f238…` created 2026-08-29  
- `enotebook-translation:v1.0.0` → `sha256:b066f3745e69…` created 2026-08-25  

---

## 4. Volumes / binds

| Mount | Destination | Notes |
|-------|-------------|-------|
| volume `backend-data` | `/app/data` | `enotebook.db` |
| volume `backend-uploads` | `/app/uploads` | uploads |
| volume `asr-logs` | `/app/logs` | |
| volume `asr-transcripts` | `/app/transcripts` | |
| volume `chroma-data` | `/data` (chroma + shared ref) | |
| bind `./.hf-cache` | `/root/.cache/huggingface` | ASR + translation |
| bind `./models/gipformer-65m` | `/models/gipformer-65m` | OBSERVED ONNX files |
| bind `./certs` | `/etc/nginx/certs` | |
| bind `./deploy/nginx/enotebook-https.conf` | `/etc/nginx/nginx.conf` | |

---

## 5. Network / ports

| Port | Listener | Exposure risk |
|------|----------|---------------|
| 8443 | nginx HTTPS | intentional public LAN |
| 8080 | Go backend | **host-published** (bypass nginx possible) |
| 2001 | ASR | **host-published** (health/metrics open) |
| 2002 | Translation | **host-published** |
| 8000 | Chroma | container-only (good) |

`ss -lntp` confirmed 8443/8080/2001/2002 listening; 8000 not on host.

---

## 6. Nginx / TLS

| Item | Value | Class |
|------|-------|-------|
| Listen | 8443 ssl | OBSERVED |
| Protocols | TLSv1.2 TLSv1.3 | OBSERVED config |
| Upstream | `http://enotebook-backend:8080` | OBSERVED |
| WS | `Upgrade` / `Connection` map; timeouts 3600s | OBSERVED |
| Body size | `client_max_body_size 200m` | OBSERVED |
| Cert CN | `192.168.200.35` self-signed | OBSERVED |
| Validity | 2026-07-15 → 2028-10-17 | OBSERVED |
| Private key | present on disk — **content not read** | |

---

## 7. Runtime environment variable **names**

Secrets redacted; only names / non-secret values.

### Backend (present)
`PORT`, `SERVER_HOST`, `DATABASE_PATH`, `UPLOAD_DIR`, `MAX_UPLOAD_MB`, `UPLOAD_RATE_LIMIT`, `STT_SERVICE_URL`, `JWT_SECRET=<REDACTED>`, `ALLOWED_ORIGINS`, `AI_BASE_URL`, `AI_API_KEY=<REDACTED>`, `AI_MODEL`, `CHROMA_URL`, `TRANSLATION_SERVICE_URL`, `TRANSLATION_SERVICE_TOKEN=<REDACTED>`

### ASR (present)
`FEATURE_USE_NEW_REALTIME=true`, `FEATURE_USE_NEW_REALTIME_PERCENTAGE=100`, `ADMIN_TOKEN=<REDACTED>`, `JWT_SECRET=<REDACTED>`, `HF_TOKEN=<REDACTED>`, `MODEL_NAME=CohereLabs/cohere-transcribe-03-2026`, `LANGUAGE=vi`, `DEVICE=cuda`, `MAX_SESSIONS=50` (**not applied by SessionManager default 12**), `MIN_CHUNK_SIZE`, `VAD_THRESHOLD`, `SESSION_TIMEOUT`, `WS_TIMEOUT`, `USE_DIARIZATION=true` (**argparse may not read env**), `PYANNOTE_MODEL=pyannote/speaker-diarization-community-1`, `CHROMA_URL`, `CHROMA_HOST`, `CHROMA_PORT`, NVIDIA CUDA vars

### Translation
`MODEL_NAME`, `DEVICE=cpu`, `PORT=2002`, `NLLB_BACKEND=onnx-int8`, `SERVICE_TOKEN=<REDACTED>`

### Host `.env` names present
`BACKEND_PORT`, `HTTPS_PORT`, `ASR_PORT`, `JWT_SECRET`, `ALLOWED_ORIGINS`, `MAX_UPLOAD_MB`, `UPLOAD_RATE_LIMIT`, `ADMIN_TOKEN`, `MODEL_NAME`, `LANGUAGE`, `DEVICE`, `MAX_SESSIONS`, `USE_DIARIZATION`, `HF_TOKEN`

---

## 8. Safe health probes

| Target | Result | Latency (curl total) |
|--------|--------|----------------------|
| `https://127.0.0.1:8443/` HEAD | 200 HTML | ~5.3 ms |
| `http://127.0.0.1:8080/health` | `{"status":"ok","message":"Go backend running"}` | ~0.4 ms |
| `http://127.0.0.1:2001/health` | `{"status":"ok","model":"CohereLabs/cohere-transcribe-03-2026"}` | ~0.7 ms |
| `http://127.0.0.1:2001/metrics` | active_sessions=0, memory_mb≈3016 | OBSERVED |
| `http://127.0.0.1:2002/health` | ready=true, model NLLB, backend field onnx-int8 | OBSERVED |
| `http://127.0.0.1:8080/api/system/stt/health` | **401** | AUTH REQUIRED |

---

## 9. Logs health summary (patterns)

**ASR (this boot):** Cohere loaded CUDA → Gipformer loaded `/models/gipformer-65m` → warmup complete → Application startup complete. Continuous healthchecks OK. flash-attn missing → eager attention.

**ASR (historical same container logs):** PyAnnote loaded on first diarization demand; Silero VAD; Tourmii postprocess on file tasks; sessions often `use_diarization=False`.

**Translation:** Every boot: onnx-int8 export attempt → **ERROR** `torch has no attribute int4` → fallback torch → model loaded (~52–72s).

**Backend:** STT URL `http://cohere-asr:2001`; listening `0.0.0.0:8080`.

**Nginx:** User browser traffic login+dashboard 200; survey HEAD 200.

**Chroma:** Started; persist `/data`; no OTEL.

No OOM / restart-loop pattern observed in sampled tails.

---

## 10. Service dependency graph

```text
nginx → backend → asr (healthy)
               → translation (healthy)
               → chroma
asr → chroma
asr → GPU
translation → HF cache (CPU)
```

Compose `depends_on`: backend waits chroma + translation started + asr healthy.

---

## 11. Repo vs runtime version note

| Location | HEAD |
|----------|------|
| Production compose dir `/mnt/usb/huong/cohere_streaming_web` | `5b2574b…` |
| `/home/phudu/cohere_streaming_web` | `1353e0b…` (**different**) |

Images dated 2026-08-25..29; git HEAD 2026-08-29 — consistent with recent rebuild, but **image contents vs exact file tree not byte-verified**.
