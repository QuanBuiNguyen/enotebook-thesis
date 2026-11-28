# Hiện trạng hệ thống

**Survey timestamp (UTC):** 2026-09-13T18:11:48Z  
**Survey host:** PTPM-V486 (`192.168.200.35`) — Cursor chạy trực tiếp trên server production.  
**Evidence classes:** CODE-CONFIRMED / RUNTIME-CONFIRMED / DOCUMENT-ONLY

---

## 1. Snapshot

| Field | Value | Evidence class |
|-------|-------|----------------|
| Project | E-Notebook / `cohere_streaming_web` | RUNTIME-CONFIRMED |
| Repository root | `/mnt/usb/huong/cohere_streaming_web` | RUNTIME-CONFIRMED |
| Git remote | `git@github.com:ASR-v-v-n/cohere_streaming_web.git` | CODE-CONFIRMED |
| Branch | `master` (tracks `origin/master`) | CODE-CONFIRMED |
| HEAD | `5b2574b4921f2c5c82e8f5ffc969c38774799213` | CODE-CONFIRMED |
| Working tree | clean tracked files; untracked: `.hf-cache/`, `certs/`, `models/` | CODE-CONFIRMED |
| Alternate clone | `/home/phudu/cohere_streaming_web` at `1353e0b…` (**khác HEAD production**) | OBSERVED |
| Server | `192.168.200.35` / hostname `PTPM-V486` | RUNTIME-CONFIRMED |
| OS | Ubuntu 20.04.6 LTS, kernel 5.15.0-139-generic | RUNTIME-CONFIRMED |
| CPU | Intel Core i7-14700K, 28 logical CPUs | RUNTIME-CONFIRMED |
| RAM | 31 GiB | RUNTIME-CONFIRMED |
| GPU | NVIDIA GeForce RTX 4090 24 GB, driver 580.126.09, CUDA 13.0 | RUNTIME-CONFIRMED |
| GPU process | `/opt/venv/bin/python3` ≈ **4768 MiB** VRAM (ASR container) | RUNTIME-CONFIRMED |
| Deployment | Docker Compose project `cohere_streaming_web` from `/mnt/usb/huong/cohere_streaming_web/docker-compose.yml` | RUNTIME-CONFIRMED |
| Web | `https://192.168.200.35:8443` → HTTP 200 | RUNTIME-CONFIRMED |

**Images (RUNTIME-CONFIRMED):**

| Container | Image | Status |
|-----------|-------|--------|
| `enotebook-https` | `nginx:1.27-alpine` | Up, restart=unless-stopped |
| `enotebook-backend` | `enotebook-backend:v3.0.0` | Up |
| `cohere-asr-v2` | `cohere-asr:v2.0.0` | Up (**healthy**) |
| `enotebook-translation` | `enotebook-translation:v1.0.0` | Up (**healthy**) |
| `enotebook-chroma` | `chromadb/chroma:1.4.0` | Up (internal only) |

---

## 2. Kiến trúc thực tế

```mermaid
flowchart TB
  Browser["Browser HTMX + Alpine + AudioWorklet"]
  Nginx["Nginx TLS :8443"]
  Go["Go Fiber backend :8080"]
  SQLite[("SQLite enotebook.db")]
  ASR["Python FastAPI ASR :2001"]
  Chroma["ChromaDB :8000 internal"]
  NLLB["Translation NLLB :2002"]
  AI["External OpenAI-compatible LLM"]
  GPU["RTX 4090 CUDA"]

  Browser -->|HTTPS/WSS| Nginx --> Go
  Go --> SQLite
  Go -->|HTTP+WS relay| ASR
  Go -->|HTTP| NLLB
  Go -->|HTTP| AI
  Go -->|HTTP Chroma v2| Chroma
  ASR --> GPU
  ASR --> Chroma
  ASR -->|eager load| Cohere["CohereLabs/cohere-transcribe-03-2026"]
  ASR -->|eager load| Gip["Gipformer-65M sherpa-onnx"]
```

---

## 3. Thành phần đang chạy

| Service | Port host | Role | Health |
|---------|-----------|------|--------|
| Nginx HTTPS | 8443 | TLS reverse proxy + WS upgrade | HTTP 200 `/` |
| Go backend | 8080 | Auth, meetings, WS proxy, AI, persistence | `{"status":"ok"}` |
| Cohere ASR | 2001 | Realtime WS `/asr`, file/async STT | healthy; model Cohere |
| Translation | 2002 | NLLB translate (+ OCR path) | healthy; **onnx-int8 fails → torch fallback** |
| ChromaDB | **not published** | Speaker embedding store | running; port 8000 container-only |

---

## 4. Pipeline voice-to-text thực tế

1. Browser `getUserMedia` → `AudioContext(16000)` → AudioWorklet mono downmix → PCM Int16.  
2. Binary WS frame to Go `/api/ws/transcribe?token=…` = `[u32 metaLen][JSON][PCM]`.  
3. Go injects ASR config flags, relays to Python `ws://cohere-asr:2001/asr`.  
4. Python: decode/resample → optional WebRTC enhance → Silero VAD chunking → **Cohere ASR** (dual_* forced to cohere on realtime) → streaming dedup → light VN postprocess → TokenCommitter → optional StreamingDiarization → JSON lines.  
5. Go persists finalized transcript to SQLite; UI renders bubbles.

**CRITICAL (CODE + RUNTIME):** Realtime **không** chạy dual Cohere+Gipformer song song. Gipformer **được load** lúc startup (log xác nhận) nhưng realtime ép strategy `dual_*` → `cohere`. Dual đầy đủ chủ yếu trên **file** transcription.

---

## 5. Các tính năng đã xác nhận

| Feature | Status |
|---------|--------|
| HTTPS self-signed + Nginx WS proxy | RUNTIME-CONFIRMED |
| JWT login / RBAC admin|member | CODE + RUNTIME (401 without token; login 200 in nginx logs) |
| Meeting CRUD + HTMX UI | CODE + RUNTIME (dashboard/table hits) |
| Realtime transcription WS path | CODE; historical sessions in ASR logs |
| File + async file transcription | CODE; task logs in ASR |
| Cohere model on CUDA | RUNTIME-CONFIRMED |
| Gipformer model files + eager load | RUNTIME-CONFIRMED |
| Silero VAD | RUNTIME-CONFIRMED (lazy on session) |
| Streaming dedup (when enabled) | CODE; session logs `use_dedup=True` |
| Translation service up | RUNTIME-CONFIRMED |
| AI summaries persisted | RUNTIME DB: 5 `meeting_ai_summaries` rows |
| Speaker profiles/embeddings in SQLite | RUNTIME DB counts |
| Chroma container running | RUNTIME-CONFIRMED |

---

## 6. Các tính năng chưa xác nhận / partial

| Item | Notes |
|------|-------|
| Dual-model **realtime concurrent** | Code forces single Cohere |
| Diarization on live sessions | Code exists; historical logs often `use_diarization=False`; DB has mixed flags |
| Chroma **query activity** in current boot | Container up; **0** Chroma/SpeakerMemory hits in current log grep |
| TEN VAD | Module exists; not wired into realtime; form field unused |
| Grafana / Prometheus | Dashboard JSON present; metrics Prometheus **not exposed** |
| Benchmark numbers in thesis | DOCUMENT-ONLY; no raw result files found |
| `MAX_SESSIONS=50` compose | ASR runtime `max_sessions=12` hardcoded |
| Translation onnx-int8 | Config claims onnx-int8; logs show torch fallback |

---

## 7. Design vs reality nổi bật

1. Design: dual-model realtime → Reality: **forced Cohere** on streaming.  
2. Design: 50–80 sessions / GPU → Reality: SessionManager **12**; compose env 50 unused.  
3. Design: RTX 3060 measurement in thesis docs → Reality server: **RTX 4090**.  
4. Design: NLLB onnx-int8 → Reality: **fallback torch** every boot.  
5. Design: Grafana metrics → Reality: JSON only, no Prometheus exporter.  
6. Design claim P95 380 ms / 0.43% WER → Reality: **no raw reproducible artifacts** located.

---

## 8. Tình trạng hệ thống hiện tại

Hệ thống **đang vận hành** trên LAN: UI HTTPS, backend, ASR GPU, translation CPU, Chroma internal. Uptime containers ≈ 15–20 phút tại thời điểm khảo sát (host reboot gần đây). Không quan sát OOM/restart loop trong log tail hiện tại.

---

## 9. Những nội dung có thể sử dụng cho đồ án

- Kiến trúc đa dịch vụ Docker + sơ đồ luồng thực tế (có bằng chứng container/port/health).  
- Pipeline streaming chi tiết với citation file/symbol.  
- Inventory model ML và phân biệt load vs active path.  
- API/Data model từ route registration + SQLite schema.  
- Gap analysis design↔code↔runtime (giá trị khoa học cao hơn “claim đẹp”).  
- Bộ test unit hiện có trong `tests/` (có thể mô tả phương pháp; chưa thay cho benchmark đo lại).

---

## 10. Những kết luận CHƯA được phép đưa vào đồ án vì thiếu bằng chứng

- “P95 ≈ 380 ms / P50 ≈ 200 ms / P99 ≈ 580 ms” trên cấu hình hiện tại.  
- “Error rate ≈ 0.43%” / WER cụ thể trên dataset nội bộ (không tìm thấy raw result).  
- “Memory/session ≈ 394 MB” / “RTF ≈ 0.04x” / “50–80 sessions/GPU”.  
- “Realtime dual-model Cohere+Gipformer đang chạy production”.  
- “Grafana đang giám sát latency/error rate”.  
- “TEN VAD đang dùng trong production realtime”.  
- Mọi số liệu gắn RTX 3060 nếu không đo lại trên RTX 4090 / không đính kèm raw log.
