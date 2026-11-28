# 03 — API và mô hình dữ liệu hiện tại (re-audit 2026-10-28)

| Trường | Giá trị |
|---|---|
| Survey timestamp (UTC) | 2026-10-28T10:30Z – 10:45Z |
| Current Git HEAD | `ffefd644511b8235ba4499d81f8ea54783eacc00`; runtime = working tree chưa commit |
| Previous baseline SHA | `5b2574b4921f2c5c82e8f5ffc969c38774799213` |
| Runtime version | backend `v3.0.0`, `app_version=dev`, `schema_version=w12_folders_shares_v1`; migrations đã áp dụng: `fts_backfill_v1`, `orphan_cleanup_v1`, `summary_review_v1` |
| Evidence classification | CODE-CONFIRMED (đăng ký route trong `backend/cmd/main.go:250-466`, so với `git show 5b2574b:backend/cmd/main.go`); RUNTIME-CONFIRMED (schema và số dòng DB đọc read-only) |
| Limitations | DB đọc bằng container tạm với volume `:ro` và SQLite `mode=ro&immutable=1`; chỉ lấy count, schema và hostname, **không** đọc nội dung hay key. Không gọi API có xác thực. |

---

## 1. API delta — backend Go

Ký hiệu: C = đã commit (ghi kèm commit), U = chưa commit.

### 1.1 Route đã có ở baseline, nay đổi hành vi

| Method | Path | Delta | Auth / limit | Handler |
|---|---|---|---|---|
| GET | `/health` | U: thêm `version`, `schema_version` | None | `system_version_handler.go:38` |
| POST | `/api/login` | U: rate limit 10/300 s theo username và 30/300 s theo IP | None | `main.go:255-259` |
| POST | `/api/files/upload` | U: 20/60 s theo user (trước: 20/phút theo IP), kiểm tra quyền ghi meeting | JWT | `FileHandler.UploadFile` |
| GET | `/api/files/:id`, `/stream` | U: kiểm tra phạm vi meeting và upload root | JWT | `GetFileForUser` |
| POST | `/api/meetings/:id/summary` | U: `template_id`, revision, review, kiểm chứng trích dẫn; AI limit 6/60 s | JWT | `meeting_handler.go:4064` |
| DELETE | `/api/meetings/:id`, POST `/bulk-delete` | U: **xoá mềm vào thùng rác** | JWT + quyền sửa | `:2557`, `:2576` |
| POST | `/api/meetings/:id/retranscribe` | U: yêu cầu quyền sửa; guard `processing/upgrading`; 409 khi có thay đổi đồng thời | JWT | `:3135-3210` |
| GET (WS) | `/api/ws/transcribe` | C `1a59a6c`: thêm metadata `use_webrtc_ns`, `use_spectral_gating`. U: ghi transcript qua `GetMeetingForEdit`, theo dõi `seq` | JWT `?token=` | `:142-924` |

### 1.2 Route mới đã commit

| Method | Path | Commit | Handler |
|---|---|---|---|
| POST | `/api/asr-configs/preset-meeting-room` | `1a59a6c` | `ApplyMeetingRoomPreset` |
| GET | `/api/search/transcripts` (FTS5) | `1a59a6c` | `SearchTranscripts:1169` |
| CRUD | `/api/summary-templates[/:id][/default]` | `cb0247e` | `SummaryTemplateHandler` |
| POST | `/api/chat/meetings` (chat liên cuộc họp, chưa có UI) | `cb0247e` | `ChatHandler.Ask` |
| PATCH | `/api/action-items/:id` | `cb0247e` | `ToggleActionItem:4566` |
| GET | `/sw.js` | `ffefd64` | inline `main.go:440` |

### 1.3 Route mới chưa commit

| Method | Path | Auth | Mục đích |
|---|---|---|---|
| GET | `/api/system/version` | **Chỉ JWT** (nằm trong nhóm admin nhưng thiếu `requireAdmin`, `main.go:322`) | Version, schema, migrations, giờ khởi động |
| GET | `/api/metrics` | admin | Bộ đếm vận hành dạng **JSON** (không phải Prometheus) |
| GET/POST/DELETE | `/api/speakers`, `/enroll-sample`, `/:id/backfill-realtime`, `/:id` | admin | Hồ sơ giọng nói; enroll từ mẫu; backfill ECAPA |
| GET | `/api/meetings/attention` | JWT | Bảng cần chú ý |
| GET/POST | `/api/meetings/trash`, `/restore`, `/purge` | JWT + quyền sửa | Thùng rác |
| GET | `/api/recordings/sessions` | JWT | Thống kê mất gói và độ trôi thời gian (in-memory) |
| CRUD | `/api/folders…`, `/shares…` | JWT; chủ thư mục hoặc admin org | Thư mục và chia sẻ trong cùng org |
| POST | `/api/meetings/:id/summary/review` | JWT + quyền sửa | Đánh dấu summary đã duyệt |
| GET | `/api/meetings/:id/revisions`, `/revisions/diff` | JWT | Lịch sử phiên bản transcript |
| PUT | `/api/action-items/:id` | JWT | Người phụ trách và hạn có kiểu dữ liệu |
| GET | `/dashboard`, `/meetings/:id`, `/trash`… | Shell không cần xác thực, fragment cần JWT | Deep-link UI (`ui_route.go:28`) |

Không có route nào bị xoá.

### 1.4 API ASR (Python)

| Method | Path | Delta |
|---|---|---|
| POST | `/speaker_embedding` | **Mới** (U), `cohere_server.py:834` |
| POST | `/transcribe_file` | U: thêm field `use_vad`, `phrase_list`, `vad_threshold`, `min_chunk_size`; 503 `VAD_UNAVAILABLE`; cờ `no_speech`; xử lý batch theo từng file |
| GET/DELETE | `/transcription_tasks[/{id}]` | C `ffefd64`: đọc qua task store |
| WS | `/asr` | U: khung lỗi `INVALID_REALTIME_CONFIG` |
| GET | `/health`, `/metrics`, `/feature-flags`; POST `/feature-flags/{name}/toggle` | Không đổi; toggle **vẫn không yêu cầu xác thực** |

## 2. Data model delta

| Bảng | Mới / đổi | Commit | Ghi chú |
|---|---|---|---|
| `users` | + `session_version`, `must_change_password` | U | `must_change_password` không được enforce phía server |
| `meetings` | + `task_error/progress/started_at/checked_at` | C `ffefd64` | Đối soát tác vụ ASR |
| `meetings` | + `folder_id`, `deleted_at`, `deleted_by`, `delete_reason` | U | Xoá mềm |
| `user_asr_configs` | + `use_web_rtcns`, `use_spectral_gating` | C `1a59a6c` | **Không có** cột `asr_engine` |
| `a_iprovider_configs` | + `context_tokens`, `supports_*` | U | `api_key` dạng `enc:v1:` (3/3 dòng đã mã hoá) |
| `meeting_ai_summaries` | + `citations_json` (C `1a59a6c`); + `provider_id`, `transcript_revision`, `review_status`, `unverified_quotes`, `rejected_citations` (U) | C + U | |
| `action_items` | Mới (C `cb0247e`); + trường có kiểu `assignee_id`, `due_at`… (U) | C + U | Migration không có marker, quét lại mỗi lần boot |
| `summary_templates` | Mới | C `cb0247e` | |
| `transcripts_fts` + trigger | FTS5 | C `1a59a6c` / `ffefd64` | |
| `transcript_revisions` | Mới | U | Snapshot ≤200k ký tự **mỗi lần flush realtime** |
| `folders`, `folder_shares` | Mới | U | |
| `deletion_audits`, `cleanup_tasks` | Mới | U | |
| `app_meta`, `enote_migrations` | Mới | U / C | |
| (dọn bản ghi mồ côi) | Hard-delete một lần các bản ghi con mồ côi | U | Có tính huỷ dữ liệu ở lần boot đầu (marker `orphan_cleanup_v1` đã áp dụng) |

## 3. Snapshot DB production (RUNTIME-CONFIRMED, read-only, chỉ count)

**File và dung lượng:**
- `enotebook.db` = 1.173.446.656 byte (lượt 1: khoảng 2,6 MB).
- Cùng thư mục có các bản sao lưu do thực nghiệm tạo: `enotebook.db.truoc-ab-minchunk` (1,17 GB), 5 file `.bak-*` ngày 01/10 (3,6–3,7 MB), và các file `.cfg10-*.json`.

**Số dòng theo bảng:**

| Bảng | Số dòng | Bảng | Số dòng |
|---|---|---|---|
| users | 2 | transcripts | 76 |
| orgs | 1 | transcript_revisions | **11.125** |
| meetings | 110 | turn_records | 2.231 |
| files | 36 | secretary_insights | 138 |
| meeting_ai_summaries | 12 | speakers | 119 |
| action_items | 16 | speaker_profiles / speaker_embeddings | 3 / 9 |
| summary_templates | 1 | user_asr_configs | 7 |
| a_iprovider_configs | 3 | deletion_audits | 145 |
| folders / folder_shares | 0 / 0 | cleanup_tasks | 0 |
| corrections | 4 | translations | 1 |

**Chi tiết meetings:**
- Theo trạng thái: `completed` 35 (19 trong thùng rác); `pending` 75 (cả 75 đều trong thùng rác).
- Theo tháng tạo: 08/2026 = 6; 09/2026 = 8; **10/2026 = 96, trong đó 92 đã xoá mềm** (meeting thử nghiệm do script tạo).

**Chi tiết transcript_revisions:**
- `snapshot_text` tổng cộng **912.540.702 ký tự**, chiếm khoảng 78% dung lượng DB; 1.722 snapshot bị cắt ở 200k ký tự.
- Theo ngày: 01/10 = 1.683; 02/10 = 8.091; 03/10 = 1.102; 04/10 = 224; 05/10 = 10.

**AI summaries theo `review_status` / provider:**
- `legacy` 2
- `unverified` 3 (provider 3) + 5 (provider 13)
- `verified` 1 (provider 0) + 1 (provider 3)

## 4. Hệ quả cho luận văn

- Ch3 cần thay ERD tháng 9 bằng ERD có thêm `transcript_revisions`, `folders/folder_shares`, `deletion_audits`, `cleanup_tasks`, `action_items`, `summary_templates`, `app_meta`.
- Ch4 có thể dùng số liệu DB làm bằng chứng vận hành (số revision, trạng thái kiểm chứng summary). Đồng thời phải nêu hạn chế: DB phình to vì snapshot mỗi lần flush, và phần lớn meeting tháng 10 là meeting thử nghiệm.
