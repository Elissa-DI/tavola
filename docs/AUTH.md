# Authentication & account lifecycle

This document describes the auth surface and the contract the **frontend** must
honour. Interactive API docs are at `/swagger/index.html`.

## Two tiers

| Tier | Who | Login | Token |
|---|---|---|---|
| **Platform super-admin** | Tavola staff | `POST /api/v1/platform/auth/login` (email + password) | platform-scoped JWT (`plat: true`, no venue) |
| **Venue user** | owner + staff of one venue | `POST /api/v1/auth/login` (venue_slug + email + password) | venue-scoped JWT (roles + permissions baked in) |

The two planes never mix: a venue token gets **401** on every `/platform` route
and a platform token gets **401** on every venue route.

There is **no public self-registration**. A platform admin creates venues; each
venue's owner creates staff.

## Provisioning flow

Accounts are **always created by an admin** (platform admin for owners, owner/
manager for staff). **No password is ever generated for a human to read or
emailed.** The account is created with an unguessable random password nobody
learns; the new user receives a **"set your password" link** (the reset
mechanism) and chooses their own credential. This is strictly more secure than
mailing a temporary password.

1. Platform admin signs in and calls `POST /platform/venues` with a few core
   details + owner email. The response returns the venue and owner (no password).
   The owner is emailed a branded **set-password link** (valid for
   `AUTH_INVITE_TOKEN_TTL`, default 72h).
2. The owner clicks the link and sets a password via `POST /auth/reset-password`,
   then signs in normally. (If the link lapses, they use **forgot-password** to
   get a fresh one.)
3. Owners/managers create staff via `POST /users` (needs `users.manage`); each
   staff member is emailed the same set-password link.
4. `must_change_password` remains as defence in depth: if an account ever logs in
   while still flagged, **every protected route returns 403** until
   `POST /auth/change-password` is called (allowed meanwhile: `me`, `logout`,
   `change-password`). Setting a password via the link clears the flag.
5. If an account is provisioned but the password is still unset past
   `AUTH_TEMP_PASSWORD_GRACE` (default 72h), a reminder is emailed + posted
   in-app daily.

### Platform admins

An admin invites another with `POST /platform/admins` (name + email). The new
admin gets a link to `APP_BASE_URL/admin/set-password?token=...` (same lifetime
as an owner's invitation) and `POST /platform/auth/set-password` consumes it. No
password is ever shown or emailed. Asking for a new link cancels earlier ones.

Admins can suspend, sign out, unlock and delete each other, never themselves, and
the last active admin cannot be suspended or deleted (**409**). An admin edits
their own name at `PATCH /platform/auth/me` and manages their own sessions under
`/platform/auth/sessions`. A wrong current password on the platform plane is a
**422** as well.

### Emails

All transactional emails share one reusable, formal HTML layout
(`internal/email`): a branded header, a body you compose from small helpers
(heading / paragraph / **button** — links render as buttons, not bare anchors),
and a footer with support email, location and website. The header/footer are
driven by `BRAND_*` / `SUPPORT_EMAIL` from config, and no per-email template files
are needed. Brand name, tagline, website and support email can also be set in the
console (Settings); a blank setting falls back to the config value.

## Password reset

- `POST /auth/forgot-password` (venue_slug + email) — always returns 200 (never
  reveals whether the account exists). Emails a link to
  `APP_BASE_URL/reset-password?token=...` (token valid for `AUTH_RESET_TOKEN_TTL`).
- `POST /auth/reset-password` (token + new_password) — consumes the token,
  **revokes all sessions**, and **marks the email verified** (completing the link
  proves control of the mailbox).

### Set-password reminders

Admin-created accounts start with an unguessable random password the user never
learns; they must use the set-password link. A scheduled job nudges accounts
that still have an unchanged temporary password:

- First nudge once the account is older than `AUTH_TEMP_PASSWORD_GRACE` (72h).
- Subsequent nudges are spaced at least `AUTH_TEMP_PASSWORD_REMINDER_INTERVAL`
  (default 72h / ~3 days) apart.
- Stops after `AUTH_TEMP_PASSWORD_MAX_REMINDERS` (default 3) have been sent.

Spacing is best-effort (a run that finds a nudge due sends it); the count and
last-sent time are tracked per user, so restarts never reset or re-storm.

## Multi-factor authentication (TOTP)

MFA is optional per user and app-based (TOTP, RFC 6238). Seeds are stored
**encrypted at rest** (AES-256-GCM, key from `MFA_ENCRYPTION_KEY`); recovery
codes are stored **hashed** (SHA-256) and shown exactly once.

Enrollment (Bearer token required):

- `GET /auth/mfa` — status: `enabled`, `recovery_remaining`.
- `POST /auth/mfa/setup` — returns `secret` (base32) + `otpauth_url` for a QR
  code. MFA stays **inactive** until confirmed.
- `POST /auth/mfa/confirm` (code) — verifies the first code, activates MFA, and
  returns 10 one-time `recovery_codes`.
- `DELETE /auth/mfa` (password) — disables MFA after re-authentication (see
  [Re-authentication](#re-authentication)).
- `POST /auth/mfa/recovery-codes` (password) — regenerates recovery codes.

Login with MFA enabled is a two-step exchange (no partial session is held
server-side):

1. `POST /auth/login` returns `{"mfa_required": true, "mfa_token": "..."}`
   instead of tokens. The `mfa_token` is a 5-minute JWT carrying no roles/perms.
2. `POST /auth/mfa/verify` (mfa_token + code) exchanges it for the real token
   pair. `code` is a TOTP code **or** a recovery code (consumed on use). A wrong
   or expired code returns **401**.

`MFA_ENCRYPTION_KEY` unset → MFA endpoints are not wired (logged at startup).

## Third-party sign-in (Google / Apple)

ID-token exchange model: the frontend obtains a provider ID token and posts it;
the backend verifies signature/issuer/audience/expiry via OIDC discovery
(`OAUTH_GOOGLE_CLIENT_ID`, `OAUTH_APPLE_CLIENT_ID`). Apple's string-encoded
`email_verified` is handled.

- `POST /auth/oauth/signin` (venue_slug + provider + id_token) — signs in.
  **No auto-provisioning:** the identity signs in only if it maps to an existing
  venue user — by a prior link, or by a provider-verified email that matches a
  user the admin already created. Anything else returns **401**.
- `GET /auth/oauth/identities` — list the signed-in user's linked providers.
- `POST /auth/oauth/identities` (provider + id_token) — link a provider to the
  current account (409 if already linked elsewhere).
- `DELETE /auth/oauth/identities/{provider}` — unlink.

No provider client ID configured → sign-in endpoints are not wired.

## Email verification

Setting a password via invite/reset already marks the email verified, as does a
provider-verified OAuth sign-in. The remaining case is covered by:

- `POST /auth/verify-email/send` (Bearer) — emails a confirmation link
  (`APP_BASE_URL/verify-email?token=...`, valid 48h). No-op if already verified.
- `POST /auth/verify-email` (token) — public; consumes the token and marks the
  email verified. The same endpoint confirms a changed address, and then answers
  `{"message": "email changed", "email": "..."}`. A used or expired token is 401.

## Abuse protection — the frontend contract

**Account lockout (server-enforced, no frontend work):** after
`AUTH_MAX_FAILED_LOGINS` (default 5) consecutive failures an account is locked
for `AUTH_LOCK_DURATION` (default 15m). Login then returns **429** with
`account temporarily locked...`. A complete login resets the counter; with MFA on,
that means after the code. Wrong MFA codes and wrong passwords typed to confirm an
account change count towards the same lock. Both numbers can be changed in the
console (Settings), never below 3 failures or 1 minute, so a setting cannot switch
the lockout off. Every API instance picks a change up within a minute.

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
- `GET /account/profile` — own user, venue, roles, `member_since`, `has_password`,
  `pending_email`, linked `identities` and `is_last_owner`.
- `PATCH /account/profile` — `{first_name, last_name}`; first name is required.
- `POST /account/email` — `{new_email, password}`; starts an email change.
- `DELETE /account/email` — cancels a pending one.
- `POST /account/password-setup` — emails a set-password link to someone who has
  only signed in with Google or Apple.
- `GET /account/sessions` — list own sessions (current one flagged).
- `DELETE /account/sessions/{id}` — revoke one (ownership checked).
- `DELETE /account/sessions` — revoke all others ("log out everywhere else").
- `DELETE /account` — `{password, code}`; soft-delete + revoke all sessions. `code`
  (authenticator or recovery) is required when MFA is on. **Full data erasure is
  not implemented** yet — see [PERFECTIONISM_LEVEL_1.md](PERFECTIONISM_LEVEL_1.md).

### Re-authentication

Changing the password or email, turning MFA off, new recovery codes and deleting
the account all ask for the password again. A refusal is **422**, never 401: a 401
makes clients refresh the token and send the request again, which would count one
mistake twice. `error.code` says what is wrong:

| Code | Meaning |
|---|---|
| `wrong_password` | counts towards the account lock (429 once locked) |
| `mfa_required` | MFA is on and no code was sent; not counted |
| `mfa_invalid` | wrong or expired code; counted |
| `password_not_set` | Google/Apple only: use `POST /account/password-setup` |
| `last_owner` | the venue's only active owner cannot delete themselves |

These routes are also limited to 10 calls a minute per user.

### Changing the email

The old address stays in use until the link sent to the new one
(`/verify-email?token=...`, valid 24h) is opened. The old address is told when the
change is asked for and again when it happens. Only the latest request counts, and
changing the password cancels it.

## What an admin can do to a venue's users

Under `/platform/users/{id}`, all effective on the user's **next request**:

| Action | Effect |
|---|---|
| Suspend | Sessions revoked, sign-in returns 403 until reactivated |
| Lock (minutes) | Sessions revoked, sign-in returns 429 until it ends. Unlike the failed-login lockout, a password reset does not lift it |
| Force logout | Every session revoked: access and refresh tokens both stop working |
| Password link | Emails a set-password link |
| Reset MFA | Turns two-step sign-in off, so the user can enrol again |
| Delete / restore | Soft delete with sessions revoked; restore brings the account back |

The last active Owner of a venue cannot be suspended, locked or deleted (**409**).

## Suspended, closed and deleted venues

Only an `active`, not deleted venue is open. Otherwise its staff sessions are
revoked, sign-in returns **403** with a message naming the support email, and its
public pages return **404**. Deleting a venue needs its name typed exactly and
the admin's password. It records `deleted_at` and `purge_after` (30 days later);
the venue can be restored until then. No purge job exists yet.

## Audits

The audit interceptor records every mutating request on both planes, plus
sign-ins and failed sign-ins: who, venue, action, target type and id, status, IP
and user agent. Request bodies, passwords and tokens are never recorded. Writes go
through a bounded queue in the background, so they cannot slow or fail a request;
if the queue overflows, the loss is logged.

- Platform: `GET /platform/audits` (and `/stats`, `/actions`, `/export.csv`).
- Venue: `GET /audits` (same paths, needs `audit.view`), limited to that venue.
  Tavola admins appear there as "Tavola support", without email, IP or device.

A failed sign-in has no actor: it names the account that was tried. A password
sign-in still waiting for its MFA code is recorded as a successful sign-in, and
an OAuth sign-in cannot be tied to a person.

## Token model

- Access token (15m) carries `roles`, `perms`, `sid` (session id), `chg`
  (must-change). Roles and permissions are read from the token. Each request also
  checks that the session, the user and the venue are still allowed in.
- When someone's roles or a role's permissions change, their sessions are marked
  stale: the access token gets **401** until a refresh mints one with the new
  permissions. The web app refreshes by itself, so the change applies on the next
  action. An access token copied before that refresh keeps the old permissions
  until it expires (15m at most).
- Refresh token (7d) is rotated on every use and bound to a DB session. Replaying
  an already-rotated refresh token **revokes the session** (reuse detection).
- Logout and password reset revoke sessions server-side, so access tokens stop
  working within one session-revocation check, not only at expiry.

## Deferred to later phases

- **MFA over email/SMS OTP** — only app-based TOTP is implemented; an OTP channel
  can reuse the same challenge/verify exchange.
- **Venue review / approve-reject workflow** — its own later phase (the current
  model is admin-created venues).
