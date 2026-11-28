# ASR Pipeline — Current Implementation

**Focus:** microphone → final transcript UI  
**HEAD:** `5b2574b…`  
**Runtime host:** 192.168.200.35 / container `cohere-asr-v2`

Legend: **DESIGNED** | **IMPLEMENTED** | **RUNTIME-CONFIRMED**

---

## 1. End-to-end Mermaid (implementation thực tế)

```mermaid
sequenceDiagram
  participant Mic as Browser Mic
  participant AW as AudioWorklet
  participant App as app.js
  participant Go as Fiber WS proxy
  participant Py as FastAPI /asr
  participant VAD as Silero ChunkBuilder
  participant ASR as Cohere engine
  participant Dedup as StreamingDeduplicator
  participant TC as TokenCommitter
  participant Diar as StreamingDiarization
  participant UI as Transcript UI
  participant DB as SQLite

  Mic->>AW: Float32 frames (mono downmix)
  AW->>App: audio messages
  App->>App: Float32→Int16 PCM @16kHz
  App->>Go: WS binary [metaLen][JSON][PCM]
  Note over Go: Auth JWT query token; inject ASR flags
  Go->>Py: relay binary to /asr
  Py->>Py: decode_and_resample + peak normalize
  Py->>VAD: insert_audio (+ optional WebRTC NS)
  VAD->>ASR: ready chunks
  Note over ASR: dual_* strategies forced to cohere
  ASR->>Dedup: segments (if use_dedup)
  Dedup->>TC: light VN postprocess then commit
  TC-->>Py: committed + buffer text
  opt use_diarization
    Py->>Diar: periodic PyAnnote/heuristic + SpeakerMemory
  end
  Py-->>Go: JSON lines/buffer/latency/speakers
  Go->>DB: flush finalized transcript
  Go-->>App: forward JSON
  App->>UI: render bubbles
```

---

## 2. Stage table

| Stage | Implementation | Configuration | Runtime | Evidence |
|-------|----------------|---------------|---------|----------|
| 1. Mic capture | `getUserMedia` | browser permission | IMPLEMENTED | `app.js` ~674 |
| 2. Sample rate | AudioContext 16000 | fixed | IMPLEMENTED | `app.js` 683 |
| 3. Channels | mono; worklet averages multi-ch | Chrome stereo guard | IMPLEMENTED | `audio_processor_worklet.js` 27–40 |
| 4. Format | PCM Int16 little-endian | metadata `sampleRate:16000` | IMPLEMENTED | `app.js` 849–860 |
| 5. Chunk/frame | Worklet quantum (~128 samples@ctx) batched by JS sender | — | IMPLEMENTED | worklet + app send path |
| 6. WS framing | `[u32 LE metaLen][UTF-8 JSON][PCM bytes]` | meeting_id, config_id, token | IMPLEMENTED | app + meeting_handler |
| 7. Go role | Auth + config inject + bidirectional relay + persist | JWT, UserAsrConfig | RUNTIME-CONFIRMED path exists | nginx login+API; code |
| 8. Python receive | `websocket_endpoint` `/asr` | JWT_SECRET shared | IMPLEMENTED | `cohere_server.py` ~675 |
| 9. Preprocess | decode/resample/normalize; optional WebRTC | `use_enhancement` | PARTIAL runtime | code; default often false |
| 10. VAD | **Silero** `StreamingVADChunkBuilder` | `use_vad`, threshold | RUNTIME-CONFIRMED | log “Silero VAD loaded” |
| 11. Chunk builder | min/max chunk, overlap, silence | UserAsrConfig | IMPLEMENTED | session metadata logs |
| 12. ASR model | Cohere `CohereLabs/cohere-transcribe-03-2026` CUDA | MODEL_NAME compose (CLI may ignore env) | RUNTIME-CONFIRMED | health + load logs |
| 13. Dual vs single | File: DualModelEngine; **Realtime: force cohere** | `use_dual_model`, strategy | RUNTIME: Gipformer loaded but not dual-infer on stream | `realtime_adapter.py` 128–137; load logs |
| 14. Dedup | `StreamingDeduplicator` | `use_dedup` + feature flag | RUNTIME sessions True | logs; flag manager |
| 15. Token commit | `TokenCommitter` | timeout/buffer | IMPLEMENTED | `token_committer.py` |
| 16. Diarization | `StreamingDiarization` + PyAnnote | `use_diarization` & CLI | PARTIAL — often False in historical sessions; processor loads on demand | logs Aug 29 |
| 17. Speaker memory | ECAPA + Chroma/SQLite | CHROMA_URL | IMPLEMENTED; runtime query **NOT VERIFIED** this boot | code + chroma up |
| 18. Postprocess | light streaming + optional Tourmii/ViBert | `use_postprocess`, model | RUNTIME Tourmii on file tasks | logs |
| 19. Response JSON | lines, buffer, latency_ms, speakers, idle_break, auto_turn* | — | IMPLEMENTED | `adapter_process_loop` |
| 20. Persistence | Go `UpdateTranscript` buffered | meeting_id | RUNTIME DB transcripts=6 | SQLite |
| 21. UI render | bubble UI / Alpine | — | CODE + nginx assets 200 | `app.js`, STATUS |

---

## 3. Dual-model reality check

| Path | Behavior | Status |
|------|----------|--------|
| Realtime WS | If dual enabled: wrap `DualModelTranscriptionEngine` but **`dual_*` → `cohere`** | CODE-CONFIRMED |
| Strategy `cohere` / `gipformer` alone | Possible if `use_dual_model` and backend present; default production configs use `use_dual_model=0` | DB: all configs `use_dual_model=0` |
| File sync/async | Full `DualModelEngine.transcribe_dual` | IMPLEMENTED |
| Gipformer load | Eager lifespan `/models/gipformer-65m` | RUNTIME-CONFIRMED |

**Thesis wording guidance:** “Gipformer được load sẵn và sẵn sàng cho file/dual strategies; realtime production path hiện chạy single-model Cohere.”

---

## 4. Feature flags vs pipeline

| Flag | Env | Enforced on WS? |
|------|-----|-----------------|
| `use_new_realtime` | `FEATURE_USE_NEW_REALTIME=true` (100%) | Flag set RUNTIME; **WS always new path anyway** |
| `enable_streaming_dedup` | default on | Yes — can force `use_dedup=False` |
| `enable_diarization` | default on | **Not gating** WS diarization |
| `enable_backpressure` | default on | Not observed gating |
| `enable_metrics` | default on | `/metrics` always JSON |

---

## 5. Audio representation contract

```text
metadata JSON (min):
  sampleRate: 16000
  user_id, record_id
  finalized: bool
  (+ Go-injected): language, use_vad, use_dedup, use_enhancement,
                   use_diarization, use_postprocess, use_dual_model,
                   dual_model_strategy, chunk sizes, phrase_list, ...

audio: int16 PCM mono @ metadata.sampleRate
```

---

## 6. Production ASR config snapshot (DB, no PII)

`user_asr_configs` flags observed (id, vad, dedup, enh, diar, post, dual, strategy, def, defRT, defFile):

```
(1,1,1,0,1,1,0,cohere,1,0,1)
(5,1,1,0,0,1,0,dual_cohere,0,0,1)
(6,1,1,0,1,1,0,dual_cohere,0,0,0)
(7,1,1,1,1,1,0,dual_cohere,0,1,0)  # is_default_realtime=1, dual flag still 0
(9,1,1,0,0,1,0,cohere,0,1,0)
(10,1,1,0,1,1,0,cohere,0,0,0)
```

Note: `dual_model_strategy` may say `dual_cohere` while `use_dual_model=0` → strategy inert. Historical ASR session logs show `use_diarization=False` even when some DB rows have diarization=1 (depends on selected config at session time).

---

## 7. DESIGNED vs IMPLEMENTED vs RUNTIME-CONFIRMED (summary)

| Capability | DESIGNED | IMPLEMENTED | RUNTIME-CONFIRMED |
|------------|----------|-------------|-------------------|
| Cohere streaming | yes | yes | yes (load+health) |
| Gipformer present | yes | yes | yes (load) |
| Dual realtime concurrent | yes | **no (forced off)** | N/A |
| Dual file | yes | yes | partial (code+file tasks; dual merge not separately logged this survey) |
| Silero VAD | yes | yes | yes |
| TEN VAD | yes | dead/unused in path | no |
| Dedup | yes | yes | yes (session flags) |
| TokenCommitter | yes | yes | code; not separately asserted in metrics |
| PyAnnote diarization | yes | yes | loaded on demand historically; not active every session |
| Chroma speaker memory | yes | yes | container up; query activity NOT VERIFIED |
| WebRTC enhance | yes | yes | default often off |
| VN Tourmii/ViBert | yes | yes | Tourmii file path yes |
| Translation NLLB | yes | yes | service up; backend torch fallback |
