# Authentication & Account Security — AI Build Prompt

> **How to use this document:** Hand this file to an AI coding assistant as the specification
> for the **authentication, authorization and account-security layer** of a backend. It is a
> **generic, technology-agnostic blueprint** — it names no company, product, framework, database
> or language. It lists the endpoints to build, the processes behind them, and the security
> concerns to address, **in words only (no code)**. When you use it, tell the assistant your
> stack, your tenancy model, and which optional sections apply; it should build only what you
> confirm and must not invent product features.

---

## 1. Principles (read first)

- **Least privilege by default.** Every identity gets only the permissions it needs; new
  endpoints are denied unless explicitly granted.
- **Fail closed on authentication, fail open on convenience.** A broken auth check must reject;
  a broken rate-limit/abuse check (e.g. cache outage) should allow traffic rather than lock
  everyone out — but never at the cost of the hard security guarantees.
- **Never transmit a human-usable secret you could avoid sending.** Prefer emailing a
  **one-time action link** (set/reset password) over emailing a password.
- **Don't leak existence.** Login, password-reset and lookup responses must not reveal whether
  an account/email exists.
- **Short-lived credentials, revocable sessions.** Access tokens expire quickly; a server-side
  session record allows immediate revocation (logout, password change, admin kill).
- **Everything sensitive is audited.** Who did what, when, from where, and whether it succeeded.
- **Secrets live only in configuration/secret stores**, never in code, logs, responses, emails,
  version control, or client-visible payloads.

---

## 2. Account provisioning models

Decide up front **how accounts come into existence**. Support one or a mix:

1. **Self-service registration.** Anyone can create an account. Requires email verification and
   strong anti-abuse (bot defence, rate limits). Highest fraud surface.
2. **Admin/invite-created (recommended for B2B / staff systems).** An administrator creates the
   account; the user never receives a password. Instead the system creates the account with an
   **unguessable random password nobody learns** and emails a **set-password link** (the same
   mechanism as password reset, with a longer expiry). The user sets their own password and
   signs in. This removes "password handed over" risk and casual sign-up abuse.
3. **Tiered administration.** A higher **platform/super-admin tier** (operator staff) that sits
   **above** tenant/organization boundaries and provisions tenants + their first owner. This
   tier has its own credential store, its own sessions, and its own login surface, isolated from
   ordinary users so a compromise of one tier does not reach the other.

For any tenant/multi-organization system: every user record carries its tenant id, all lookups
are tenant-scoped, and a user's email is unique **within** a tenant (not necessarily globally).

---

## 3. API surface (endpoints to provide)

Group and name to taste; the capabilities matter. Mark each as **public** or **authenticated**.

### 3.1 Session & tokens
- **Log in** (public): accept identifier (+ tenant selector if multi-tenant) and password;
  return an access token, a refresh token, token lifetime, and flags (e.g. "must change
  password", "MFA required").
- **Refresh tokens** (public, presents refresh token): rotate and return a new pair.
- **Log out** (authenticated): revoke the current session.
- **Who am I / current principal** (authenticated): return identity, tenant, roles,
  permissions, and account flags — used by clients right after login.

### 3.2 Password lifecycle
- **Change password** (authenticated): verify current password, set a new one.
- **Forgot password** (public): request a reset; always returns success regardless of whether
  the account exists; emails a one-time reset link if it does.
- **Reset password** (public, presents reset token): consume the token, set a new password.
- **Set initial password** (public, presents invite token): the admin-created-account path;
  same as reset but from an invite link with a longer expiry.

### 3.3 Email / contact verification
- **Verify email** (public, presents verification token).
- **Resend verification** (public or authenticated), rate-limited.

### 3.4 Multi-factor authentication (MFA) — optional module
- **Begin enrollment** (authenticated): for an authenticator app (TOTP) return a shared secret /
  provisioning URI; for email/SMS OTP, send a code.
- **Confirm enrollment** (authenticated): verify a first code; activate MFA.
- **MFA challenge at login** (public, continues a pending login): verify a code to complete sign-in.
- **Recovery codes**: issue a set at enrollment; allow consuming one as a fallback; allow
  regenerating.
- **Disable MFA** (authenticated, re-auth required).

### 3.5 Third-party / federated sign-in (SSO) — optional module
- **Begin OAuth/OIDC** (public): redirect/authorization start for each provider (e.g. Google,
  Apple).
- **Callback** (public): validate the provider's response/ID token, then either sign in a linked
  account, link to the current account, or provision a new one per policy.
- **Link / unlink a provider** (authenticated): manage connected identities; never allow
  removing the last sign-in method.

### 3.6 Account & session self-service
- **List my sessions** (authenticated): show devices/sessions with the current one marked.
- **Revoke one session** (authenticated): ownership-checked.
- **Revoke all other sessions** (authenticated): "log out everywhere else".
- **Delete my account** (authenticated): see §5 erasure.

### 3.7 User & role administration (within a tenant)
- **Create user / send invite** (authenticated, permission-gated): provisions an account and
  emails a set-password link; assign roles.
- **List users**, **enable/disable user**, **remove user** (soft delete).
- **List roles**, **create/edit role**, **assign permissions**, **assign roles to users**.

### 3.8 Platform/super-admin (if the tiered model is used)
- **Platform login / refresh / logout / change-password** (separate surface).
- **Create tenant + owner**, **list tenants**, **suspend/reactivate tenant**.
- **Administrative erasure** for legal/support requests (recorded with a reason).

---

## 4. Core processes (behaviour behind the endpoints)

- **Login.** Look up the account; **always perform the password hash comparison even when the
  account is absent** (compare against a dummy hash) so timing cannot reveal existence. Reject
  locked or disabled accounts. On success, reset the failure counter and create a session.
- **Account lockout.** Count consecutive failures per account; after a threshold, lock for a
  cool-off period; a successful login clears it. This is enforced in durable storage, not only
  in a cache.
- **Bot / credential-stuffing defence.** Independently of per-account lockout, track failures by
  **client fingerprint = network address + a client-supplied device fingerprint**. After a small
  number of failures, require a **CAPTCHA** on subsequent attempts. Combining address and device
  fingerprint catches a botnet that rotates addresses but retries each credential only a couple
  of times (so per-account lockout alone would miss it) and one address spoofing many
  fingerprints. The CAPTCHA requirement is signalled to the client in the login response; the
  client then presents a challenge and resubmits with a solution token the server verifies with
  the provider. This counter may live in a cache and **fail open**.
- **Token issuance & refresh.** Access tokens are short-lived and carry the identity, tenant,
  session id, roles/permissions (so authorization needs no per-request datastore lookup) and
  account flags. Refresh tokens are long-lived, **bound to a server-side session**, and
  **rotated on every use**. Store only a hash of the refresh token.
- **Refresh reuse detection.** If a presented refresh token does not match the current stored
  value for an otherwise-active session, treat it as theft: **revoke the whole session** so
  neither the attacker nor the victim can continue.
- **Forced password change.** An account flagged "must change" can authenticate but is blocked
  from all protected routes except the change-password / self / logout endpoints until it
  complies. The flag is carried in the access token and cleared when a password is set.
- **Invite / set-password.** On admin creation, generate an unguessable random password, store
  only its hash, and email a one-time set-password link (longer expiry than a normal reset).
- **Forgot / reset.** Issue a single-use, time-limited, hashed token; email the raw token in a
  link; on reset, verify usability, set the password, mark the token used, and **revoke all of
  the user's sessions**.
- **Email verification.** Same single-use token pattern; gate sensitive actions on a verified
  contact where appropriate.
- **MFA.** Standard TOTP (shared secret, time-window codes with small drift tolerance) and/or
  delivered OTP; store secrets encrypted; store recovery codes hashed; require a fresh factor or
  re-auth to change security settings.
- **Federated sign-in.** Validate provider tokens (issuer, audience, signature, expiry, nonce);
  map the provider subject to a stored identity link; apply a clear policy for auto-provisioning
  vs. requiring an existing account.
- **Session revocation checks.** Sensitive routes verify the session is still active (not
  revoked/expired) in addition to validating the token, so logout and password changes take
  effect before token expiry.

---

## 5. Account deletion & right to erasure

Two distinct operations:

1. **Soft delete (reversible):** mark the account deleted/disabled, revoke all sessions, keep a
   short grace window for mistake/dispute recovery.
2. **Erasure / anonymization (irreversible, after the grace window or on explicit request):**
   make the person **non-re-identifiable**. Hard-delete free-standing personal data (sessions,
   reset/verification tokens, MFA secrets, federated links, personal notifications); **anonymize**
   rows that must survive for integrity or legal reasons (financial/operational records, audit
   trail) by nulling or pseudonymizing identifiers and repointing operational foreign keys to a
   per-tenant tombstone identity. Keep an exhaustive cascade map and **add every new table that
   stores personal data to it in the same change that creates the table**. Audit the erasure
   itself before anonymizing the actor reference. State backup-retention windows so backup copies
   age out shortly after the grace window; never restore over an erased account without
   re-running erasure. Offer a data export before erasure (portability).

> Ship soft-delete first; do erasure only once the cascade map is complete — a half-done erasure
> that breaks integrity or misses a table is worse than a clearly-scoped deferral.

---

## 6. Security issues to handle / care about (checklist)

- **Password storage:** a slow, salted adaptive hash (bcrypt/scrypt/argon2) at a sensible cost;
  never reversible encryption; never plaintext anywhere (incl. logs).
- **Password policy:** sensible minimum length and maximum length (to bound hashing cost);
  consider breached-password screening; avoid composition rules that push users to weak patterns.
- **Transport:** TLS everywhere; secure cookie attributes if cookies are used.
- **Token security:** strong signing keys from config; validate signature, issuer, audience,
  type and expiry; distinguish access vs refresh vs action tokens; keep access tokens small and
  short-lived; store only hashes of refresh/reset/verify tokens.
- **Session management:** server-side revocation; rotation; reuse detection; cap session
  lifetime; let users see and kill sessions.
- **Brute force & stuffing:** per-account lockout **and** per-fingerprint throttling + CAPTCHA
  escalation; exponential backoff where useful.
- **Account enumeration:** uniform responses and timing for login, forgot-password, resend,
  and lookups.
- **Authorization:** enforce roles/permissions on every protected route; enforce tenant scoping
  on every record access (no cross-tenant reads/writes); re-check ownership on "operate on my own
  resource" endpoints.
- **CSRF:** required if using cookie-based auth; bearer-token APIs are generally exempt but must
  not also accept ambient cookies.
- **Input validation & output encoding:** validate/normalize all input (emails lower-cased and
  trimmed); encode anything reflected into HTML/emails to prevent injection.
- **Rate limiting:** on auth, reset, resend, OTP and other abusable endpoints.
- **Email/SMS as attack surface:** never put secrets or sensitive data in message bodies beyond a
  one-time action link; rate-limit sends; expire links quickly; one-time use; bind reset to the
  account, not guessable.
- **Secrets & config:** all keys/passwords from a secret store or environment, never committed;
  refuse to start in production with default/placeholder secrets or wildcard CORS.
- **Audit & monitoring:** record logins (success/failure), lockouts, password changes, resets,
  MFA changes, role/permission changes, admin provisioning and erasure; alert on anomalies.
- **Privilege separation:** isolate any super-admin/operator tier (separate credentials,
  sessions, surface); require re-authentication for high-risk actions.
- **Dependency & supply-chain hygiene:** keep auth libraries current; prefer vetted, standard
  implementations over bespoke crypto.
- **Clock & token drift:** small allowed drift for TOTP and token validation; reject the rest.
- **Data minimization:** collect only needed personal data; have an erasure plan from day one.

---

## 7. Notifications & transactional email

- One **reusable email layout** with a configurable header and footer driven by **props**
  (brand name, tagline, support email, location/address, website). Change branding without
  editing per-email templates.
- A **body composed from small primitives** (heading, paragraph, muted note, and a **button**),
  so a new email is a few lines of content, not a new file. **Links appear as buttons**, not bare
  URLs, so the primary action is obvious.
- **Formal, accessible, broadly-compatible** rendering (table-based layout, inlined styles),
  readable on common mail clients.
- Deliver through a channel-agnostic notifier so the same message can fan out to email / SMS /
  in-app, each failing independently, with every attempt recorded. Keep in-app/SMS copies plain;
  use the rich layout for email.

---

## 8. Configuration knobs (expose as settings)

Access/refresh token lifetimes; signing key(s) and issuer; max failed logins and lock duration;
failures-before-CAPTCHA threshold; reset-token and invite-token lifetimes; grace window before
provisioned-but-unset accounts are reminded; account soft-delete grace window; password min/max
length; CAPTCHA provider + secret; email branding props and the base URL used to build links;
feature flags for MFA and each SSO provider.

---

## 9. Suggested build order (phasing)

1. **Core:** provisioning model, login, refresh (rotation + reuse detection), logout, current
   principal, roles/permissions, server-side sessions, audit.
2. **Lifecycle & hardening:** invite/set-password, change/forgot/reset, forced change, lockout,
   CAPTCHA gating, rate limiting, constant-time login, session self-service, soft-delete.
3. **MFA** and **third-party / SSO** (each self-contained).
4. **Full erasure** per the cascade map; data export.

Build each phase to compile and run, verify it end-to-end, and only then move on.

---

## 10. Acceptance checklist (verify before "done")

- Login rejects unknown/locked/disabled accounts identically and in constant time.
- Lockout triggers at the configured threshold and clears on success.
- CAPTCHA is demanded after the configured failures and verified server-side.
- Refresh rotates; replaying an old refresh token fails **and** kills the session.
- Logout and password reset stop existing access tokens from working (revocation).
- Forced-change blocks all but the allowed endpoints until resolved.
- Forgot-password and user lookups never reveal account existence.
- No secret (password, raw token, signing key) appears in logs, responses, emails, or VCS.
- Every protected route enforces authentication, authorization, and tenant scoping.
- Sensitive actions are audited; admin/operator tiers are isolated.
- Account deletion at minimum soft-deletes and revokes sessions; erasure (when built) leaves no
  re-identifiable personal data while preserving required records.
