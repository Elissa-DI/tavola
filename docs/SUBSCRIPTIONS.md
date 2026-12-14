# Subscriptions & control plane (Phase 9)

> Status: **implemented**. This is the contract for the subscription model —
> packages, per-venue subscriptions, the entitlement resolver, and how features
> are enforced on the backend and managed on the frontend. Deferred refinements
> (dedicated-instance infra automation, count-quota enforcement, the grace
> read/write split, cross-instance cache invalidation) are logged in
> [PERFECTIONISM_LEVEL_1.md](PERFECTIONISM_LEVEL_1.md).

## The model in one picture

```
FEATURE CATALOG            PACKAGES (admin-assembled)        SUBSCRIPTION (per venue)
(the inventory)            Starter · Pro · Ultimate          ─────────────────────────
┌───────────────┐         ┌──────────────────────┐          venue → one package
│ loyalty       │──┐      │ Pro                   │          state: trialing|active|
│ ai_assistant  │  ├────▶ │  reviews, staff,      │ ◀──────    past_due|canceled
│ reviews       │  │      │  loyalty, remote_…    │          grants[] / revokes[]  ← per-venue
│ staff         │  │      │  quotas{stations:6…}  │                                   overrides
│ remote_order  │──┘      └──────────────────────┘
│ …             │   one feature = one row in package_features
│ (core: menu,  │         "toggle a cell" = insert/delete that row
│  tables,      │         "move to…"     = delete + insert in one tx
│  orders,      │
│  invoices)    │
└───────────────┘
```

Three tables, one resolver, one middleware gate.

- **Feature catalog** — the master inventory of sellable capabilities
  (`internal/domain/entitlement.go`, `FeatureCatalog`). Static in code: each entry
  has a stable key, a kind (`core` or `optional`), and whether the owner can
  toggle it. **Core** features (`menu`, `tables`, `orders`, `invoices`) are in
  every package and can never be removed. **Optional** features are what packages
  bundle. The optional keys deliberately equal their `Module` value, so the plan
  ceiling and the owner on/off switch line up with no translation table.
- **Packages** (`packages` + `package_features`) — named bundles a platform admin
  assembles feature-by-feature, with quotas and pricing. Seeded with Starter /
  Pro / Ultimate, but fully editable.
- **Subscription** (`subscriptions`) — one per venue: which package, what state,
  billing cycle, and a per-venue **grants/revokes** override layer.

## Why packages link live (and the override layer)

A subscription points at the **live** package, so when an admin edits a package
every venue on it sees the change — that is the point of "move a feature to
another package." To avoid rug-pulling a single customer or cutting a one-off
deal, each subscription carries its own `grants` (features added just for this
venue) and `revokes` (features pulled just for this venue). The shared package
stays clean; the exceptions live on the subscription.

## Entitlement resolution (the one authoritative decision)

A venue's usable features are resolved **server-side**, never trusted from the
client, by `ResolveEntitlements` (pure, unit-tested) via the `EntitlementResolver`
service:

```
entitled(venue) = core
                ∪ package.features      (only while the subscription is active)
                ∪ subscription.grants   (only while active)
                − subscription.revokes  (never removes core)
```

"Active" depends on state: `trialing`/`active` always; `past_due` until
`grace_until` lapses; `canceled` never. A venue past its grace window, or with no
subscription at all, keeps **core features only**. Quotas come from the package.

The resolver caches per venue in-process (60s TTL) and **invalidates on every
mutation** (a generation counter bumped by both services), so changes take effect
at once on this instance. Cross-instance invalidation is a deferred refinement.

## Enforcement — layered and fail-closed

1. **`RequireFeature(resolver, feature)` middleware** (`internal/middleware/
   entitlement.go`) is the plan gate. It resolves the authenticated venue's
   entitlements and **fails closed**: a resolver error denies the request; a
   feature the plan does not include returns **402** so the frontend can show an
   upsell. It runs before the per-route permission check. Applied to the whole
   `/loyalty/*` surface; every future optional module attaches it the same way.
2. **Owner toggle** stays a service concern: a feature in the plan is still only
   *usable* once the owner switches it on (`venue.Modules`). Turning one on that
   the plan does not include is refused with **402 upgrade-required**; turning off
   one the owner has is fine.
3. **Subscription state** collapses optional features to core-only once past
   grace, which makes every `RequireFeature` gate deny automatically — no
   per-route state logic needed.

| Situation | Result |
|---|---|
| Feature in plan, owner on | allowed |
| Feature in plan, owner off | 403 (owner disabled) |
| Feature not in plan | 402 upgrade-required (`ErrUpgradeRequired`) |
| `past_due` past grace / `canceled` / no subscription | optional features → 402, core still works |
| Resolver/DB error | denied (fail closed) |

## API — platform admin (Tavola staff)

All under `/api/v1/platform/*`, behind the platform super-admin token.

### Feature catalog & packages
| Method | Path | Purpose |
|---|---|---|
| GET | `/platform/features` | the master feature catalog (the matrix's rows) |
| GET | `/platform/packages` | all packages with their features + quotas |
| POST | `/platform/packages` | create a package |
| GET | `/platform/packages/:id` | one package |
| PUT | `/platform/packages/:id` | edit name/description/pricing/quotas/active |
| DELETE | `/platform/packages/:id` | soft-delete (refused while venues are subscribed) |
| POST | `/platform/packages/:id/features` | toggle a feature on the package — `{feature, op: add\|remove}` (default add) |
| POST | `/platform/packages/:id/features/move` | move a feature to another package — `{feature, to_package_id}` (atomic) |

### Per-venue subscription
| Method | Path | Purpose |
|---|---|---|
| GET | `/platform/subscriptions` | every venue's subscription |
| GET | `/platform/venues/:id/subscription` | a venue's subscription + resolved entitlements |
| PUT | `/platform/venues/:id/subscription` | assign/change package — `{package_key, billing_cycle}` (upgrade/downgrade) |
| PATCH | `/platform/venues/:id/subscription/state` | set state — `{state, grace_days?}` |
| POST | `/platform/venues/:id/subscription/grant` | grant one feature to this venue — `{feature}` |
| POST | `/platform/venues/:id/subscription/revoke` | revoke one feature from this venue — `{feature}` |

### Dedicated-instance provisioning (state tracking only)
| Method | Path | Purpose |
|---|---|---|
| GET | `/platform/venues/:id/provisioning` | current dedicated-instance state |
| POST | `/platform/venues/:id/provisioning/request` | request (refused unless the plan includes `dedicated_instance`) |
| PATCH | `/platform/venues/:id/provisioning` | advance state — `{status, notes}`; `active` flips the venue to `deployment=dedicated` |

## API — venue owner

Under `/api/v1`, behind the venue token.

| Method | Path | Permission | Purpose |
|---|---|---|---|
| GET | `/subscription` | `venue.view` | the owner's plan, resolved entitlements, and every feature with its `entitled/enabled/locked` state (locked = upsell) |
| POST | `/subscription/toggle` | `venue.manage_modules` | switch an entitled feature on/off — `{feature, enabled}` (refuses to enable a feature not in the plan) |

The owner **never** decides entitlement — they only toggle within the ceiling the
plan sets. The platform admin is the only one who widens that ceiling.

## Frontend guide

Two surfaces map directly onto the API:

- **Platform admin — the feature × package matrix.** Render `GET
  /platform/features` as rows and `GET /platform/packages` as columns; each cell
  is a toggle backed by `POST /platform/packages/:id/features`. A cell's
  "Move to…" calls `…/features/move`. A quota editor per package calls `PUT
  /platform/packages/:id`. A per-venue panel reads `…/subscription`, assigns with
  `PUT`, changes state with `PATCH …/state`, and grants/revokes one feature at a
  time. The UI only displays and requests changes — the backend's resolution is
  authoritative, so never compute entitlement in the client.
- **Venue owner — plan & features.** `GET /subscription` returns everything
  needed: the plan, the quotas, and a `features[]` list where each item is
  `{key, name, description, entitled, enabled, locked}`. Show entitled features
  with an on/off switch (`POST /subscription/toggle`); show locked ones greyed
  with an "upgrade" hook. A `402` from any feature route is the signal to surface
  the same upsell.

## Default packages (seeded, editable)

| Package | Rank | Monthly | Optional features | Quotas |
|---|---|---|---|---|
| **Starter** | 1 | $49 | reviews, staff | stations 2, staff 5 |
| **Pro** | 2 | $99 | + loyalty, first-visit treat, remote ordering, reservations | stations 6, staff 25 |
| **Ultimate** | 3 | $199 | + AI assistant, dedicated instance | unlimited |

Seeding is idempotent and non-destructive: a package whose key already exists is
left untouched, so admin edits always survive a restart.

## Billing provider

Billing follows the same pluggable pattern as Phase 6 payments: the subscription
carries `provider` (default `manual` — staff mark a venue active) and
`provider_ref`. A real subscription processor plugs in behind that seam later
without touching the enforcement path.

## Files

- Domain + resolution: `internal/domain/entitlement.go` (+ `entitlement_test.go`)
- Resolver / plan / subscription services: `internal/service/{entitlement,plan,subscription}_service.go`
- Middleware gate: `internal/middleware/entitlement.go`
- Repositories: `internal/repository/postgres/{package,subscription,provisioning}_repository.go`
- Handlers: `internal/handler/{plan,subscription}_handler.go`
- Migration: `migrations/000013_subscriptions.{up,down}.sql`
- Seed: `internal/seed/seed.go` (`Packages`)
