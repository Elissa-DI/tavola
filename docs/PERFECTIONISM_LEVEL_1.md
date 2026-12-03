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
