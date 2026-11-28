# Enote Design System v4 — "Tactical Warmth" (Implemented)

> Trạng thái: **Đã hiện thực trong `app.css`** — tài liệu này mô tả hệ thống như đang chạy,
> đối chiếu trực tiếp với `backend/public/static/css/app.css`. Không còn mục "chưa làm".

---

## 1. Design Tokens (`:root` trong app.css)

### Palette

| Token | Light | Dark (`.theme-dark`) |
|---|---|---|
| `--bg` | `#f1f5f9` | `#0f172a` |
| `--surface` | `#ffffff` | `#1e293b` |
| `--surface-alt` | `#f8fafc` | `#162032` |
| `--surface-raised` | `#ffffff` | `#1e2d44` |
| `--border` / `--border-light` | `#e2e8f0` / `#cbd5e1` | `#334155` / `#475569` |
| `--text` / `--text-muted` / `--text-dim` | `#0f172a` / `#475569` / `#94a3b8` | `#f1f5f9` / `#94a3b8` / `#64748b` |
| `--primary` (cyan) | `#06b6d4`, hover `#22d3ee` | `#22d3ee`, hover `#67e8f9` |
| `--accent` (amber) | `#f59e0b`, hover `#fbbf24` | `#fbbf24`, hover `#fde68a` |
| `--success` / `--warning` / `--error` | `#10b981` / `#f59e0b` / `#ef4444` | cùng light + subtle/border riêng |

### Shadows & elevation

```
Light:  sm 0 1px 3px rgba(15,23,42,.06) · md 0 4px 12px rgba(15,23,42,.08)
        lg 0 8px 30px rgba(15,23,42,.10) · xl 0 12px 40px rgba(15,23,42,.12)
Dark:   sm .40 alpha · md .45 · lg .50 · xl .55  (đậm hơn để elevation thấy được)
```

### Radii

`--radius-sm: 6px` · `--radius: 8px` · `--radius-lg: 12px` · `--radius-xl: 16px`

### Typography scale

```
xs    0.6875rem (11px) — data, label
sm    0.75rem   (12px) — meta, caption
base  0.8125rem (13px) — body mặc định (body dùng base)
md    0.875rem  (14px) — body lớn
lg    1rem      (16px)
xl    1.25rem   (20px) — page title
2xl   1.5rem    (24px) — stat value
3xl   2rem      (32px) — hero
```

Fonts: `Be Vietnam Pro` (sans/display) · `JetBrains Mono` (mono, chỉ dữ liệu).

### Spacing scale

`--space-1..6` = 4/8/12/16/20/24px · `--space-8/10/12` = 32/40/48px.

### Data colors (JS tham chiếu qua CSS vars)

- VU meter: `--vu-1..5`
- Speaker palette: `--speaker-1..8` (app.js đọc qua `getComputedStyle`, tự thích ứng dark mode)

### Hero image (điểm nhấn cá nhân)

- File: `/vendor/img/landscape-hero.jpg` (1920×1080 JPEG, ~60KB)
- Nguồn: [Alpha Coders #1192293](https://alphacoders.com/119/1192293) — minimalist lake & mountain silhouette, license tải miễn phí. Credit ghi trong footer login.
- Dùng ở 2 chỗ:
  1. **Login hero**: full-screen `cover`, overlay gradient `color-mix(var(--bg))` theo theme để text đạt AA; `.login-card` glassmorphism (blur 20px + inner border + shadow-xl)
  2. **Sidebar texture**: đáy sidebar, opacity 7%, mask fade lên trên (`aside::after`)

---

## 2. Typography Rules (đã áp dụng)

| Element | Font | Case | Weight |
|---|---|---|---|
| Body text | sans | sentence | 400 |
| Heading h1–h3 | display, negative tracking khi lớn | sentence, `text-wrap: balance` | 600–800 |
| Card title | sans | sentence | 700 |
| Table header | sans | **sentence** (không uppercase) | 600 |
| Button | sans | **sentence** (không uppercase) | 600 |
| Stat label / `.label` | sans | sentence | 600 |
| Stat value | display | default | 800 |
| Mono data (timestamp, metrics, tags kỹ thuật DEDUP/DUAL…) | mono | default | 400–700 |

**Quy tắc bắt buộc:**
- Uppercase CHỈ cho tag/badge metadata ngắn (FILE → "Tệp", badge preset). Không dùng cho button, nav, table header, label, tiêu đề.
- Tiếng Việt có dấu hiển thị kém khi uppercase toàn bộ → mọi UI text tiếng Việt viết sentence case.
- `font-mono` chỉ cho dữ liệu/thuật ngữ kỹ thuật.

---

## 3. Component Hierarchy

### Cards
- Level 1 `.card`: surface + border + shadow-sm, hover shadow-md. KHÔNG gradient accent line mặc định (đã bỏ `.stat-card::before`). `.card-accent` giữ lại cho card cần nhấn mạnh.
- Level 2 `.stat-card`: dày đặc hơn, min-height 6.5rem, lift-on-hover.
- Level 3 Elevated (`.modal-overlay > .card`, toast): shadow-lg/xl + animation fade/scale-in.
- Hover/focus states có trên: `.tag` (button/a), `.note-item`, `.feature-item`, `.quick-card`.

### Buttons
- Font sans, sentence case, padding `0.5rem 0.875rem`.
- Variants: `.btn-primary` (solid cyan), `.btn-secondary` (outline), `.btn-ghost`, `.btn-danger`.
- Disabled thật: `.btn:disabled` → opacity .55, cursor not-allowed, pointer-events none (JS chỉ set attribute).

### Toasts
- Component CSS đầy đủ `.toast .toast-success/.toast-error/.toast-info` trong app.css; JS chỉ tạo node với class.
- Click-to-dismiss, giới hạn stack 4, auto-dismiss 3.2s, animation vào/ra qua `.is-leaving`.
- Vị trí `#toast-area` định vị trong CSS (không inline style).

### Grids (responsive)
- `.grid-2/3/4`, `.summary-grid`: `repeat(auto-fit, minmax(...))` — không còn cột cứng.
- `.toggle-grid` / `.param-grid`: auto-fit minmax 7rem/8rem.
- `.stat-grid`: auto-fill 16rem (giữ nguyên từ trước).

### Confirm dialog
- `confirmDialog(message, {confirmText})` trong app.js dựng modal từ `.modal-overlay`/`.modal-card` hiện có; thay `window.confirm()` ở bulk delete và note delete (index.html + meeting_detail.html + app.js).
- Modal có animation fade-in overlay + scale-in card.

### Dark mode
- `.theme-dark` remap đầy đủ palette + shadows + glass tokens.
- `.theme-light` có rule tường minh (set bởi JS `applyTheme`).
- JS toggle `.scrolled` lên header → có rule `header.scrolled` shadow-md.

---

## 4. Layout Spacing

| Region | Padding |
|---|---|
| Page padding | `1.25rem 1.5rem` (space-5 space-6) |
| Section gap | `0.75rem–1rem` |
| Card body | `1rem` |
| Card header | `0.75rem 1rem` |
| Sidebar item | `0.375rem 0.5rem` |

Sidebar: `13.5rem` / collapsed `3rem`; header cao `48px`, sticky + blur glass.

---

## 5. Nguyên tắc markup

- Không inline `style=` cho những gì design system có class (login, sidebar brand, user chip, bulk bar, recorder tabs, dropzone, toast area, progress bar đã token hóa). Inline style còn lại chỉ cho giá trị layout one-off.
- Utility classes (`.txt-*`, `.fs-*`, `.gap-*`…) được dùng rộng rãi trong Go handlers — coi là một phần của hệ thống, không xóa tùy tiện.
- Mọi text mới: tiếng Việt sentence case; thuật ngữ kỹ thuật (VAD, DEDUP, DIARIZATION) giữ nguyên dạng chuẩn.
