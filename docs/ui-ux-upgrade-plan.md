# UI/UX Upgrade Plan — E-Notebook

**Status**: Active | **Design System**: v4 (Jul 2026) | **Stack**: HTMX + Go Fiber + app.css

---

## Design System v4 — Decisions (Jul 2026)

Đã triển khai redesign UI với các thay đổi core:

### Typography
- **Labels**: Sans, 9px-11px, sentence case (KHÔNG còn mono + all-caps)
- **Buttons**: Sans, sentence case (KHÔNG all-caps)
- **Data values**: Mono, 11px-12px (giữ nguyên cho số liệu, timestamp)
- **Nội dung chính**: Sans, 12px-14px
- **Card titles**: Có thể uppercase (tùy context)
- **Tag badges**: Mono uppercase (metadata indicators)

### Màu sắc & Depth
- Thêm `--accent: #8b5cf6` (purple) cho stat icons, chart accents
- Thêm `--success: #10b981` cho trạng thái OK
- Shadows: `--shadow-sm`, `--shadow`, `--shadow-lg` (sử dụng tiết chế)
- Card: gradient accent line (dùng `--primary`, không mặc định)

### Buttons
- `font-family: var(--font-sans)` (KHÔNG mono)
- `text-transform: none` (sentence case)
- Padding: `0.375rem 1rem` (không quá dày)

### Layout
- Chart grid: `auto-fit, minmax(300px, 1fr)` (responsive)
- Stat icons: phân biệt màu theo chức năng

---

## Current State

### Done (Jun-Jul 2026)
- Tailwind CDN removed → `app.css` with CSS variables + utility classes
- Light-blue theme (default) + dark theme (`.theme-dark`)
- 3-way Dark/Light toggle (System / Light / Dark) via localStorage
- Sidebar with collapsible icon-only mode
- Speaker timeline bar + click-to-seek audio
- Bulk delete with checkbox selection
- Glassmorphism sidebar + header redesign
- Interim/Final text distinction (live recording)
- 11 bug fixes (duration calc, auto-logout, format string, etc.)
- **Design System v4**: tokens, typography, cards, buttons, colors — đồng bộ toàn bộ
- **All Go handler templates**: button text sentence case, font-sans descriptions
- **Content labels**: bỏ uppercase/mono trên UI labels, giữ cho tag badges + data values
- **`DESIGN.md`**: created with full design system spec
- **Live transcript UX (Aug 2026)**: chunk merge theo turn (1 speaker = 1 khối) + `buffer_text` inline thành live line — bỏ ô "Văn bản tạm thời" riêng

### Still Inline-Style Heavy (needs CSS class extraction)
| File | Inline styles | Priority |
|------|--------------|----------|
| `meeting_handler.go:renderAISummary` (L3530-3623) | ~40 inline `style=` attributes | **P1** |
| `meeting_handler.go:renderTranscriptEditor` (L2188-2266) | ~15 inline `style=` attributes | **P1** |
| `meeting_handler.go:GetStats` (L2269+) | ~10 inline `style=` attributes | P2 |
| `meeting_handler.go:renderSummaryList` (L3638-3648) | ~4 inline `style=` attributes | P2 |

### Missing (vs competitors)
- Karaoke word-level highlighting (❌)
- Chapter markers (AI segmentation) (❌)
- Source citation (AI claim → original segment) (❌)
- 3-column meeting detail layout (❌)
- Skeleton loading states (❌)
- PWA / mobile responsive (❌)
- Command palette Cmd+K (❌)
- Speaking time analytics (❌)

---

## Live Transcript UX — Turn Merge + Inline Buffer (Aug 2026)

**Goal**: "mỗi 3s một dòng" → "mỗi lượt nói một đoạn"; `buffer_text` hoà vào transcript thay vì ô riêng.

### Done
- **Turn merge** (`handleMessage`, app.js): gộp các chunk committed cùng speaker vào 1 block; chỉ tạo separator + block mới khi đổi speaker. Timestamp hiển thị = `beg` đầu khối.
- **Inline buffer**: `buffer_transcription` render thành live line (italic + chấm pulse) cuối transcript, tự clear khi buffer rỗng / `idle_break` / `ws.onclose`. Block committed được `insertBefore` live line để giữ thứ tự đúng.
- **HTML**: xoá ô "Văn bản tạm thời" + `#buffer-text` (index.html).
- **Safety**: text qua `textContent` (không còn nội suy text ASR vào `innerHTML` như code cũ).
- **Scroll**: dồn cuối `handleMessage`, tôn trọng `isNearBottom` (không auto-scroll khi user đã kéo lên).

### State (app.js)
- `turnBlockTextEl` — text node của block speaker hiện tại
- `bufferLiveLine` — live line buffer_text đang hiển thị

### Notes / Next
- Option 3 (word-level streaming + diarization realtime, chuẩn Otter) — để riêng, cần research engine trước khi làm.

---

## Phase 1 — CSS Extraction & Component Library (P1)

**Goal**: Eliminate inline styles, build reusable CSS component classes, unify visual language.

### 1.1 Extract AI Summary Component

**File**: `meeting_handler.go:renderAISummary` (L3530-3623)

Current: ~40 inline `style=` attributes mixing font-size, color, border, display, gap.

Strategy: Create CSS classes:
- `.summary-card` — outer container
- `.summary-header` — source label + stale badge
- `.summary-body` — overview text block
- `.summary-grid` — 3-column key-points/decisions/actions
- `.summary-footer` — action bar (save, re-call AI, export)
- `.summary-edit-form` — edit mode container
- `.stale-badge` — warning banner when transcript changed

```css
.summary-card { display:flex; flex-direction:column; gap:1rem; }
.summary-body { border-left:2px solid var(--primary); padding-left:0.75rem; }
.summary-body p { font-size:0.75rem; line-height:1.5; color:var(--text); }
.summary-grid { display:grid; grid-template-columns:1fr; gap:0.75rem; }
@media (min-width:768px) { .summary-grid { grid-template-columns:1fr 1fr 1fr; } }
.summary-footer { display:flex; flex-wrap:wrap; align-items:center; justify-content:space-between; gap:0.75rem; border-top:1px solid var(--border); padding-top:0.75rem; }
.stale-badge { background:#fffbeb; border:1px solid #fde68a; color:#d97706; border-radius:var(--radius-sm); padding:0.75rem; font-size:0.6875rem; }
```

### 1.2 Extract Transcript Editor Component

**File**: `meeting_handler.go:renderTranscriptEditor` (L2188-2266)

Current: Inline styles for segments, speaker badges, timestamps, editable text.

Strategy:
- `.ts-editor` — editor wrapper
- `.ts-segment` — single segment row (flex)
- `.ts-speaker-badge` — speaker initial square (1.75rem)
- `.ts-speaker-label` — speaker name (sans, sentence case — v4)
- `.ts-text` — editable content div
- `.ts-timestamp` — mono timestamp button

```css
.ts-segment { display:flex; gap:0.75rem; padding:0.75rem; border-left:2px solid transparent; }
.ts-segment:hover { border-left-color:var(--primary); background:var(--surface-raised); }
.ts-speaker-badge { width:1.75rem;height:1.75rem; border-radius:var(--radius-sm); background:var(--surface-raised); display:flex; align-items:center; justify-content:center; color:var(--text); font-size:0.625rem; font-weight:700; font-family:var(--font-mono); }
.ts-speaker-label { font-size:0.625rem; font-weight:600; color:var(--text-dim); font-family:var(--font-sans); text-transform:none; }
.ts-text { color:var(--text); font-size:0.75rem; line-height:1.6; outline:none; padding:0.25rem; border-radius:var(--radius-sm); }
.ts-text:focus { background:var(--surface-raised); box-shadow:0 0 0 2px var(--primary-alpha); }
```

### 1.3 Build Component Class Library in app.css

Classes to add (grouped by category):

**Layout**
- `.flex-center`, `.flex-between`, `.flex-col` (existing)
- Add: `.grid-2`, `.grid-3`, `.grid-4` (responsive grids)
- Add: `.stack` (flex-column gap-1rem), `.h-stack` (flex-row gap-0.5rem)
- Add: `.sidebar-layout` (sidebar + main), `.three-col-layout`

**Surface**
- `.card` (existing), `.card-hover` (lift on hover)
- Add: `.surface-glass` (backdrop-blur + semi-transparent)
- Add: `.surface-raised` (elevated surface for modals)

**Typography**
- `.label` (sans, 9px, 600 weight, sentence case — v4)
- Add: `.label-sm`, `.label-lg`
- Add: `.mono`, `.mono-sm`, `.mono-lg`
- Add: `.prose-sm` (readable text at 0.75rem/1.5)

**Interactive**
- Add: `.btn-icon` (w-7 h-7 rounded-md icon button)
- Add: `.btn-loading` (spinner + disabled)
- Add: `.tag`, `.tag-primary`, `.tag-success`, `.tag-warning`, `.tag-error`
- Add: `.input-sm`, `.input-lg`

**Animations**
- Add: `.fade-in` (opacity 0→1 200ms)
- Add: `.slide-up` (translateY(8px)→0 300ms)
- Add: `.skeleton` (shimmer placeholder)
- Add: `.hover-lift` (translateY(-2px) + shadow)

### 1.4 Replace Inline Styles in Go Templates

Each handler function's inline styles replaced with CSS classes. Example pattern:

```go
// Before
html = fmt.Sprintf(`<div style="display:flex;flex-direction:column;gap:1rem">...`)

// After
html = fmt.Sprintf(`<div class="summary-card">...</div>`)
```

**Conversion Rules**:
- `display:flex` → `.flex`
- `gap:X` → `.gap-X`
- `font-family:var(--font-mono)` → `.font-mono`
- Labels → `.label` (sans, sentence case — v4)
- Button inline styles → `.btn`, `.btn-primary`, `.btn-ghost`

---

## Phase 2 — Meeting Detail 3-Column Layout (P1)

**Goal**: Professional workstation layout — transcript | summary | info panel.

```
┌────────────┬─────────────────┬──────────────┐
│            │                 │   Info Panel  │
│  Sidebar   │   Transcript    │  - Speakers   │
│  (nav)     │   (scrollable)  │  - Timeline   │
│            │                 │  - Audio      │
│            │                 │  - Stats      │
│            │─────────────────│              │
│            │   Summary       │              │
│            │   (below)       │              │
└────────────┴─────────────────┴──────────────┘
```

### 2.1 HTML Structure

```html
<div class="three-col-layout">
  <aside class="sidebar"><!-- existing --></aside>
  <main class="main-col">
    <!-- Transcript segments -->
    <div id="transcript-content" class="ts-editor">...</div>
    <!-- Summary -->
    <div id="summary-content" class="summary-card mt-4">...</div>
  </main>
  <aside class="info-panel" id="info-panel">
    <div class="info-section">
      <p class="label">Speakers</p>
      <div id="speaker-list">...</div>
    </div>
    <div class="info-section">
      <p class="label">Timeline</p>
      <div id="speaker-timeline">...</div>
    </div>
    <div class="info-section">
      <p class="label">Meeting info</p>
      <div class="stats-text">...</div>
    </div>
  </aside>
</div>
```

### 2.2 CSS

```css
.three-col-layout { display:grid; grid-template-columns: auto 1fr 320px; height:100vh; }
.main-col { overflow-y:auto; padding:1.5rem; }
.info-panel { border-left:1px solid var(--border); overflow-y:auto; padding:1.5rem; display:none; }
@media (min-width:1024px) { .info-panel { display:block; } }
```

### 2.3 Responsive Behavior

| Breakpoint | Layout |
|---|---|
| `<768px` | Single column, sidebar as drawer, info panel as bottom sheet |
| `768-1023px` | Sidebar collapsed icon-only, transcript + summary stacked |
| `>=1024px` | Full 3-column |

### 2.4 HTMX Integration

- Info panel lazy-loaded on meeting select: `hx-get="/api/meetings/{id}/info" hx-target="#info-panel"`
- Speaker timeline re-rendered via `hx-trigger="every 5s"` during live recording
- Info panel collapsible sections using `hx-trigger="click"` toggle

---

## Phase 3 — Visual Polish (P2)

### 3.1 CSS Variable Expansion ✅ Done

Đã thêm đầy đủ tokens trong đợt v4:
```css
:root {
  --primary: #06b6d4;
  --accent: #8b5cf6;
  --success: #10b981;
  --bg: #f8fafc;
  --surface: #ffffff;
  --border: #e2e8f0;
  --text: #0f172a;
  --text-dim: #64748b;
  --radius-sm: 4px;
  --radius: 8px;
  --radius-lg: 12px;
  --shadow-sm: 0 1px 2px rgb(0 0 0 / 0.05);
  --shadow: 0 1px 3px 0 rgb(0 0 0 / 0.1), 0 1px 2px -1px rgb(0 0 0 / 0.1);
  --shadow-lg: 0 4px 6px -1px rgb(0 0 0 / 0.1);
  --font-sans: 'Inter', system-ui, sans-serif;
  --font-mono: 'JetBrains Mono', 'SF Mono', monospace;
  --transition-fast: 150ms ease;
  --transition: 200ms ease;
  --primary-alpha: rgb(6 182 212 / 0.2);
  --surface-raised: #f1f5f9;
}
```

### 3.2 Micro-interactions ✅ Done

```css
.hover-lift { transition: transform var(--transition), box-shadow var(--transition); }
.hover-lift:hover { transform: translateY(-2px); box-shadow: var(--shadow-lg); }
.btn:active { transform: scale(0.97); }
.fade-in { animation: fadeIn 200ms ease both; }
.slide-up { animation: slideUp 300ms ease both; }
```

### 3.3 Skeleton Loading

```css
.skeleton {
  background: linear-gradient(90deg, var(--surface) 25%, var(--surface-raised) 50%, var(--surface) 75%);
  background-size: 200% 100%;
  animation: shimmer 1.5s infinite;
  border-radius: var(--radius-sm);
}
@keyframes shimmer { 0%{background-position:200% 0} 100%{background-position:-200% 0} }
```

Apply to: dashboard table rows, transcript segments loading, summary placeholder.

---

## Phase 4 — Interactive Features (P2)

### 4.1 Karaoke Word Highlighting

**Approach**: Highlight current segment (not word-level) during audio playback.

```javascript
// In app.js
function enoteHighlightSegment(segIndex) {
  document.querySelectorAll('.ts-segment').forEach(el => el.classList.remove('ts-active'));
  const seg = document.querySelector(`.ts-segment[data-segment-index="${segIndex}"]`);
  if (seg) {
    seg.classList.add('ts-active');
    seg.scrollIntoView({ behavior: 'smooth', block: 'center' });
  }
}
```

CSS:
```css
.ts-active { border-left-color:var(--primary) !important; background:color-mix(in srgb, var(--primary) 8%, transparent); }
```

### 4.2 Source Citation (AI → Transcript)

When user hovers AI summary claim, show source segment:

```css
.source-cite { cursor:pointer; border-bottom:1px dashed var(--primary); position:relative; }
.source-cite:hover::after {
  content:attr(data-source); position:absolute; bottom:100%; left:0;
  background:var(--surface); border:1px solid var(--border); border-radius:var(--radius-sm);
  padding:0.5rem; font-size:0.6875rem; white-space:nowrap; z-index:10;
  box-shadow:var(--shadow-lg);
}
```

### 4.3 Chapter Markers

AI segments meeting into chapters. Server returns chapter boundaries:

```json
{ "chapters": [{"start":0, "end":120, "title":"Introduction"}, ...] }
```

Rendered as clickable markers on timeline bar. Click → seek to chapter start.

---

## Phase 5 — Advanced (P3)

### 5.1 PWA
- Service worker caching static assets
- manifest.json with `display:standalone`
- Background sync for offline recordings

### 5.2 Mobile Layout
- Bottom navigation bar (4 tabs: Dashboard, Record, Meetings, Settings)
- Bottom sheet for transcript during recording
- Swipe gestures for navigation

### 5.3 Command Palette (Cmd+K)
- Single search overlay for: meetings, speakers, settings, actions
- HTMX + `hx-trigger="keydown[key==k&&ctrlKey]"`
- Fuzzy search via Fuse.js or backend endpoint

---

## Implementation Order

| Step | Phase | Effort | Depends On | Status |
|------|-------|--------|------------|--------|
| 0. Design System v4 (tokens, typography, colors, buttons) | P0 | 4h | — | ✅ Done |
| 1. Sync Go handler templates with v4 | P0 | 2h | Step 0 | ✅ Done |
| 2. Add CSS tokens + component classes to app.css | P1 | 1h | — | ✅ Partially |
| 3. Extract AI Summary inline styles → CSS classes | P1 | 2h | Step 2 | ⏳ Pending |
| 4. Extract Transcript Editor inline styles → CSS classes | P1 | 1.5h | Step 2 | ⏳ Pending |
| 5. Stats handler inline styles → CSS classes | P1 | 1h | Step 2 | ⏳ Pending |
| 6. Info panel component + HTMX lazy-load | P1 | 2h | Step 4 | ⏳ Pending |
| 7. Karaoke segment highlight | P2 | 1h | Step 4 | ⏳ Pending |
| 8. Skeleton loading states | P2 | 1h | Step 2 | ⏳ Pending |
| 9. Source citation | P2 | 2h | Step 3 | ⏳ Pending |
| 10. Chapter markers | P2 | 3h | Server + handler + CSS | ⏳ Pending |
| 11. PWA setup | P3 | 2h | — | ⏳ Pending |
| 12. Mobile responsive | P3 | 4h | Step 0, Layout CSS | ⏳ Pending |
| 13. Live transcript UX (turn merge + inline buffer) | P1 | 2h | — | ✅ Done (Aug 2026) |

---

## Design References

- **Existing**: `docs/research/ui-ux-patterns.html` (competitor analysis)
- **Existing**: `docs/ui-design-system.html` (TII philosophy, updated Jul 2026)
- **Existing**: `backend/public/DESIGN.md` (design system v4 spec)
- **Brand**: Light clean blue theme (current) + dark mode
- **Typography**: Inter (sans) + JetBrains Mono (mono) — mono chỉ dùng cho data values, tag badges
