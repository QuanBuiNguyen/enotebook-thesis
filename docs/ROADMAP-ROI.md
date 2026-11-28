# E-Notebook — ROI Roadmap (Codebase-Verified)

**Created**: 2026-08-04 (updated 2026-08-05: đổi scope hotwords → Cohere context biasing research + thêm LMN-inspired features)
**Method**: Codebase audit (code-first). Docs dùng tham chiếu, **mọi kết luận verify bằng code** — file:line đi kèm.
**Audit basis**: Survey 3 explore agents (Go backend / Python ASR / Frontend) + grep verify 2 mâu thuẫn + khảo sát web app LMN (lmn.ezworks.uk) bằng Playwright.

---

## 1. Tóm tắt hiện trạng (code-verified)

| Layer | State | Bằng chứng |
|-------|-------|-----------|
| **Go backend** | ✅ ~100 endpoints: meetings CRUD, transcribe sync/async, correction, AI summary/action items, speakers, users/orgs admin, ASR configs, AI providers, stats, translate, files, WS transcribe | `backend/cmd/main.go` route registry |
| **Python ASR** | ✅ Pipeline production: chunk_builder → realtime_transcriber → dual_model → dedup → token_committer → diarization → postprocess | `cohere_asr/`, `server/` |
| **Frontend** | ✅ Design system v4, SPA shell, recorder, live transcript turn-merge + inline buffer | `backend/public/` |
| **Tests (Python)** | ⚠️ 36 files, phủ core | `tests/` |
| **Tests (Go)** | 🔴 **Chỉ 5 files** cho ~100 endpoints | `backend/**/*_test.go` |
| **Dead/stub code** | 🔶 `streaming_processor.py`, `session_manager.py` (legacy), `ten_vad.py` + `translation_server.py` (stub) | grep |

---

## 2. Ranking ROI

Công thức: `ROI = Impact × Likelihood-of-success ÷ Effort`

| # | Feature | Tier | Effort | Impact | ROI |
|---|---------|------|--------|--------|-----|
| 1 | **Go test coverage** (meeting_service, auth, correction) | P1 | 4-6h | 🔴 High (risk giảm) | ★★★★★ ✅ |
| 2 | **LLM post-correction** transcript | P1 | — | ⭐ High (quality) | ★★★★☆ ✅ |
| 3 | **Note manual + timestamp + seek audio** (LMN-inspired) | P2 | 3-4h | ⭐ High (UX) | ★★★★☆ |
| 4 | **3-column meeting detail layout** | P1 | 3-4h | ⭐ Medium-High (UX) | ★★★☆☆ |
| 5 | **Inline styles extraction** (Go templates + index.html) | P1 | 4-6h | Medium (maintain) | ★★★☆☆ |
| 6 | **Custom summary prompt** (LMN-inspired) | P2 | 1-2h | Medium-High (UX) | ★★★☆☆ |
| 7 | **Skeleton loading states** | P2 | 2h | Medium (UX) | ★★★☆☆ |
| 8 | **Pause/Resume recording** (LMN-inspired) | P2 | 2-3h | Medium-High (UX) | ★★★☆☆ |
| 9 | **Cohere context biasing research** (thay hotwords) | P3 | research | TBD | ★★☆☆☆ |
| 10 | **Source citation** (AI claim → segment) | P2 | 4-6h | Medium | ★★☆☆☆ |
| 11 | **Chapter markers** (AI segmentation) | P2 | 6-8h | Medium | ★★☆☆☆ |
| 12 | **PWA / mobile** | P3 | 8h+ | Low-Med | ★★☆☆☆ |
| 13 | **Command palette Cmd+K** | P3 | 4h | Low | ★☆☆☆☆ |
| 14 | **Speaker adapter research** | P3 | research | TBD | ★☆☆☆☆ |

> **Ghi chú đổi scope (Aug 2026, code-verified)**: item **Custom vocab / hotwords bị hạ** xuống "Cohere context biasing research" (xem 3.3) — vì `dual_model_engine.py:31,94` strategy mặc định `dual_cohere`: `final_text = primary_text` (Cohere) và Gipformer chỉ được chọn khi Cohere trả rỗng (L143-149). Cohere chạy local qua transformers (`cohere_backend.py:207`) chỉ expose 4 params `language/return_timestamps/chunk_length_s/punctuation` (L222-229) — **không có hotwords/context biasing**. → Hotwords Gipformer gần như vô dụng vì output cuối luôn là Cohere. LLM post-correction (item 2) lên thay thế vị trí.

> **Ghi chú audit**: Karaoke segment highlight sync audio playback **ĐÃ HOÀN THÀNH** trong Go template (`meeting_handler.go:1290-1314` — `enoteHighlightTranscriptAt` + `timeupdate` listener, segment render `data-start/end` tại L2049). Trước đó survey agent báo "chưa wire" — đã verify sai và gỡ khỏi ranking.

---

## 3. Phân tích chi tiết từng item

### Tier 1 — Làm ngay (ROI cao nhất)

#### 3.1 ✅ Đã xong — Go test coverage (Item 1)

**Vấn đề gốc (code-verified)**:
- `backend/` có ~100 endpoints, handlers dày đặc (`meeting_handler.go` ~4000 dòng, chứa renderAISummary, renderTranscriptEditor, GetStats...)
- Chỉ **5 test files** tồn tại: `meeting_transcript_format_test.go`, `speaker_memory_service_test.go`, `correction_dataset_test.go`, `correction_service_test.go`, `ai_provider_service_test.go`
- Không có test cho: auth (JWT), meeting_service CRUD, transcribe flow, WS handler, stats

**Vì sao ROI cao nhất**: Đây là risk lớn nhất của production system. Bug A (title bị xóa) và Bug B (ASGI double-close) mới sửa tuần này đều thuộc class lỗi mà test bắt được. 1 lỗi regression ở meeting_service ảnh hưởng toàn bộ data.

**Đã làm (Aug 2026)**:
- `auth_service_test.go` — 3 tests: HashPassword (bcrypt/salt/verify), GenerateAndVerifyToken (claims round-trip), VerifyToken_Errors (4 subtests: wrong-secret/tampered/garbage/none-alg). Dùng `package services` + jwt/v5.
- `meeting_service_test.go` — 7 subtests trên in-memory SQLite (glebarez/sqlite, `file::memory:?cache=shared` + `SetMaxOpenConns(1)`): CreateMeeting, GetMeetingByID (+role-scoping: admin cùng org JOIN users thấy, admin org khác/member không thấy), GetMeetings, GetMeetingsPaginated, UpdateMeeting (regression Bug A: empty title/description không xoá data), UpdateTranscript (create + append, wrap object→array, speakers không overwrite), UpdateSegment (replace + out-of-range error), DeleteMeeting (cascade: meeting+transcript+correction+speaker+file)
- **Bug thật bắt được**: `GetMeetingByID` admin path query `org_id` trên bảng `meetings` (column KHÔNG tồn tại → SQL error) — đã fix delegate qua `accessibleMeetingsQuery` (JOIN users). Handler production vốn dùng `GetMeetingForScope` nên bug nằm ở path hiếm dùng, nhưng vẫn là lỗi nghiêm trọng tiềm ẩn.
- Verify: `go vet ./internal/services/` clean, `go build ./...` exit 0, `go test ./internal/services/` pass (~4.8s), lsp_diagnostics sạch.
- Kết quả: 5 → **7 test files**, package services từ ~2.3s → ~4.8s (có thêm coverage thật).

**Còn thiếu (item mở rộng nếu muốn)**: handlers (meeting_handler, ws_handler, stats_handler), stt client, correction service mở rộng.

#### 3.2 ✅ Đã xong — Karaoke segment highlight

**Trước đây survey báo "chưa wire" — verify lại code thì ĐÃ HOÀN THÀNH**:
- `meeting_handler.go:1290-1307` — `enoteHighlightTranscriptAt(seconds, scrollIntoView)`: highlight segment theo `audio.currentTime` qua `timeupdate` event
- `meeting_handler.go:1309-1314` — `enoteAttachAudioSync()`: attach listener vào `.enote-source-audio`
- `meeting_handler.go:2049` — segment render với `data-start="%.3f" data-end="%.3f"` + `.ts-segment` class
- Highlight dùng class `bg-amber-50`/`border-amber-400` (KHÔNG dùng `.ts-active` — class đó không tồn tại trong app.css, survey bịa)

**Bonus phát hiện**: `.three-col-layout` + `.info-panel` CSS đã có sẵn trong app.css (L877-888) với variant `.has-info` — nhưng **chưa dùng trong index.html** → đúng với item 3-column layout (chưa wire).

#### 3.3 Cohere context biasing research (Item 9 — đổi scope từ hotwords)

**Vì sao đổi scope (code-verified Aug 2026)**:
- Strategy mặc định `STRATEGY_DUAL_COHERE` (`dual_model_engine.py:31,94`): cả 2 model chạy song song, nhưng `final_text = primary_text` — luôn là **Cohere**; Gipformer chỉ được chọn khi Cohere trả rỗng (`dual_model_engine.py:143-149`).
- Cohere chạy **local** qua transformers (`cohere_backend.py:207` `CohereAsrForConditionalGeneration.from_pretrained`) — chỉ expose 4 params: `language/return_timestamps/chunk_length_s/punctuation` (`cohere_backend.py:222-229`). **Không có hotwords/context biasing**.
- → Hotwords sherpa-onnx (Gipformer) **gần như vô dụng** vì output cuối luôn là Cohere. Đầu tư 4-6h vào đó = ROI âm.

**Scope mới (research, TBD)**:
1. Tra cứu tài liệu chính thức CohereLabs/cohere-transcribe-03-2026: có param context/prompt biasing nào cho model local (transformers) hoặc API cloud không?
2. Nếu có → prototype thử với tên riêng/địa danh VN, đo WER trước/sau.
3. Nếu không → đóng item, dồn sức vào LLM post-correction (item 2) — cách duy nhất để cải thiện WER tên riêng bằng LLM với chi phí thấp.

**Hiện trạng hotwords gốc (để trace)**: 3 research docs (`asr-models-custom-vocab.html`, `audio-preprocessing-custom-vocab.html`, `openasr-custom-vocab.html`) đều NOT IMPLEMENTED; `gipformer_backend.py` (74 dòng) chưa expose hotwords dù sherpa-onnx hỗ trợ; `UserAsrConfig` (asr_config.go, 44 dòng) chưa có field hotwords.

### Tier 2 — Làm tiếp

#### 3.4 ✅ Đã có sẵn + hardened — LLM post-correction (Item 2)

**Phát hiện Aug 2026**: survey cũ ghi "chỉ cần thêm endpoint" là **SAI** — chức năng **ĐÃ HOÀN CHỈNH** từ trước:
- `AIService.CorrectTranscript` (`ai_service.go:174-251`) — gửi transcript LLM OpenAI-compatible, prompt tiếng Việt "sửa lỗi ASR nhẹ, giữ tên riêng, trả JSON", limit 20K runes
- `parseTranscriptCorrection` (`ai_service.go:445-467`) — strip markdown fences, validate index, lọc correction rỗng/không đổi
- Handler `AICorrectTranscript` (`meeting_handler.go:2677`) — nhận text, build segments, gọi service, **tự lưu DB** (`AddCorrection` + update transcript text), check `IsConfigured` → 400 với message hướng dẫn
- Route `POST /api/correction/ai-correct/:meetingId` (`main.go:209`) + Frontend: button "AI Sửa" (`meeting_handler.go:1001`) + JS `aiCorrectTranscript` (L1326-1370, fetch → áp `corrected_text` vào contenteditable → toast)

**Hardening Aug 2026**:
- **Fix bug thật**: handler cũ dùng `strings.Replace(correctedText, seg.Text, corr.Corrected, 1)` — nếu 2 dòng transcript **trùng text**, replace nhầm dòng đầu tiên (sửa sai segment + `AddCorrection` lưu cặp không khớp vị trí). Đã thay bằng **replace theo segment index → line index** (giữ whitespace gốc, chỉ thay khi dòng tại đúng index khớp text gốc).
- **Test mới `ai_service_test.go`**: `TestParseTranscriptCorrection` (5 subtests: valid JSON, markdown fences, invalid→no-op, filter out-of-range, filter empty/unchanged) + `TestAIServiceCorrectTranscript` (4 subtests với httptest mock: success + verify auth header/model/messages, provider chưa cấu hình → error "chưa cấu hình", HTTP 500 → error, response rỗng → error). DSN test dùng `file:ai_service_<unixnano>` — tránh shared-cache DB dùng chung toàn package với `setupMeetingTestDB`.
- Verify: `go vet` sạch, `go build ./...` exit 0, `go test ./internal/services/ -count=1` pass (~8.4s), lsp_diagnostics 0 error.

**Giá trị**: xác nhận tính năng đã chạy production, thêm test coverage (lấp "no covering tests found" từ blast radius) + fix 1 bug nghiêm trọng tiềm ẩn về sửa nhầm dòng. Đây là cải thiện WER tên riêng/địa danh VN khả thi nhất sau khi hotwords bị hạ (xem 3.3).

#### 3.5 3-column meeting detail layout (Item 4)
- CSS `.three-col-layout` + `.info-panel` **đã có** (app.css:877-888, kể cả variant `.has-info`) nhưng **chưa dùng trong index.html** (grep verify: không match `three-col|info-panel` trong index.html)
- Cần: restructure meeting detail template (Go handler) để dùng `.three-col-layout` + `.info-panel`

#### 3.6 Inline styles extraction (Item 5)
- **Code-verified**: 77 inline `style=` trong Go handlers (utilities_handler.go:52, meeting_handler.go:20, stats_handler.go:5) + **177 trong index.html**
- Cần extract thành CSS classes (nhiều class đã có sẵn trong app.css: `.flex`, `.gap-*`, `.text-*`)

#### 3.7 LMN-inspired features (Items 3, 6, 8 — từ audit lmn.ezworks.uk Aug 2026)

Nguồn: khảo sát web app "Live Meeting Notes" (lmn.ezworks.uk, Ant Design + WaveSurfer + client-side Gemini BYOK). Mình copy **UX patterns**, không copy kiến trúc (họ client-side + Gemini API, mình server-side + model local — latency/riêng tư tốt hơn).

**3.7.1 Note manual + timestamp + seek audio (Item 3, P2, 3-4h) — ROI cao nhất**:
- Trong khi record: bấm **ENTER** → tạo note kèm timestamp tự động, gán speaker được
- **Double-click timestamp → jump tới đúng vị trí trong audio**
- **Timestamp delay compensation**: timestamp lùi ~8s để bù phản xạ người gõ (thông minh — gõ note ngay sau khi nghe, tai người lệch ~vài giây)
- E-Notebook đã có karaoke highlight sync audio (`meeting_handler.go:1290-1314`) nhưng **chưa có** note manual gắn timestamp + seek từ note. Dễ wire vào tab Recording hiện có.

**3.7.2 Custom summary prompt (Item 6, P2, 1-2h)**:
- Settings cho phép user tự chỉnh prompt summary (~600 chars)
- E-Notebook hiện **hardcode** prompt summary (grep `summary.*prompt` → 0 match trong Go) — thêm field vào AI config + Settings UI. User VN sẽ ép format tiếng Việt riêng.

**3.7.3 Pause/Resume recording (Item 8, P2, 2-3h)**:
- Pause giữa chừng, audio vẫn là **1 file liên tục** (không split)
- E-Notebook: **không có** (grep `Pause|Resume` → 0 match) — kỹ thuật dễ (MediaRecorder `pause()/resume()`), UX lợi lớn cho meeting dài.

**Defer (backlog) từ LMN**: rich-text editor + insert image (table/whiteboard photo), multi API key auto-rotate, auto-backup & recovery (IndexedDB 30s chunks), simultaneous translation (Gemini translate preview), auto file storage (File System Access API), right-click waveform zoom/actions.

### Tier 3 — Khi có thời gian

#### 3.8-3.12
- **Skeleton loading**: `.skeleton` đã có (app.css:794), chỉ cần áp dụng vào dashboard rows + transcript loading
- **Source citation**: CSS `.source-cite` đã define (ui-ux-upgrade-plan.md:353-361) nhưng chưa có code — cần AI trả kèm segment refs
- **Chapter markers**: cần AI segmentation (server-side) + timeline render
- **PWA/mobile**: service worker + manifest, chưa có file nào
- **Command palette**: chưa có gì

---

## 4. Mâu thuẫn docs vs code (đã resolve)

| Docs/survey claim | Code reality | Verdict |
|------------|-------------|---------|
| STATUS.md: "`applyAsrRecommended` set 0.25/8s 🔴" | `asr_config_handler.go:212-213` set **0.38/3.0** | ✅ Đã fix, docs stale |
| STATUS.md: "`/transcribe_file` không đọc `use_dual_model` 🔴" | `cohere_server.py:1020,1143,1211` đọc đầy đủ | ✅ Đã fix, docs stale |
| Survey agent: "0 inline styles trong Go" | grep thực tế: **77** (3 files) | Agent sai, đã verify |
| Survey agent: "karaoke highlight chưa wire" | `meeting_handler.go:1290-1314` đã có `enoteHighlightTranscriptAt` + `timeupdate` listener | Agent sai — **đã hoàn thành** |
| Survey agent: "`.ts-active` exists app.css:863" | `.ts-active` **không tồn tại** trong app.css (highlight dùng `bg-amber-50`) | Agent bịa, đã verify |
| ui-ux-upgrade-plan: "3-column layout pending" | CSS có (app.css:877-888) nhưng chưa dùng trong index.html | ⚠️ Đúng — partial |

---

## 5. Khuyến nghị thực thi

**Thứ tự đề xuất** (xác nhận với user trước khi làm):

1. ~~**Go tests** cho meeting_service + auth~~ → ✅ **done Aug 2026** (2 test files mới, bắt được bug `org_id` admin path)
2. ~~**LLM post-correction**~~ → ✅ **đã có sẵn + hardened Aug 2026** (xem 3.4: service/handler/route/frontend đã hoàn chỉnh từ trước; thêm test + fix bug replace trùng text)
3. **Note manual + timestamp + seek audio** (3-4h, UX — LMN-inspired, ROI cao nhất nhóm UX)
4. **3-column layout** (3-4h, UX — CSS sẵn sàng)
5. **Custom summary prompt** (1-2h, UX — LMN-inspired, rẻ nhất)
6. Inline styles extraction (4-6h, maintainability — làm dần)
7. **Pause/Resume recording** (2-3h, UX — LMN-inspired)

**Không làm (defer)**: PWA/mobile, command palette, chapter markers, speaker adapter, source citation, Cohere context biasing (chờ research), các LMN backlog (rich-text editor, multi-key rotation, auto-backup, translate) — effort cao, impact thấp với user hiện tại.

---

## 6. Checklist verify khi implement

- [x] Mỗi item: lsp_diagnostics sạch — ✅ Item 1 (2 file test, lsp 0 diagnostic); ✅ Item 2 (ai_service_test.go + meeting_handler.go, lsp 0 diagnostic)
- [x] Go: `go build ./...` exit 0 — ✅ Item 1; ✅ Item 2
- [x] Python: `py_compile` + test files liên quan — chưa đụng Python
- [x] Mỗi feature mới: cập nhật STATUS.md tương ứng — ✅ Item 1 (Tests Go row, Known Issues #4, Next); ✅ Aug 2026 (Next: đổi scope hotwords, thêm LMN features, đánh dấu LLM post-correction đã có sẵn; Tests Go row 7→8 files)
- [x] Cập nhật doc này khi trạng thái item thay đổi — ✅ Item 1; ✅ Aug 2026 (đổi scope item 2 hotwords → item 9 research, thêm LMN items 3/6/8, reorder section 5, Item 2 LLM post-correction đánh dấu đã có sẵn + hardened)
