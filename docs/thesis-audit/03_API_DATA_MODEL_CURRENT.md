# API & Data Model — Current State

Extracted from **route registration** and **SQLite PRAGMA**, not from marketing docs.

---

## 1. Auth model

| Item | Detail | Evidence |
|------|--------|----------|
| Login | `POST /api/login` public | `main.go`, `UserHandler.Login` |
| Token | JWT HS256, claims `user_id,username,role,org_id,exp` | `auth_service.go` |
| Expiry | 72 hours | same |
| Transport | `Authorization: Bearer` or WS `?token=` | `middleware.go` |
| Roles | `admin`, `member` | `models.User` |
| Org isolation | admin: org-scoped meetings; member: own meetings | `MeetingService.accessibleMeetingsQuery` |
| Unauthenticated API | `401 {"error":"Missing authorization token"}` | RUNTIME curl `/api/meetings` |

---

## 2. Go HTTP / WS inventory (summary)

Auth: **None** | **JWT** | **JWT+admin**

### Public
| Method | Path | Auth | Handler | Purpose |
|--------|------|------|---------|---------|
| GET | `/health` | None | inline | liveness |
| GET | `/` static | None | Fiber Static | UI |
| POST | `/api/login` | None | `Login` | JWT issue |

### Users / Orgs
| Method | Path | Auth | Purpose |
|--------|------|------|---------|
| POST | `/api/register` | admin | create user |
| CRUD | `/api/users*` | admin | user management HTMX+JSON |
| CRUD | `/api/orgs*` | admin | org management |
| PUT | `/api/me/password` | JWT | change password |

### ASR / AI settings
| Method | Path | Auth | Purpose |
|--------|------|------|---------|
| CRUD | `/api/asr-configs*`, `/api/user-configs*` | JWT | ASR presets |
| * | `/api/asr-configs/:id/default{-file,-realtime}` | JWT | default selection |
| CRUD/test | `/api/ai-providers*` | JWT | LLM providers |

### Meetings / transcripts / files
| Method | Path | Auth | Purpose |
|--------|------|------|---------|
| CRUD + HTMX | `/api/meetings*` | JWT | meetings |
| POST | `/api/meetings/transcribe` | JWT | sync file STT |
| POST | `/api/meetings/transcribe-async` | JWT | async file STT |
| GET | `/api/meetings/:id/status` | JWT | poll async |
| POST | `/api/meetings/:id/retranscribe` | JWT | redo |
| GET | `/api/transcription/:id` | JWT | get transcript |
| POST | `/api/correction*` | JWT | human/AI correction |
| * | `/api/meetings/:id/summary` | JWT | AI summary CRUD |
| GET | `/api/meetings/:id/action-items` | JWT | action items |
| * | `/api/meetings/:id/speakers|turns|attendees|notes` | JWT | speaker/turns/notes |
| POST | `/api/meetings/:id/speakers/enroll` | JWT | voiceprint enroll |
| GET | `/api/meetings/:id/export` | JWT | DOCX export |
| POST | `/api/files/upload` | JWT+rate limit | upload |
| GET | `/api/files/:id` `/stream` | JWT | download/stream |

### Utilities / system
| Method | Path | Auth | Purpose | Runtime |
|--------|------|------|---------|---------|
| * | `/api/utilities/translate*` | JWT | NLLB UI+history | service up |
| GET | `/api/stats/dashboard` | JWT | stats | |
| GET | `/api/system/stt/health|metrics` | JWT | proxy ASR | **401 without auth** |
| GET | `/api/system/settings` | JWT | settings page | |

### WebSocket
| Path | Auth | Handler | Purpose |
|------|------|---------|---------|
| `GET /api/ws/transcribe` | JWT query | `StreamTranscription` | realtime STT relay |
| `GET /api/ws/watch` | JWT query | `WatchRoom` | viewer broadcast |

Commented/disabled: correction dataset export route.

---

## 3. ASR FastAPI inventory

Base: `http://cohere-asr:2001` (host `:2001`)

| Method | Path | Auth notes | Purpose | Runtime |
|--------|------|------------|---------|---------|
| WS | `/asr` | JWT_SECRET | realtime | IMPLEMENTED |
| GET | `/health` | none | health | **200** `model=CohereLabs/...` |
| GET | `/metrics` | none | sessions/memory | **200** |
| GET/POST | `/feature-flags*` | admin token for toggle | flags | GET **200** |
| POST | `/transcribe_file` | used by Go | sync file | CODE |
| POST | `/transcribe_file_async` | used by Go | async enqueue | CODE |
| GET/DELETE | `/transcription_tasks*` | | task status | CODE |
| GET | `/` | | demo HTML | CODE |

---

## 4. Translation API

| Method | Path | Purpose | Runtime |
|--------|------|---------|---------|
| GET | `/health` | readiness | **200** ready=true |
| POST | `/translate` | text translate | CODE + DB history rows |
| POST | `/ocr` | image OCR+translate | CODE |

Auth: optional `SERVICE_TOKEN` / Go Bearer (`TRANSLATION_SERVICE_TOKEN`).

---

## 5. WebSocket contract (realtime)

| Field | Value |
|-------|-------|
| Browser URL | `wss://{host}:8443/api/ws/transcribe?meeting_id=&config_id=&token=` |
| Upstream | Go → `ws://cohere-asr:2001/asr?token=` |
| Auth | JWT required |
| Binary frame | `uint32_le meta_len` + JSON + PCM Int16 |
| Text control | `finalized` in metadata; finish flush |
| Server JSON | `lines[]`, `buffer_transcription`, `latency_ms`, `speakers`, `idle_break`, `auto_turn_boundary`, `auto_speaker`, errors |
| Viewer WS | `/api/ws/watch` receive-only room hub |
| Disconnect | Go closes Python conn; buffered transcript flush |

---

## 6. SQLite tables (RUNTIME-CONFIRMED counts)

DB: `/app/data/enotebook.db` (~2.6 MB)

| Table | Count | Notes |
|-------|------:|-------|
| users | 2 | 1 admin, 1 member |
| orgs | 1 | |
| meetings | 6 | all `completed` |
| transcripts | 6 | text/rich_text/segments JSON-ish fields |
| files | 6 | |
| corrections | 1 | includes wer/cer fields |
| meeting_ai_summaries | 5 | overview + JSON blobs |
| meeting_notes | 2 | |
| meeting_attendees | 57 | |
| turn_records | 176 | |
| secretary_insights | 17 | |
| speakers | 8 | |
| speaker_profiles | 5 | |
| speaker_embeddings | 6 | `vector_json` |
| user_asr_configs | 6 | feature flags per preset |
| a_iprovider_configs | 1 | **api_key present — do not dump** |
| translations | 2 | |

No personal transcript content is reproduced in this audit.

---

## 7. Entity relationships (simplified ER)

```mermaid
erDiagram
  ORGS ||--o{ USERS : has
  USERS ||--o{ MEETINGS : owns
  MEETINGS ||--o| TRANSCRIPTS : has
  MEETINGS ||--o{ FILES : has
  MEETINGS ||--o{ SPEAKERS : has
  MEETINGS ||--o{ MEETING_NOTES : has
  MEETINGS ||--o{ MEETING_ATTENDEES : has
  MEETINGS ||--o{ TURN_RECORDS : has
  MEETINGS ||--o{ MEETING_AI_SUMMARIES : has
  TRANSCRIPTS ||--o{ CORRECTIONS : has
  ORGS ||--o{ SPEAKER_PROFILES : has
  SPEAKER_PROFILES ||--o{ SPEAKER_EMBEDDINGS : has
  USERS ||--o{ USER_ASR_CONFIGS : has
  USERS ||--o{ AI_PROVIDER_CONFIGS : has
```

---

## 8. Persistence behavior

- Realtime: Go buffers finalized lines → `UpdateTranscript`.  
- File async: poll Python task → write transcript/speakers when done.  
- Corrections store original/corrected + optional WER/CER.  
- Summaries keyed by meeting + transcript_hash.  
- Speaker enroll writes SQLite (+ Chroma add if configured).
