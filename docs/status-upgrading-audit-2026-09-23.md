# Upgrading Status Audit - 2026-09-23

## Audit Report

Production `https://192.168.200.35:8443/` with `admin/admin` showed 12 accessible meetings for org 1. Two meetings had `status=upgrading`:

- `id=207`, title `giao ban`, source `meeting`
- `id=205`, title `abc`, source `meeting`

Dashboard status metrics counted both rows as pending because `getDashboardMetricsForScope` sent every unknown status to `PendingCount`. The meeting history table rendered the same rows as completed because `GetMeetingsTable` defaulted unknown statuses to `Hoàn thành`.

## Research Summary

- Community Standard: use explicit status mapping at presentation boundaries so persisted workflow states do not fall into misleading defaults.
- Community Standard: Go supports multiple expressions in one `case` clause, so `case "processing", "upgrading":` is the idiomatic small fix. Source: official Go language specification, switch statements: https://go.dev/ref/spec#Switch_statements

## Files Modified

- `backend/internal/handlers/meeting_handler.go`
- `backend/internal/handlers/phase4_handler_test.go`

## Design Decisions

- Treat `upgrading` as an active processing state in dashboard metrics and meeting history.
- Keep the existing four dashboard buckets: completed, processing, pending, failed.
- Add a regression test covering both metrics and table HTML for `upgrading`.

## Trade-offs

- This does not add a separate `Đang nâng cấp` chart bucket. It keeps the UI simpler and answers the current mismatch.
- Existing `upgrading` detail pages still keep their richer polling behavior.

## Known Limitations

- The fix is in local source only until deployed.
- Production data still has two `upgrading` meetings, and production will continue to show the old mismatch until the backend is rebuilt/restarted.

## Verification

- `go test ./internal/handlers -run TestUpgradingMeetingsRenderAsProcessing -count=1`
- `go test ./internal/handlers -count=1`
- `go test ./... -count=1`
- `git diff --check`

## Next Steps

- Deploy the backend so production history and dashboard chart classify `upgrading` consistently.
