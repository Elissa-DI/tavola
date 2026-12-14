# Tavola — V1 System Design

> **Status:** Draft v1 · **Date:** 2026-12-03
> Modular, multi-tenant, AI-powered hospitality platform for restaurants **and** bars.
> This document is the product + architecture north star. The Go backend skeleton
> in this repo implements the foundation described in §8.

---

## 1. Vision in one paragraph

Tavola lets any venue — a restaurant, a bar, or a mix — sign up, create its profile,
and run its floor from one system: menu, tables, orders, kitchen/bar stations, waiters,
invoices, reviews, staff, loyalty, and an AI assistant guests can talk to instead of
reading a paper menu. Everything beyond the core is a **module the venue turns on or off**.
Tavola is sold as a **subscription**, with two deployment shapes: a shared multi-tenant
pool (default) and a fully **dedicated/isolated** instance for venues that want their own system.

---

## 2. Core principles

1. **Modular by default.** Core modules (orders, tables, menu) are always on. Everything
   else (loyalty, free appetizer, AI chat, reviews, staff management, remote ordering) is
   a toggle per venue. A venue only sees and pays for what it enables.
2. **Multi-tenant first, dedicated when needed.** Same codebase serves the pool and the
   isolated deployments. Tenancy is enforced in every query, not just by convention.
3. **Role & permission driven.** Default roles ship out of the box; venues create custom
   roles when the defaults aren't enough. Permissions are granular and checked server-side.
4. **AI as an assistant, never a gatekeeper.** AI powers menu Q&A, suggestions, and the
   bot — but the system is fully usable with AI disabled.
5. **A venue is not always a restaurant.** The domain word is **Venue**; it can be a bar,
   restaurant, café, or hybrid with multiple service stations.

---

## 3. Tenancy & deployment model

| Shape | Who it's for | How it works |
|---|---|---|
| **Pooled (shared)** | Most venues | One database, every row carries `venue_id`; strict tenant scoping on every query. Cheapest, instant onboarding. |
| **Dedicated (isolated)** | Venues that insist on their own system | Same app image, its own database (and optionally its own Redis/host). No shared rows with anyone. Provisioned from the control plane. |

**Design rule:** code must never assume pooled. Every repository method is tenant-scoped by
`venue_id`; the dedicated deployment simply has exactly one venue in its database. This keeps
one codebase for both shapes.

**Control plane vs tenant plane**
- **Control plane:** Tavola staff manage venues, subscriptions, plans, provisioning of
  dedicated instances, platform-wide metrics.
- **Tenant plane:** a venue's own staff operate their floor.

---

## 4. Subscription & plans

- Billing is per venue, subscription-based (monthly/annual).
- A **plan** defines which modules are available and usage limits (e.g. # of stations,
  # of staff, AI message quota, remote-ordering volume).
- **Module entitlement** is enforced in middleware/services: a disabled or unentitled module
  returns `ErrModuleDisabled` / `ErrSubscription` before any work happens.
- Subscription states: `trialing`, `active`, `past_due`, `canceled`. A `past_due`/`canceled`
  venue keeps read access for a grace period, writes are blocked for non-core actions.

---

## 5. Roles & permissions (RBAC)

- **Permissions** are granular verbs on resources, e.g. `orders.create`, `orders.refund`,
  `menu.edit`, `staff.manage`, `reviews.respond`, `loyalty.configure`, `reports.view`.
- **Roles** are named bundles of permissions, **scoped to a venue**.
- **Default roles** (seeded, editable): `Owner`, `Manager`, `Waiter`, `Kitchen`, `Bar`,
  `Cashier`, `Host`. (A venue that doesn't do staff management just uses `Owner`.)
- **Custom roles:** a venue creates its own role (e.g. "Shift Lead") and picks permissions
  when defaults don't fit.
- **Enforcement:** `RequireRole`/`RequirePermission` middleware gates the route; services
  additionally enforce **object-level ownership** (a waiter can only touch their venue's and
  their assigned orders) — defends against BOLA/BFLA.

---

## 6. Feature modules

Core (always on): **Menu**, **Tables**, **Orders**, **Invoices**.
Optional (toggle per venue):

### 6.1 Menu & AI menu assistant
- Structured menu: categories, items, variants, modifiers, allergens, dietary tags
  (gluten-free, vegan…), prices, availability, station routing per item.
- **QR scanning:** each table has a QR → opens the venue's live menu for guests.
- **AI menu chat (optional):** instead of scrolling, a guest asks "do you have chicken?",
  "is it gluten free?", "what pairs with this?" — the bot answers from the structured menu
  and makes suggestions. Grounded in the venue's real menu data (no hallucinated dishes).

### 6.2 Tables
- Floor/zones; table state (free, seated, ordering, bill requested); QR per table;
  party size; assignment to a waiter.

### 6.3 Orders + stations + waiter dispatch  ← the heart of the system
- **Stations:** a venue defines service stations: *Inside Bar*, *Outside Bar*, *Kitchen*,
  *Restaurant*, etc. Each menu item routes to a station.
- **Order splitting:** one order fans out to stations — drinks → the right bar, food → kitchen.
- **Prep tracking:** each station ticket tracks state (`queued → preparing → ready`) and
  estimated/actual prep time.
- **Waiter notification & distribution:** when a ticket is `ready`, an **available** waiter is
  notified and assigned (fair distribution / load balancing), and delivers it.
- **Order intake modes:** dine-in, takeaway ("in and out taking"), and remote (see 6.4).

### 6.4 Remote / ahead-of-time ordering
- A guest orders (and optionally pays) before arriving.
- System returns an **ETA / ready time** so the guest arrives to food ready — no waiting.
- Backed by the same station + prep-time engine.

### 6.5 Invoices & payments
- Per-order and per-table bills, split bills, tips, refunds; prepayment for remote orders.
- Idempotency-Key on all payment mutations (no double charge).

### 6.6 Reviews
- Post-visit reviews; venue can respond; feeds AI suggestions and loyalty.

### 6.7 Staff / user management (optional)
- Some venues manage workers in Tavola, some don't. When on: staff accounts, roles,
  schedules/availability (availability also feeds waiter dispatch).

### 6.8 Loyalty & guest lifecycle (optional, all individually toggleable)
- **First-visit free-appetizer treat:** on a guest's first visit, a modal offers a **free
  appetizer on their next visit**. If claimed, the guest gets a **unique code valid 14 days**.
- **Birthday capture:** claiming the appetizer collects the guest's birthday.
- **Birthday gift notification:** before the birthday, notify the guest a special gift awaits.
- **Return reminders:** if the 14-day code is unused, send reminder(s) before it expires.
- **Rewards / loyalty marks:** visits increase loyalty marks; at thresholds the guest unlocks
  perks (e.g. a special discount when they return **with a friend**).
- Every item above is an independent on/off switch per venue. Core modules (orders, etc.)
  are **not** switchable off.

---

## 7. Guest & notification engine

- Guest identity is lightweight (phone/email + optional profile), per venue, with consent.
- Scheduled jobs (the **worker**) drive: appetizer-code expiry reminders, birthday gift
  notices, loyalty threshold unlocks.
- Delivery channels: email first (SMTP), with SMS/push as later adapters.
- All outbound messaging goes through a transactional **outbox** so it's reliable and
  exactly-once.

---

## 8. Backend architecture (this repo)

Layered Go REST API (see `GOLANG_BACKEND_TEMPLATE_PROMPT.md` for the full blueprint):

```
handler (gin) → service → repository (interface) → postgres (impl) → DB
         └──────────── domain (entities/errors) imported by all ────────┘
```

- **Stack:** Go 1.25, gin, pgx/pgxpool (raw SQL, no ORM), golang-migrate, zerolog, JWT
  (access+refresh), bcrypt, go-redis (feature-flagged), validator, Swagger.
- **Security bar:** JWT + Redis-revocable sessions, RBAC + object-level ownership, bcrypt,
  parameterized SQL, rate limiting, idempotency, audit log, security headers, strict CORS,
  no prod default secrets. (OWASP Top 10 / API Top 10 — see template §8.)
- **Tenancy:** every tenant-owned table carries `venue_id`; repositories scope by it.
- **Modules/entitlements:** checked before work via `ErrModuleDisabled` / `ErrSubscription`.
- **Current state:** skeleton + `/health` wired end-to-end; DB and Redis are optional so the
  API boots standalone. Build outward from here.

### 8.1 Proposed aggregates (domain entities to build, in rough order)
1. `Venue` (+ settings/module toggles, deployment shape)
2. `Plan`, `Subscription`
3. `User` (staff), `Role`, `Permission` (RBAC)
4. `Auth` (login/refresh/sessions)
5. `MenuCategory`, `MenuItem` (+ variants, modifiers, allergens, station routing)
6. `Table` (+ QR), `Station`
7. `Order`, `OrderItem`, `StationTicket`
8. `Invoice`, `Payment`
9. `Guest`, `LoyaltyAccount`, `Treat`/`AppetizerCode`, `Reward`
10. `Review`
11. `AIConversation` (menu chat log, grounded on menu)
12. `AuditLog`, `OutboxEvent`

---

## 9. Build roadmap (phases)

- **Phase 0 — Foundation (done):** skeleton, config, middleware stack, `/health`, graceful
  shutdown, DI composition root.
- **Phase 1 — Tenancy & identity (done):** `Venue`, `User`, RBAC, auth (JWT + sessions),
  reusable notifications (email/SMS/in-app), audit trail.
- **Phase 2 — Auth hardening, account lifecycle & platform provisioning (done):** platform
  super-admin tier (no public self-register); admin-provisioned venues + owner with temp
  password; forced password change + reminders; staff provisioning; password change /
  forgot / reset; session list + revoke (one/all-others); soft-delete account (full erasure
  specified in [PERFECTIONISM_LEVEL_1.md](PERFECTIONISM_LEVEL_1.md)); account lockout +
  captcha gating (IP + device fingerprint); real Redis rate limiter; constant-time login +
  refresh reuse detection; Swagger at `/swagger/index.html`. See [AUTH.md](AUTH.md).
- **Phase 3 — MFA & third-party sign-in (done):** app-based TOTP + one-time recovery codes
  (encrypted seeds), Google (OIDC) and Apple sign-in, email verification, throttled
  set-password reminders. Email/SMS OTP channel deferred.
- **Phase 4 — Menu & tables (done):** stations, structured menu (categories → items →
  variants/modifiers) with per-item station routing, bookable spaces (tables **and** rooms)
  with availability state + auto-release of expired holds, and a public QR surface
  (scan → live menu / resolve table). Foundation for the reservations module.
- **Phase 5 — Orders engine (done):** orders (dine-in / takeaway / remote-with-ETA) with
  menu facts snapshotted at order time, fan-out into per-station tickets, a forward-only
  ticket state machine, ready-ticket dispatch to the lightest-loaded available waiter
  (in-app notified), order status derived from tickets, and dine-in table state kept in
  step. Frontend contract in [ORDERS.md](ORDERS.md). Guest-placed remote ordering lands
  with payments.
- **Phase 5.1 — Serve coordination & call-a-waiter (done):** per-ticket `serve_timing`
  so a waiter can hold the drinks (`with_order`) to go out with the food — held ready
  tickets release and dispatch automatically when the whole order is ready; plus a
  public, rate-limited QR "call a waiter" that routes through the distribution engine
  and shows the waiter which table (staff identity never exposed to the guest). Covered
  in [ORDERS.md](ORDERS.md).
- **Later — AI camera occupancy:** auto-detect table/room availability with no human
  input; writes the same table-state field. Design logged in
  [FUTURE_AI_TABLE_MONITORING.md](FUTURE_AI_TABLE_MONITORING.md).
- **Phase 6 — Invoices & payments (done):** a bill per order with line items snapshotted
  from the order, tax/tip/discount, gap-free per-venue numbering, split (partial) and
  idempotent payments through a pluggable provider (manual cash/terminal now; an online
  gateway plugs into the same interface), refunds, a fully-paid order marked completed,
  and a PDF receipt emailed on payment (plus an on-demand download). Contract in
  [INVOICES.md](INVOICES.md). Guest-placed remote prepayment + ETA lands on top of this.
- **Later — proximity notifications:** nudge a guest when near the venue; opt-in,
  no stored location trail. Design logged in [PERFECTIONISM_LEVEL_1.md](PERFECTIONISM_LEVEL_1.md).
- **Phase 7 — Loyalty & guest lifecycle (done):** per-venue guest profiles with stats and
  consent; owner-configured, config-driven programs (points, stamps, tiers, birthday,
  welcome) each toggleable; promotions/discounts (percent/amount, caps, codes or auto)
  that flow into the Phase 6 invoice; a points ledger; points redemption into single-use
  codes; worker-driven journeys (welcome, win-back, birthday) and nightly stage
  classification. Everything owner-tunable. Algorithms + contract in [LOYALTY.md](LOYALTY.md).
  The locale-aware occasion calendar is deferred (manual date ranges work today).
- **Phase 8 — AI:** menu chat assistant (grounded), suggestions, the bot. Built as a
  separate self-hosted Python FastAPI service (free local open-weights LLM + RAG on
  pgvector + own-trained predictive models), called fail-soft from the Go API and gated
  by the `ai_assistant` module. Full build guide in [AI_ASSISTANT_GUIDE.md](AI_ASSISTANT_GUIDE.md).
- **Phase 9 — Subscriptions & control plane (done):** a feature catalog plus
  admin-assembled **packages** (Starter / Pro / Ultimate, seeded but fully
  editable) where each optional feature is one row a platform admin toggles into
  a package or moves between packages; one subscription per venue with states
  (`trialing → active → past_due → canceled`), billing cycle, and a per-venue
  grant/revoke override layer; a single authoritative, fail-closed entitlement
  resolver the `RequireFeature` middleware gates on (402 upgrade-required /
  403 owner-off); manual billing behind the Phase 6-style provider seam; an
  owner surface to view the plan and toggle entitled features; and
  dedicated-instance provisioning **state tracking** (infra automation deferred).
  Contract in [SUBSCRIPTIONS.md](SUBSCRIPTIONS.md). Infra automation, count-quota
  enforcement and the grace read/write split are logged in
  [PERFECTIONISM_LEVEL_1.md](PERFECTIONISM_LEVEL_1.md).
- **Phase 8 — AI (deferred, user-built):** skipped for now and returned to later;
  the FastAPI service is the user's own build per [AI_ASSISTANT_GUIDE.md](AI_ASSISTANT_GUIDE.md).
  The `ai_assistant` feature already exists in the catalog (Ultimate) so the Go
  side gates it the moment the service lands.
- **Phase 10 — Reporting & polish.**

> Venue onboarding is **admin-created**: a platform admin creates the venue with a few
> core details and the owner account; the owner later enriches the venue profile. Because
> creation is gated behind platform staff, there is **no public venue review/approve-reject
> workflow** — that phase has been dropped.

---

## 10. Open questions to resolve as we go

1. Payment provider(s) and whether Tavola holds funds or is pass-through.
2. Dedicated instances: self-hosted by the venue, or Tavola-hosted isolated? (affects provisioning)
3. AI provider/budget and how menu data is embedded/grounded (RAG vs direct structured lookup).
4. Guest identity across venues in the pool — shared guest profile or strictly per-venue? (privacy)
5. Notification channels beyond email for V1 (SMS/push cost & providers).
6. Offline/degraded behavior on the venue floor (tablet loses network mid-service).
