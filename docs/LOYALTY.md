# Loyalty & guest lifecycle — design, algorithms & contract

Phase 7 turns one-off customers into a managed relationship. It has three
layers: **guests** (per-venue profiles with stats), **programs & promotions**
(owner-configured earning and discount rules), and the **engine** (the
algorithms that accrue rewards, classify guests, and run automated journeys).

All routes are under `/api/v1`, Bearer token, tenant-scoped. Money is integer
minor units (`*_cents`). The feature lives behind the venue's `loyalty` module;
owner-facing writes return `403` (`ErrModuleDisabled`) when it is off.

---

## 1. Design principles

- **Nothing is hardcoded.** Every mechanic is a row the owner creates, tunes via
  a JSON `config`, and flips `active` on/off. Two owners can run completely
  different loyalty schemes on the same code.
- **Config is typed and validated.** Each program type has a typed config struct
  (`PointsConfig`, `StampConfig`, `TierConfig`, `BirthdayConfig`). The service
  validates the config on write, so a malformed program is rejected at creation,
  not discovered at accrual time.
- **Owners encode their own math.** "Add loyalties based on what they calculated
  in their company" means the earn rate, stamp threshold, tier ladder and
  discount values are all owner inputs — we run the arithmetic, they set the
  numbers.
- **Consent-first & privacy-aware.** Guests are captured only on explicit opt-in
  and carry per-channel consent (`email_opt_in`, `sms_opt_in`). Every guest /
  reward / consent table is in scope for the erasure spec in
  [PERFECTIONISM_LEVEL_1.md](PERFECTIONISM_LEVEL_1.md). Points are **promotional
  only** — never cash-equivalent — to avoid financial-liability rules.

---

## 2. Program types (owner adds, activates, disables)

| Type | What it does | Key config |
|------|--------------|-----------|
| `points` | earn points on spend or per visit; redeem for a credit | `earn_basis`, `points_per_unit`, `unit_cents`, `redeem_points`, `redeem_value_cents` |
| `stamp` | buy N, get a reward (punch card) | `threshold`, `reward_description`, `reward_value_cents` |
| `tier` | spend/visit tiers granting an auto discount | `basis`, `tiers[] {name, min_cents/min_visits, discount_bps}` |
| `birthday` | automatic reward in the guest's birthday window | `reward_description` |
| `welcome` | treat on opt-in | — (driven by lifecycle `welcome_enabled`) |
| `referral`, `happy_hour`, `occasion` | reserved program types (manual date ranges work today) | — |

A program is **live** only when `active` **and** inside its optional
`starts_at`/`ends_at` window (`LoyaltyProgram.Live(now)`).

---

## 3. The algorithms (the core)

### 3.1 Points earning — `PointsConfig.EarnedPoints(amount)`

On a **paid** invoice, for every live `points` program:

```
spend basis:  points = floor(amount_cents / unit_cents) * points_per_unit
visit basis:  points = points_per_unit            (a flat grant per paid visit)
```

`unit_cents` defaults to `100` (one currency unit). Example: an earn rate of 1
point per $1 on a $33.00 bill → `floor(3300/100) * 1 = 33` points. Sub-unit
amounts earn nothing (integer floor). A zero rate earns nothing. Each grant is
appended to the ledger as `points_earned` and the guest's `points_balance` is
incremented **in the same transaction** — the balance is always the exact
running sum of the ledger.

### 3.2 Points redemption — `RedeemPoints`

Redeeming converts points into a **single-use discount code** (a `promotion`
row, kind `amount`, value `redeem_value_cents`, `usage_limit=1`,
`per_guest_limit=1`). Atomically: verify `balance ≥ redeem_points`, append a
`points_redeemed` ledger entry with `points_delta = −redeem_points` (which
decrements the balance), and create the code. The balance can never go negative
because the check and the decrement share one transaction.

### 3.3 Stamp accrual

On each paid invoice, for every live `stamp` program: read the guest's
per-program `counter`, increment it, and append a `stamp` ledger entry. When
`counter ≥ threshold`, append a `reward_granted` entry and **carry the
remainder** (`counter −= threshold`) rather than resetting to zero, so a guest
never loses a stamp earned on the qualifying visit. Progress lives in
`guest_program_progress` keyed by `(guest_id, program_id)`.

### 3.4 Tier evaluation — `TierConfig.BestTier(spent, visits)`

After stats update, the guest's lifetime metric (spend or visits, per `basis`)
is compared against every rung; the **highest rung whose threshold is met**
wins (rungs need not be pre-sorted — "highest" = the most demanding `min` that
still passes). If the resulting tier name differs from the stored one, the tier
changes and a `tier_changed` ledger entry is written; only genuine **upgrades**
(a higher threshold than the previous tier — `isUpgrade`) trigger a
congratulations notification, never demotions.

### 3.5 Lifecycle stage — `ClassifyStage(visits, spent, daysSinceLastVisit, cfg)`

The stage is derived, never stored by hand. The **order of the checks is the
algorithm**, and recency is deliberately checked before value:

```
1. visits == 0                      → prospect
2. daysSinceLastVisit ≥ churn_days  → churned
3. daysSinceLastVisit ≥ at_risk_days→ at_risk
4. spent ≥ vip_spend_cents          → vip
5. visits ≥ regular_visits          → regular
6. visits == 1                      → first_time
7. otherwise                        → returning
```

Why recency first: a high-value guest who has gone quiet is a **retention
problem**, not a VIP to celebrate. Surfacing them as `at_risk`/`churned` is what
lets the win-back journey act. All thresholds come from the venue's
`LifecycleConfig`; any unset field falls back to a sane default
(`WithDefaults`), so a partial owner config is still complete.

### 3.6 Promotion discount — `Promotion.DiscountFor(subtotal)`

```
if subtotal < min_spend_cents:      discount = 0
percent:  discount = subtotal * percent_bps / 10000, capped at max_discount_cents (if set)
amount:   discount = amount_cents
clamp:    0 ≤ discount ≤ subtotal
```

Percent is expressed in **basis points** (500 = 5%) so there are no floats. A
promotion is applicable only when `Live(now)` — active, in-window, and under its
total `usage_limit`. Per-guest caps are enforced separately by counting that
guest's redemptions.

### 3.7 Best-discount selection — `ApplyBestDiscount`

Discounts **never stack**. The engine computes the discount of every live
auto-apply promotion and the guest's tier discount, then applies the **single
largest** one. Example on a $33 bill: a 10%-capped-$10 auto promo yields $3.30
while a Silver (5%) tier yields $1.65 → the promo is applied. This guarantees
the guest always gets the best available deal, exactly once.

### 3.8 Accrual flow — `InvoicePaid` (idempotent by construction)

Loyalty hooks Phase 6 as an `InvoicePaidObserver`. When an invoice is **fully
paid**, the engine resolves the guest by email then phone (no match → nothing
happens), and in **one transaction**: counts the visit and spend, earns points
on every points program, advances every stamp card, recomputes the tier, and
reclassifies the stage. Because this runs only on the transition to fully-paid —
and payment itself is idempotent on its idempotency key (Phase 6) — a retried or
duplicated payment never double-accrues.

---

## 4. Guest lifecycle & journeys

Stages flow: `prospect → first_time → returning → regular → vip`, with
`at_risk → churned` for lapsing guests (and win-back aiming to pull them back).

Three scheduler jobs run the journeys (reusing the existing scheduler +
notification dispatcher; all best-effort, consent-respecting):

- **`loyalty-stage-refresh`** (12h): recomputes every guest's stage, because
  recency changes stages even when nothing is purchased.
- **`loyalty-winback`** (24h): nudges guests past their venue's `winback_days`
  who haven't been nudged since their last visit (so a returning guest resets
  the clock).
- **`loyalty-birthday`** (24h): grants and announces the birthday reward once per
  year to guests whose birthday is today, when the venue has a live `birthday`
  program.

Plus the **welcome** journey, sent synchronously on opt-in when
`welcome_enabled`.

---

## 5. Configurability & roles

- **Owner / Manager** (`loyalty.configure`): create/edit/toggle programs,
  promotions, guests, lifecycle settings, and redeem points.
- **Owner / Manager / Cashier** (`invoices.manage`): apply a discount to a bill
  (`/loyalty/promotions/apply`, `/loyalty/invoices/:id/auto-discount`).
- **`loyalty.view`**: read programs, promotions, guests, ledgers, settings.

The lifecycle thresholds (`regular_visits`, `vip_spend_cents`, `at_risk_days`,
`churn_days`, `winback_days`, `birthday_window`, `welcome_enabled`) are a
per-venue settings row the owner edits — the stage classifier and journeys read
them live.

---

## 6. API surface

Programs: `POST/GET /loyalty/programs`, `GET/PUT/DELETE /loyalty/programs/{id}`,
`PATCH /loyalty/programs/{id}/active`.

Promotions: `POST/GET /loyalty/promotions`, `PUT/DELETE /loyalty/promotions/{id}`,
`POST /loyalty/promotions/apply` `{invoice_id, code, guest_id?}`,
`POST /loyalty/invoices/{id}/auto-discount` `{guest_id?}`.

Guests: `POST/GET /loyalty/guests`, `GET/PUT/DELETE /loyalty/guests/{id}`,
`GET /loyalty/guests/{id}/rewards`, `POST /loyalty/guests/{id}/redeem` `{program_id}`.

Settings: `GET/PUT /loyalty/settings`.

Discounts flow straight into the Phase 6 invoice (`discount_cents` → recomputed
`total_cents`), so the receipt reflects them automatically.

---

## 7. Deferred (logged, not built)

The owner-side calendar that **auto-knows** global/holiday occasions
(Christmas, Eid, Lunar New Year, …) with per-country, timezone-aware, movable
dates is deferred — see [PERFECTIONISM_LEVEL_1.md](PERFECTIONISM_LEVEL_1.md).
Today owners create occasion campaigns with manual date ranges, which fully work.
