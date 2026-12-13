# Future: AI camera-based table/room occupancy

> Status: **planned, not built.** Logged here so the idea and its design hooks
> are not lost. Nothing in this document ships today.

## The idea

Today a table/room's availability is set by humans (staff mark it, a reservation
books it, the scheduled job releases an expired hold). The goal is to detect
occupancy **without human intervention**: a camera watches a table or room and an
AI model decides whether it is occupied or free, then updates the state
automatically.

Examples:
- A party leaves → the model sees the table empty → it flips to `available` with
  no one touching the tablet.
- A table is physically occupied by walk-ins → it flips to `seated` even though
  no order was taken yet.

## Why the current model already supports it

Phase 4 deliberately made **table state a single field with a single writer path**
(`TableService.SetState` / `ReleaseExpiredHolds`). Every source of truth —
manual staff action, the reservations module, the auto-release job — writes that
same `tables.state` field. The AI occupancy signal is just **one more writer**:

- It calls the same state-transition logic (likely a dedicated
  `OccupancyService` that wraps `TableService.SetState`).
- No schema change to the `tables` aggregate is required for the state itself.

So adding it later is an additive feature, not a re-architecture.

## What it will need when built

- **Ingestion:** an edge device or camera service posts occupancy events
  (table/room identifier + occupied/free + confidence + timestamp) to a new
  authenticated endpoint, or publishes to a queue the worker consumes.
- **Identity mapping:** a camera/zone → table(s) mapping. A new table column or a
  small `table_sensors` table linking a sensor id to a `tables.id`.
- **Confidence & debounce:** ignore low-confidence flips and require the signal
  to hold for N seconds, so a passing waiter doesn't mark a table seated.
- **Conflict rules:** precedence between AI, reservation holds, and manual
  overrides (e.g. a manual `out_of_service` should not be overridden by the
  camera; a booking hold should win over "looks empty").
- **Audit:** every AI-driven state change recorded in the audit trail with the
  source = `ai_occupancy`, so a human can see why a table changed.
- **Privacy:** cameras in a venue are sensitive; the model should emit only
  occupied/free, never store imagery server-side. Document retention clearly.

## Out of scope for now

No camera integration, no ML model, no occupancy endpoint, no sensor mapping are
implemented. The only thing present today is the state model and the
`table-hold-release` scheduled job, which this feature will later complement.
