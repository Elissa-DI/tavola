# Perfectionism — Level 1: Account deletion & the right to erasure

> **Status: DESIGN / DEFERRED.** This document specifies work that must be done
> *properly* later. The current code ships a **safe minimal** version (see
> "What ships now"). Do not promote the minimal version to "done" until the full
> spec below is implemented and tested. This file is the contract for that work.

## Why this exists

When a user (staff member, venue owner, or — later — a guest) asks to delete
their account, we must be able to make their personal data **untraceable**, so
that privacy regulations (GDPR Art. 17 "right to erasure", CCPA/CPRA deletion
rights, and similar) cannot be used against Tavola. "Delete" must mean the
person can no longer be re-identified from what we keep — not merely that a row
is hidden.

At the same time we must **not** destroy records we are legally required to keep
(financial/tax records tied to invoices, audit trails for security), and we must
not break referential integrity (orders, invoices, audit rows that point at a
user). The resolution is **anonymization, not hard deletion**, for everything
except free-standing personal data, which is hard-deleted.

## The two operations

1. **Soft delete (reversible, short grace period).**
   - Set `users.deleted_at = now()`, `status = 'disabled'`.
   - Revoke every session immediately (`RevokeAllForUser`).
   - The account is unusable but recoverable by support for a grace window
     (default **30 days**) in case of mistake or account takeover dispute.

2. **Erasure / anonymization (irreversible, after the grace window or on
   explicit "delete now and erase").**
   - Runs as a background job, transactionally per user.
   - After it runs, no personal data for that user remains anywhere we can join
     back to a real person.

## What must be erased vs. anonymized vs. kept

| Data | Action | Notes |
|---|---|---|
| `users.email` | **Anonymize** → `deleted+<userid-hash>@tavola.invalid` | Keep row for FK integrity; drop the real address. |
| `users.first_name`, `last_name` | **Null/blank** | |
| `users.password_hash` | **Overwrite** with a random unusable value | |
| `users` PII columns added later (phone, birthday, avatar) | **Null** | Birthday is loyalty PII — must go. |
| `sessions` | **Hard delete** | No value after erasure; contains IP/UA. |
| `password_reset_tokens` | **Hard delete** | |
| MFA secrets / recovery codes (Phase 3) | **Hard delete** | |
| OAuth identity links (Phase 3) | **Hard delete** | Unlinks Google/Apple subject ids. |
| `in_app_notifications`, notification logs | **Hard delete** for the user | Contain names/addresses in body. |
| `audit_logs.actor_user_id` | **Keep row, null the id** OR pseudonymize to a per-user random token | Security record. Must survive, but must not point at a real identity after erasure. Store a one-way `erased_actor_ref` so repeated actions by the same (now-erased) user can still be correlated internally without re-identification. |
| `orders.created_by`, `invoices.issued_by` (later phases) | **Repoint to a tombstone user** (`deleted-user` sentinel per venue) or null the id while keeping the business row | Financial/operational records stay; the human link is cut. |
| Guest loyalty data (later phase): codes, visit history, birthday | **Hard delete** the identity; keep aggregate counters only if fully de-identified | Birthday + return history is the most sensitive. |

## Required mechanics

- **Erasure must be idempotent** and resumable — a crash mid-job must not leave
  half-anonymized data. Do it in one transaction per user where possible; if the
  user's data spans too much, checkpoint per table and record progress on an
  `account_erasures` job row (`pending → running → done`, with `last_table`).
- **A tombstone/sentinel user per venue** (`status = 'deleted'`,
  `email = 'deleted-user@<venue-slug>.tavola.invalid'`) that operational FKs can
  repoint to, so venue-level reports still balance.
- **Cascade map must be exhaustive.** Every table added in any future phase that
  stores a `user_id`, a guest id, or any PII **must** be added to the table above
  in the same PR that creates it. Add a checklist item to the phase template.
- **Audit the erasure itself**: write one final audit row ("account erased")
  *before* anonymizing the actor id, referencing only the pseudonymized ref.
- **Backups**: document retention. Erasure of live data does not reach backups;
  state the backup retention window (e.g. 35 days) publicly so the backup copy
  ages out shortly after the grace window. Never restore a backup over an erased
  account without re-running erasure.
- **Export before delete** (GDPR Art. 20 portability): offer a data export
  (JSON) of the user's own data prior to erasure. Deferred with this doc.

## API surface (target)

- `DELETE /account` — authenticated self-service. Soft-deletes, revokes sessions,
  schedules erasure after the grace window. Returns the scheduled erasure date.
- `POST /account/erase-now` — optional, requires password re-entry; skips the
  grace window.
- Platform admin: `POST /platform/users/{id}/erase` — for support-driven erasure
  and legal requests, with a reason recorded in audit.
- A background worker that promotes soft-deleted accounts past their grace window
  to full erasure (scheduled job; see the reminder scheduler for the pattern).

## What ships now (the minimal, safe version)

The current `DELETE /account` endpoint does **only** step 1 (soft delete):
- marks `deleted_at`, sets `status = 'disabled'`,
- revokes all sessions,
- returns a message that full erasure is pending implementation.

It explicitly does **not** yet anonymize, because doing erasure *wrong* (missing a
table, breaking an FK, destroying a required financial record) is worse than
deferring it. The endpoint is marked in code with a `TODO(perfectionism-1)`
pointing here. **Do not claim erasure compliance until this spec is met.**

---

# Proximity notifications — "you're near us"

> **Status: DESIGN / DEFERRED.** Nothing ships for this yet. This section is the
> contract for the work when we pick it up.

## What it is

Notify a guest when they are physically **near a venue** — e.g. "You're close to
The Copper Tap — your table is ready" / "Pop in, your usual is on" — the way
retail and food apps nudge you as you approach a store. It layers on top of the
existing notification dispatcher (email / SMS / in-app) and, for this feature,
**push** as a new channel.

## Why it's deferred (and must be done *properly*)

Location is the most sensitive data we would ever touch, and getting it wrong is
a privacy and trust disaster, not just a bug:

- **Consent is explicit and revocable.** A guest must opt in per venue (or
  per "follow"), and must be able to turn it off in one tap. No proximity
  processing happens without a recorded, timestamped consent. Opt-out is
  immediate and total.
- **Never store raw location history.** We evaluate "is this guest inside the
  geofence right now?" and discard the coordinate. We persist only the *event*
  ("entered geofence at venue X at time T"), never a trail we could reconstruct
  into someone's movements. No location columns that accumulate a path.
- **Geofencing belongs on the device.** The client app registers the venue's
  geofence (center + radius) with the OS and only calls us on enter/exit. We do
  not continuously ingest coordinates server-side.
- **Rate-limit and quiet hours.** At most one proximity nudge per guest per venue
  per visit, with a cooldown (e.g. 6h) and venue-configurable quiet hours, so it
  never becomes spam. Reuses the fatigue rules we build for loyalty reminders.
- **Tie to the deletion spec.** Any consent record, device push token, or
  geofence-event row stores a `user_id`/guest id and therefore **must** be added
  to the erasure cascade table above in the same PR that creates it.

## Rough shape (when built)

- A venue carries an optional location (lat/lng + radius) — likely folded into the
  venue or a `venue_locations` table; multi-site venues get several.
- Guest opt-in + device push tokens (new `push_tokens`, `proximity_consents`).
- `ChannelPush` added to the notification dispatcher with a provider adapter
  (APNs / FCM) behind an interface, the same way payments get a provider base in
  Phase 6.
- A thin ingest endpoint for the device's geofence enter/exit event →
  consent + cooldown + quiet-hours check → dispatch → record the event only.

## Minimal acceptance before calling it "done"

Opt-in recorded, opt-out instant and honoured, no raw coordinate ever persisted,
cooldown + quiet hours enforced, and every new table wired into the erasure
cascade.

---

# Loyalty occasion calendar — locale-aware special dates

> **Status: DESIGN / DEFERRED.** Phase 7 ships owner-defined, *manual*
> date-range campaigns (the owner picks the start/end dates themselves). The
> **auto-populated global holiday calendar** described here is deferred and must
> be done carefully — this section is its contract.

## What it is

An owner-side calendar that pre-knows recognizable occasions — Christmas, New
Year, Valentine's Day, and the like — so the owner can attach a loyalty
promotion to one in a click ("20% off on Valentine's Day") instead of typing
dates. The promotion engine from Phase 7 is the same; only the *date source*
differs (a known-occasion catalog instead of a hand-typed range).

## Why it must be done carefully (the hard part)

Holidays are **not universal**, and getting this wrong is embarrassing or
offensive, not just buggy:

- **Different countries, different days.** Independence days, national holidays
  and bank holidays differ per country; a date that is a holiday in one place is
  an ordinary workday in another. The calendar must be **per-country (and often
  per-region/state)**, never a single global list.
- **Movable and non-Gregorian dates.** Easter moves every year; Eid al-Fitr /
  Eid al-Adha follow the lunar Hijri calendar; Lunar New Year, Diwali, Hanukkah,
  Orthodox Christmas (Jan 7) and others don't sit on a fixed Gregorian date. These
  need a real calendar/ephemeris source, not hardcoded month/day pairs.
- **Religious and cultural sensitivity.** Occasions carry meaning. Surfacing the
  wrong set for a venue's locale, or mixing religious observances a venue doesn't
  observe, is a trust problem. The owner must be able to curate: enable/disable
  individual occasions and add their own local ones.
- **Timezone and date-boundary correctness.** "On Christmas" means the venue's
  local calendar day, across DST and the venue's timezone — tie it to the venue's
  location, reusing whatever timezone the venue carries.

## Rough shape (when built)

- A curated occasion dataset keyed by country/region, with a type per entry
  (fixed Gregorian, movable religious, lunar, national) and a year-resolver that
  computes the actual date for a given year (library-backed, not hand-maintained).
- Venue picks its country/locale (likely folded into the venue profile); the
  calendar shows that locale's occasions, each individually toggleable, plus
  owner-added custom occasions.
- Selecting an occasion creates a Phase 7 promotion bound to the resolved date(s)
  for the current/next year, with the usual active/disable, caps and eligibility.
- Recomputed annually for movable dates; never assume last year's date.

## Minimal acceptance before calling it "done"

Occasions resolve correctly per country for the current year (including at least
one movable/lunar case verified), dates respect the venue's timezone, the owner
can curate (enable/disable/add) rather than being shown a fixed global list, and
no occasion is shown for a locale it does not belong to.

---

# Subscriptions & control plane — the deferred refinements

> **Status: DESIGN / DEFERRED.** Phase 9 ships the packages, per-venue
> subscriptions, the authoritative entitlement resolver, hard feature gating
> (402 upgrade-required / 403 owner-off), manual billing, and dedicated-instance
> *state tracking*. The three items below are deliberately left for later; the
> shipped version is safe without them, but none may be called "done" until met.

## 1. Dedicated-instance infra automation

Phase 9 records the provisioning lifecycle (`none → requested → in_progress →
active → failed`) and flips the venue to `deployment = dedicated` when marked
active — but a human drives those transitions. The real thing must **actually
provision** the isolated deployment: stand up a dedicated database (and
optionally Redis/host) from the control plane, run migrations against it, move or
seed the tenant's data, cut traffic over, and verify health — all idempotent and
resumable, with rollback on failure. Until that exists, `active` means "an
operator did it by hand," not "the platform did it." Tie each provisioned
resource's teardown to venue closure, and never leave an orphaned dedicated DB.

## 2. Quota enforcement (counts), not just storage

Packages carry quotas (`stations`, `staff`, `ai_messages_month`, …) and the
resolver exposes them, but Phase 9 does **not** block an action for exceeding a
count — it only stores and surfaces the limit. Proper enforcement must check the
live count against the entitled quota at the point of creation (e.g. refuse a new
station past the package limit with a clear upgrade path), handle the metered
quotas (AI messages/month) with a real usage counter and reset window, and treat
an absent/`-1` quota as unlimited. Do this in one shared helper so every quota is
checked the same way and fails closed. Downgrades need a policy: what happens to
the 6th station when a venue drops to a 2-station plan (grandfather, disable, or
block the downgrade) — decide and enforce it.

## 3. Grace-window read/write split + distributed cache invalidation

Two correctness refinements for the enforcement path:

- **Read vs write during `past_due`.** The design (§4) says a `past_due`/
  `canceled` venue keeps **read** access during the grace window while non-core
  **writes** are blocked. Phase 9 implements the simpler, safe version: optional
  features apply in full during the grace window, then collapse to core only.
  The finer read-allowed/write-blocked distinction per optional module is the
  deferred refinement.
- **Cross-process cache invalidation.** The entitlement resolver caches per venue
  in-process and invalidates via a generation counter on every mutation — correct
  for a single instance. Running multiple API instances needs a shared signal
  (Redis pub/sub or a short TTL plus a versioned key) so a package or subscription
  change invalidates every instance's cache, not just the one that served the
  write. Until then, a change can take up to the 60s TTL to appear on other
  instances.

## Minimal acceptance before calling each "done"

Provisioning: a dedicated instance is created, migrated, health-checked and torn
down entirely by the control plane, idempotently. Quotas: every metered and
counted limit is enforced at the action, fails closed, and has a defined
downgrade policy. Enforcement path: grace-window reads/writes behave per §4 and
entitlement changes propagate across all instances within seconds.
