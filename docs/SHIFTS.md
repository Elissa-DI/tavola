# Shifts and staff

Shift management lets a venue plan who works when. People go on and off shift by
themselves, and a manager can see who worked.

## Switching it on

`shifts` is an optional feature that needs `staff` (`Requires` in the feature
catalog, `internal/domain/entitlement.go`).

- The plan must include both. A plan with shifts but no staff has no shifts.
- The owner turns it on with `POST /subscription/toggle`. Turning shifts on
  without staff is refused, and so is turning staff off while shifts is on.
- Without the plan `/shifts/*` answers 402. With the plan but turned off, reads
  work and report `"enabled": false`, edits answer 403, and nobody is switched on
  or off automatically: the manual switch works as it always did. Rosters are
  kept.

## The model (migration 000019)

| Table | What it holds |
|---|---|
| `shift_templates` | A named shift: start and end minute, colour, days it runs, break, people needed, whether it switches waiters on |
| `shift_assignments` | One person on one template: weekdays between a first and an optional last day. A single day has the same first and last day |
| `shift_exceptions` | One changed day of one assignment: `off`, or `swap` with the person who takes it |
| `shift_attendance` | One row per person per worked shift, with the planned times copied in |

`venues.timezone` (default `Africa/Kigali`) is the clock shift times are read on.
Instants are built per calendar day, so a shift keeps its wall-clock time across
daylight saving changes. An end before the start means the next morning, and the
shift belongs to the day it starts. All of this is pure code in
`internal/domain/shift.go`, tested in `shift_test.go`.

A template's `days` say when it needs cover (they drive the coverage gaps and are
the suggested days when assigning). They do not stop anyone being assigned on
another day.

Nobody can be booked twice. Every edit locks the venue's roster, applies the
change in memory, and is refused with 409 and both shift names if two of a
person's shifts overlap, today's finished shifts included.

## Going on and off shift

`ShiftService.RunSync` runs every minute, and the same code runs straight after
every roster edit and whenever somebody is suspended, activated, removed or
restored.

1. Resolve who is on a shift now.
2. No attendance row yet: write one and switch the person on.
3. Row open but the shift is over, or no longer theirs: close it and switch the
   person off.

The switch is `waiter_availability`, the one waiters use by hand and order
dispatch reads. It is only touched for people with `orders.create`, on templates
with `takes_orders`.

- **By hand wins.** The switch changes only at a start or an end. A change made by
  hand after that moment stays until the next one.
- **Safe to repeat.** One row per assignment, day and person makes a second run,
  or a second server, a no-op.
- **Survives restarts.** A start or end missed while the API was down is applied
  on the next run, stamped with the planned time. A shift that both started and
  ended while it was down leaves no attendance row.
- Suspended and removed people are never switched on.

Attendance is derived, not punched. Clock-in is the planned start, or the moment
of the roster edit if that came later. `close_reason` is `ended`, `left_early`
(they had switched off by hand, at that time) or `removed`.

## Endpoints

| Route | Permission |
|---|---|
| `GET /me/shifts` | any signed-in staff member, their own only |
| `GET /shifts/roster?week=YYYY-MM-DD` | `shifts.view` |
| `GET /shifts/attendance?from=&to=` | `shifts.view`, up to a year, last 30 days by default |
| `GET /shifts/people/:id` | `shifts.view` |
| `PUT /shifts/settings` `{timezone}` | `shifts.manage` |
| `POST /shifts/templates`, `PUT` and `DELETE /shifts/templates/:id` | `shifts.manage` |
| `POST /shifts/assignments` | `shifts.manage` |
| `DELETE /shifts/assignments/:id?from=` | `shifts.manage` |
| `PUT /shifts/exceptions` | `shifts.manage` |
| `DELETE /shifts/assignments/:id/exception?date=` | `shifts.manage` |
| `POST /shifts/copy-week` `{from_week, to_week}` | `shifts.manage` |

- Assigning takes `user_ids`, `template_id` and either `dates`, or `days` with
  `start_date` and an optional `end_date`. It saves everything or nothing.
- Removing an assignment ends it from a date. Earlier days stay.
- A swap may name `in_return`, a shift of the other person that is taken back.
- Copying a week repeats its single-day shifts. Weekly patterns already repeat.
  Shifts that clash or belong to people who left are skipped and listed.
- Deleting a template lets a shift that already started today finish.

Each save sends each affected person one in-app notification linking to
`/shifts/mine`. The person who made the change is not notified.

## Staff

| Route | Permission |
|---|---|
| `GET /users?removed=true`, `GET /users/:id` | `users.view` (removed people need `users.manage`) |
| `POST /users`, `PATCH /users/:id` | `users.manage` |
| `PATCH /users/:id/status`, `DELETE /users/:id`, `POST /users/:id/restore` | `users.manage` |
| `POST /users/:id/logout`, `POST /users/:id/resend-invite` | `users.manage` |

`GET /users/:id` includes devices for holders of `users.manage` and recent
changes for holders of `audit.view`.

- Nobody hands out a role that can do more than they can. This is checked against
  the database, not the token.
- Only an owner changes an owner or makes one, and the last active owner cannot
  be suspended, removed or demoted.
- Nobody changes their own roles or status here.
- Permissions live in the access token, so a role change expires the person's
  tokens. Their devices refresh and pick up the new permissions without signing in
  again. Suspending, removing and signing out revoke the sessions.
- Removal is a soft delete. Restoring gives back the same roles and shifts.
