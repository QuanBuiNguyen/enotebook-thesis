# Workspace teal — E-Notebook

Approved direction: [UI refresh design](docs/ui-refresh-2026-09-22-design.md).
Implementation source of truth: `backend/public/static/css/app.css` (v5).

## Tokens

| Role | Light | Dark |
|---|---|---|
| Background | `#f3f6f6` | `#101e21` |
| Surface | `#ffffff` | `#182a2e` |
| Text | `#172f32` | `#edf5f4` |
| Secondary text | `#465f62` | `#bfd0d1` |
| Metadata | `#5c7073` | `#a0b7b9` |
| Primary | `#0f766e` | `#5eead4` |
| On primary | `#ffffff` | `#102e2b` |
| Sidebar | `#103e40` | `#112f32` |

Use CSS variables, including `--on-primary`, instead of assuming white text on every primary button. Use semantic success/warning/error tokens for status.

## Typography and layout

- Local Be Vietnam Pro; body 15px, metadata 12–13px, transcript 16px. Mono is for timestamps and numerical data.
- Sidebar 240px; collapsed 72px. Drawer below 768px with backdrop, Escape, focus containment and inert background.
- Light neutral work surfaces, restrained borders, 10–12px radii. Content hierarchy comes from spacing and type.
- Login has two columns on desktop and one below 1024px. Transcript and recorder side panels stack below 1024px.
- Tables scroll inside `.table-scroll`; do not clip page overflow to hide layout defects.
- Touch controls generally 44px on mobile. Preserve visible focus, labels and reduced-motion behavior.
- Keep existing HTMX IDs/events and Alpine state. New UI must work after partial swaps and theme changes.

## Scope

Shared shell, login, dashboard, recorder, meeting detail, forms and administration tables. No replacement frontend framework, screenshot-based interface, or new runtime dependencies.
