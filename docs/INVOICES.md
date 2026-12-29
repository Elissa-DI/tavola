# Invoices & payments — the frontend contract

All routes are under `/api/v1`, Bearer token required, permission-gated and
tenant-scoped. Money is always integer minor units (`*_cents`).

Permissions: `invoices.view` to read and fetch receipts, `invoices.manage` to
issue/edit/void/pay, `invoices.refund` to refund. (Owner, Manager and Cashier
get these by default.)

## Issuing a bill

`POST /invoices` (perm `invoices.manage`)

```json
{
  "order_id": "<uuid>",          // required
  "tax_cents": 305,               // optional, default 0
  "tip_cents": 200,               // optional, default 0
  "discount_cents": 0,            // optional, default 0
  "guest_name": "Sam",            // optional (falls back to the order's)
  "guest_email": "sam@mail.com",  // optional; where the receipt is emailed
  "guest_phone": "+1...",         // optional
  "notes": ""
}
```

The server, atomically:
- Snapshots one invoice line per order item (`description`, `quantity`,
  `unit_price_cents`, `line_total_cents`) so later menu/order edits never rewrite
  the bill.
- Takes `subtotal_cents` from the order and computes
  `total_cents = subtotal + tax + tip − discount` (never below zero).
- Allocates a gap-free, per-venue number (`INV-000001`).

Rejected: a cancelled order (422); an order that already has an active invoice
(409 — void the existing one first).

**Status**: `draft → open → paid`, with `void` (cancelled before payment) and
`refunded` (money returned) terminal. New invoices are `open`.

## Reading

- `GET /invoices?status=` (invoices.view) — list, newest first. Each row has
  `payment_methods`, the methods used so far, for filtering.
- `GET /invoices/{id}` (invoices.view) — one invoice with its `items` and
  `payments`. `amount_paid_cents` and `total_cents` give the balance.

## Adjusting before payment

`PATCH /invoices/{id}/charges` (invoices.manage) — `{ "tax_cents", "tip_cents",
"discount_cents" }`, each optional; only the fields sent change, and the total
is recomputed. Allowed only while `draft`/`open`.

`POST /invoices/{id}/void` (invoices.manage) — cancels an **unpaid** invoice and
frees the order to be invoiced again. A paid/part-paid invoice can't be voided;
refund it instead.

## Taking payment

`POST /invoices/{id}/pay` (invoices.manage)

```json
{
  "provider": "manual",            // optional; defaults to the configured default
  "method": "cash",                // cash | card | mobile_money | bank_transfer | other
  "amount_cents": 2000,            // optional; omit/0 = pay the full balance
  "idempotency_key": "unique-key", // required
  "reference": "till-42"           // optional free text (e.g. terminal ref)
}
```

- **Split the bill** by calling `pay` several times with partial `amount_cents`
  and a distinct `idempotency_key` each time; `amount_paid_cents` accumulates.
- **Idempotent**: repeating a call with the same `idempotency_key` never charges
  twice — it returns the current invoice unchanged. (A key whose charge *failed*
  returns 402; retry with a new key.)
- When the balance reaches zero the invoice flips to `paid`. A served order is
  then **`completed`**; one that is still being prepared completes when it is
  served, and one that had to be paid first goes to the stations (see
  `ORDERS.md`). A **PDF receipt is emailed** to `guest_email` (and an
  SMS note sent to `guest_phone`) if present.
- Overpaying the balance is rejected (422). A provider decline returns **402**.

### Payment providers

Payments go through a pluggable provider. The **manual** provider (cash, card
terminal, mobile money, bank transfer) is always available and is the default —
it books money collected in person. An **online gateway** (Stripe, Flutterwave,
…) is added by implementing one interface and is wired only when its credentials
are configured; until then it refuses rather than pretending to charge. No
frontend change is needed to switch providers — just send a different
`"provider"` (or rely on the default).

## Refunds

`POST /invoices/{id}/refund` (invoices.refund) — body optional:

```json
{ "amount_cents": 0, "reason": "guest complaint" }   // 0 = refund everything paid
```

Returns the money through the original provider, records a refund payment (a
negative `amount_cents`), and — when nothing paid remains — marks the invoice
`refunded`. The guest is notified by email/SMS if contactable.

## Receipts

- `GET /invoices/{id}/receipt.pdf` (invoices.view) — streams the receipt as a
  PDF (`application/pdf`, shown inline). Use this for in-app preview/print.
- `POST /invoices/{id}/receipt` (invoices.view) — `{ "email": "..." }` (optional;
  defaults to the invoice's `guest_email`) re-sends the PDF receipt by email. An invalid address is refused with 422.

The receipt carries the venue identity, invoice number and date, the line items,
the subtotal/tax/tip/discount/total, the payments taken, and the balance.
