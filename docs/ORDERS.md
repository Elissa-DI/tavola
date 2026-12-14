# Orders engine — the frontend contract

All routes are under `/api/v1`, Bearer token required, permission-gated and
tenant-scoped. Money is always integer minor units (`*_cents`).

## Placing an order

`POST /orders` (perm `orders.create`)

```json
{
  "type": "dine_in",              // dine_in | takeaway | remote
  "table_id": "<uuid>",            // required for dine_in; ignored otherwise
  "guest_name": "Sam",             // optional (takeaway/remote)
  "guest_phone": "+1...",          // optional
  "notes": "no ice",
  "lines": [
    {
      "menu_item_id": "<uuid>",
      "variant_id": "<uuid>",       // optional; must belong to the item
      "quantity": 2,
      "notes": "well done",
      "modifier_ids": ["<uuid>"]    // optional; must belong to the item's groups
    }
  ]
}
```

What the server does, atomically:
- **Snapshots** every line from the live menu — name, unit price (variant price
  if a variant is chosen), chosen modifiers (name + price), and the item's
  station. Later menu edits never change a placed order.
- **Validates**: item exists and is available; variant/modifiers belong to the
  item; each modifier group's `min_select`/`max_select`/`required` bounds hold.
- **Computes** `line_total = (unit_price + Σ modifier_prices) × quantity` and the
  order `subtotal_cents`.
- **Fans out** the lines into one **ticket per station** (`est_prep_minutes` =
  the longest prep among that ticket's items).
- For `remote`, sets `eta_at = placed_at + longest prep`.
- For `dine_in`, marks the table `ordering`.

Rejected (422) when: no lines, dine-in without a table, unknown/unavailable
item, variant/modifier that doesn't belong, or group bounds violated.

## Lifecycle

**Order status** (derived from its tickets): `open → in_progress → ready →
served`, with `completed`/`cancelled` terminal. `completed` is reserved for
Phase 6 (payment).

**Ticket status**: `queued → preparing → ready → served`, any live ticket may be
`cancelled`. Transitions are forward-only and enforced server-side.

- `GET /orders?status=&type=` (orders.view) — list.
- `GET /orders/{id}` (orders.view) — order with items and tickets.
- `POST /orders/{id}/cancel` (orders.cancel) — cancels an unserved order, its
  live tickets, and releases its table. A served order cannot be cancelled.
- `GET /tickets?status=&station_id=` (orders.view) — the station board / KDS.
- `PATCH /tickets/{id}/status` (orders.update) — `{ "status": "preparing" }`
  etc. An illegal transition returns 422.

When a ticket becomes **ready** it is **dispatched** to the available waiter with
the fewest active tickets, who is notified in-app. When every ticket of an order
is served, the order becomes `served` and a dine-in table is released to
`available`.

## Serve coordination (drinks now vs. with the food)

An order with drinks and food fans out to the bar and the kitchen, which finish
at different times. Each ticket carries a `serve_timing`:

- `immediate` (default) — dispatched to a waiter the moment it is `ready`.
- `with_order` — when `ready` it is **held** (stays `ready`, unassigned) instead
  of being dispatched. The held ticket is released — assigned to a waiter and the
  waiter notified — automatically the moment the **whole order** reaches `ready`
  (every ticket ready), so the drinks go out together with the food.

`PATCH /tickets/{id}/serve-timing` (orders.update) — `{ "timing": "with_order" }`
or `{ "timing": "immediate" }`. Setting a currently-held ready ticket back to
`immediate` dispatches it right away. This is what the waiter records after
asking the guest whether they want their drinks now or with the meal.

## Call a waiter (from the QR table)

A guest who scanned the table QR can summon a waiter without a staff token:

`POST /public/venues/{slug}/tables/{code}/call-waiter` (public, rate-limited)

```json
{ "note": "Need some napkins please" }   // optional, max 280 chars
```

The call is routed through the same distribution engine (least-loaded available
waiter), recorded, and the waiter is notified in-app **with the table label** so
they know where to go. The guest only gets a neutral confirmation — staff
identity is never exposed. If no waiter is on-shift the call is still recorded
and `waiter_notified` is `false`.

Staff side (orders.view / orders.update):
- `GET /calls?all=` — active calls (or all with `all=true`), newest first, each
  with its table label and note.
- `GET /me/calls` — calls routed to you.
- `POST /calls/{id}/acknowledge` — mark you're on it (stamps `acknowledged_at`).
- `POST /calls/{id}/resolve` — mark handled (stamps `resolved_at`).

## Waiter dispatch

- `PUT /me/waiter-availability` (orders.update) — `{ "available": true }` to go
  on-shift (eligible for dispatch), `false` to stop.
- `GET /me/tickets` (orders.update) — tickets assigned to you that are `ready`
  and awaiting delivery. Mark delivered with `PATCH /tickets/{id}/status`
  `{ "status": "served" }`.

Fairness: the lightest-loaded available waiter is chosen; ties go to whoever was
updated least recently. If nobody is available, the ready ticket stays
unassigned and can be picked up once a waiter goes on-shift.

## Deferred

Payments/invoicing and the `completed` transition are Phase 6. Guest-placed
remote ordering (public, no staff token) and prepayment also land with payments.
