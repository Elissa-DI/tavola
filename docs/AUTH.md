# Authentication & account lifecycle

This document describes the auth surface and the contract the **frontend** must
honour. Interactive API docs are at `/swagger/index.html`.

## Two tiers

| Tier | Who | Login | Token |
|---|---|---|---|
| **Platform super-admin** | Tavola staff | `POST /api/v1/platform/auth/login` (email + password) | platform-scoped JWT (`plat: true`, no venue) |
| **Venue user** | owner + staff of one venue | `POST /api/v1/auth/login` (venue_slug + email + password) | venue-scoped JWT (roles + permissions baked in) |

There is **no public self-registration**. A platform admin creates venues; each
venue's owner creates staff.

## Provisioning flow

1. Platform admin signs in and calls `POST /platform/venues` with the venue
   details + owner email. The response includes a **one-time `temp_password`** —
   relay it to the owner out of band.
2. The owner signs in with the temp password. Their token carries
   `must_change_password: true`; **every protected route returns 403** until they
   call `POST /auth/change-password`. Allowed meanwhile: `me`, `logout`,
   `change-password`.
3. After changing the password the client should **refresh** (or re-login) to get
   a token without the `must_change` flag.
4. Owners/managers create staff the same way via `POST /users` (needs
   `users.manage`); each staff member gets their own temp password (emailed) and
   the same forced-change flow.
5. If a temp password is left unchanged past `AUTH_TEMP_PASSWORD_GRACE` (default
   72h), a reminder is emailed + posted in-app daily.

## Password reset

- `POST /auth/forgot-password` (venue_slug + email) — always returns 200 (never
  reveals whether the account exists). Emails a link to
  `APP_BASE_URL/reset-password?token=...` (token valid for `AUTH_RESET_TOKEN_TTL`).
- `POST /auth/reset-password` (token + new_password) — consumes the token and
  **revokes all sessions** for that user.

## Abuse protection — the frontend contract

**Account lockout (server-enforced, no frontend work):** after
`AUTH_MAX_FAILED_LOGINS` (default 5) consecutive failures an account is locked
for `AUTH_LOCK_DURATION` (default 15m). Login then returns **429** with
`account temporarily locked...`. A successful login resets the counter.

**Captcha gating (needs frontend):** failures are also counted per
**IP + device fingerprint**. Once a client crosses `AUTH_CAPTCHA_AFTER` (default
2) recent failures, the next login must include a captcha.

- The frontend sends a stable device fingerprint on every login request in the
  **`X-Device-Fingerprint`** header (e.g. a hash of durable device/browser
  signals). Combining it with the IP means a botnet that rotates IPs but retries
  each credential only twice still converges on a captcha requirement.
- When a captcha is required, login returns **400** with body
  `{"error": {"captcha_required": true}}`. The frontend then renders the captcha
  widget and resubmits the same login with `captcha_token` set.
- `CAPTCHA_ENABLED=false` (dev) accepts any non-empty token. In production,
  implement `captcha.Verifier` for the chosen provider (Turnstile / reCAPTCHA /
  hCaptcha) and set `CAPTCHA_PROVIDER` + `CAPTCHA_SECRET`.

The captcha counter lives in Redis and **fails open**: if Redis is down, no
captcha is forced (the DB-backed lockout still applies).

## Sessions & account

All under `/api/v1`, Bearer token required:

- `GET /auth/me` — current principal (ids, roles, permissions, must_change flag).
- `POST /auth/change-password` — revokes every *other* session.
- `GET /account/sessions` — list own sessions (current one flagged).
- `DELETE /account/sessions/{id}` — revoke one (ownership checked).
- `DELETE /account/sessions` — revoke all others ("log out everywhere else").
- `DELETE /account` — soft-delete + revoke all sessions. **Full data erasure is
  not implemented** yet — see [PERFECTIONISM_LEVEL_1.md](PERFECTIONISM_LEVEL_1.md).

## Token model

- Access token (15m) carries `roles`, `perms`, `sid` (session id), `chg`
  (must-change). Authorization is read from the token — no per-request DB lookup.
  Permission/role changes take effect on the next refresh.
- Refresh token (7d) is rotated on every use and bound to a DB session. Replaying
  an already-rotated refresh token **revokes the session** (reuse detection).
- Logout and password reset revoke sessions server-side, so access tokens stop
  working within one session-revocation check, not only at expiry.

## Deferred to later phases

- **MFA** (TOTP + email/SMS OTP, recovery codes) — Phase 3.
- **Third-party sign-in** (Google OIDC, Apple) — Phase 3.
- **Venue review / approve-reject workflow** — its own later phase.
