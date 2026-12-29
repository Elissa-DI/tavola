# Orders: how an order travels

Routes are under `/api/v1`. Staff routes need a Bearer token and are scoped to
the caller's venue: an id of another venue answers 404. Money is in integer
minor units (`*_cents`).

## In short

1. A waiter orders for a guest, or a guest orders from the QR page of a table.
2. The order is split into one **ticket** per station: food to the kitchen,
   drinks to the bar. The people who work there are told.
3. They tap **Start preparing**, then **Done** on `/board`.
4. On Done the server picks a waiter and tells them what to collect and
   where to take it. Nobody accepts anything.
5. The waiter brings it. They can tap Served; if not, it closes by itself.
6. The table stays taken until the bill is paid.

An order can also be **paid first**: then steps 2 to 5 start only once its bill
is paid (see "Paying first").

## States

**Ticket**: `queued -> preparing -> ready -> served`, or `cancelled` while it is
not served. Moves only go forward, and steps may be skipped (`queued -> ready`).

**Order**, worked out from its tickets on every change:

| Status | When |
| --- | --- |
| `open` | nothing started |
| `in_progress` | something started, not everything ready |
| `ready` | every remaining ticket is ready or served |
| `served` | every remaining ticket is served |
| `completed` | everything is served and the bill is paid in full |
| `cancelled` | the order, or every one of its tickets, was cancelled |

Cancelling one ticket takes its lines off the order total. What was already
served stays on the bill. A billed order cannot be cancelled until its bill is
voided or refunded.

Reads carry `bill` (`id`, `number`, `status`) once there is an invoice, so people
without invoice access still see whether an order is paid.

Changes to one order run under a lock on that order, so two stations finishing
at the same moment cannot miss each other.

## Who is told what

| Event | Who | Where it leads |
| --- | --- | --- |
| New ticket | the station's people, once each | `/board` |
| New ticket nobody would hear about, or without a station | managers | the order |
| Started preparing | whoever placed the order | the order |
| Ready, sent out | the assigned waiter ("Deliver to Table 4") | the order |
| Ready | whoever placed it, unless they are the one collecting | the order |
| Ready, nobody to send | managers, once per ticket | the order |
| Cancelled | people preparing or carrying it, and whoever placed it | board or order |
| Table call | the assigned waiter | `/calls` |
| Waits for payment | cashiers, or managers without one | the order |

Nobody is told about their own tap. "Managers" are people with
`stations.manage`. Guests follow their order on the tracking page. Phones with the app
get the same news as push notifications, and guests who follow an order there hear
about it too (see `PUSH.md`).

Each notification carries a `kind`, live and in `GET /me/notifications`. The web
app picks the sound from it: `ticket_new` (kitchen), `ticket_new_bar`,
`ticket_assigned`, `waiter_call`, `ticket_cancelled`, and one shared by
`ticket_unstaffed`, `ticket_waiting`, `waiter_call_waiting` and `payment_due`.
`ticket_preparing` is silent; anything else is a soft note.

Screens stay current through the websocket: `orders.changed` (with `order_id`)
and `calls.changed` go to connected staff of the venue who hold `orders.view`.
They carry no order data; clients refetch.

## Placing an order

`POST /orders` (`orders.create`)

```json
{
  "type": "dine_in",
  "table_id": "<uuid>",
  "guest_name": "Sam",
  "guest_phone": "+250 788 000 000",
  "notes": "Birthday table",
  "drinks_timing": "with_order",
  "client_key": "<uuid>",
  "lines": [
    { "menu_item_id": "<uuid>", "variant_id": "<uuid>", "quantity": 2,
      "notes": "No onions", "modifier_ids": ["<uuid>"] }
  ]
}
```

- `type` is `dine_in` (needs `table_id`), `takeaway` or `remote`.
- `drinks_timing` is `immediate` (default) or `with_order`.
- `pay_first` holds the order until it is paid. It only counts where guests
  choose when to pay, see "When guests pay".
- `client_key` makes a retry return the first order instead of a second one.
- Names, prices, options and station are copied from the menu, so later menu
  edits never change a placed order. Prices sent by a client are ignored.

**Refused lines.** Nothing is written, and the 422 lists every line at fault, so
a cart can keep the rest:

```json
{ "success": false, "message": "2 dishes in this order need another look",
  "error": { "code": "lines_refused", "lines": [
    { "index": 1, "code": "choose_again", "message": "the options of \"Negroni\" have changed. Choose them again" },
    { "index": 3, "code": "unavailable", "message": "a dish in this order is no longer on the menu" } ] } }
```

Editing a dish gives its variants and options new ids, so a cart that was open
meanwhile gets `choose_again`.

**Which station.** The dish's own active station. Otherwise the station that
prepares most of its category (a kitchen wins a tie). Otherwise the only active
station. Otherwise none: the ticket has no station and managers are asked to pick
one with `PATCH /tickets/{id}/station` `{ "station_id": "<uuid>" }`
(`stations.manage`, only while nobody has started). A deleted or inactive station
counts as no station.

## When guests pay

The owner sets one rule for the venue. It applies to new orders, from staff and
from guests; orders already placed keep their way.

| `pay_timing` | A new order | Meant for |
| --- | --- | --- |
| `first` (default) | is held until it is paid | counters, takeaway |
| `after` | is prepared at once, paid at the end | restaurants, bars |
| `any` | is held only when sent with `"pay_first": true` | guests who pay before, during or after |

- `GET /venue/settings` (any signed-in staff) answers `{ "pay_timing": "first" }`.
- `PUT /venue/settings/pay-timing` `{ "pay_timing": "any" }` needs
  `venue.payment_timing`, which only the Owner role has unless the owner gives it
  to another role.
- The guest menu carries `pay_timing`, and a tracked order `awaiting_payment`.
- A bill can be created and paid, also in parts, at any moment under every rule.
- An order that costs nothing is never held.

## Paying first

The API answers `"pay_first": true` for an order that is held. It is placed and its table is taken, but no
station sees its tickets or is told, and moving a ticket forward answers 422.

1. Bill it with `POST /invoices` and take payment with `POST /invoices/{id}/pay`.
2. The payment that clears the balance sets `released_at`. The stations are told
   and the order continues as usual. It is `completed` when served.

`POST /orders/{id}/release` (`orders.create`) sends it to the stations unpaid: the
guest pays at the end after all, and `pay_first` becomes `false`. Where the rule is
`first`, only someone with `stations.manage` may make this exception (403).

The people who take payments (`invoices.manage`) are told that an order waits:
cashiers, or managers where there is no cashier. Nobody is told when whoever placed
the order can take the payment.

An order waits for payment while `pay_first` is true, `released_at` is empty and
it is not cancelled.

## Drinks now, or with the food

Only bar tickets of an order can wait. With `with_order` they are prepared as
usual, then **held** when ready and sent out with the last of the rest,
to the same waiter. If the rest is cancelled, held drinks go out at once.

`PATCH /tickets/{id}/serve-timing` `{ "timing": "immediate" }` changes it later,
until a waiter has it (`orders.create` or `stations.manage`).

## Stations and their people

- `GET /me/board` (`stations.view`): the caller's stations and live tickets.
- `GET /stations` lists each station with its `staff`.
- `GET /stations/staff-options` and `PUT /stations/{id}/staff`
  `{ "user_ids": [] }` (`stations.manage`): people need `stations.view` and
  `orders.update`.
- A station **without** assigned people is worked by everyone with the Kitchen or
  Bar role, by its kind. Other kinds fall back to managers.
- A station with unfinished tickets cannot be deleted or switched off.

To add kitchen or bar users: Staff, invite the person, give them the Kitchen or
Bar role. They land on `/board` after signing in. Picking them on a station is
only needed when a venue has several kitchens or bars.

`PATCH /tickets/{id}/status` `{ "status": "preparing" }` (`orders.update`):
station staff move their own station's tickets to `preparing` and `ready`;
waiters and managers mark `served`; `cancelled` needs `orders.cancel`.

## Finding a waiter

Candidates are active users who hold `orders.create`. Whoever is already carrying
part of the order gets the rest of it. Otherwise, in this order:

1. **Waiters on shift.** The one with the least to carry wins (ready tickets, plus
   table calls of the last ten minutes). A tie goes to whoever placed the order,
   then to the person who has waited longest.
2. **Whoever placed the order**, even if they forgot to go on shift, unless they
   went off shift after placing it.
3. **Owners and managers on shift** (`stations.manage`), for orders nobody else
   can take, such as a guest's own order.

- **On shift** is one flag, set by the waiter's own switch
  (`PUT /me/waiter-availability`) or by a rostered shift (see `SHIFTS.md`).
- **Nobody to send**: the ticket waits, managers are told once, and it goes out
  as soon as somebody comes on shift.
- **Going off shift** hands undelivered tickets and unanswered calls to others.
- The `order-dispatch` job runs every minute. It covers changes made elsewhere,
  such as a rostered shift starting, and closes deliveries that were assigned
  longer ago than `ORDER_AUTO_SERVE_AFTER` (default `10m`, `0` turns it off).
  Those tickets carry `auto_served: true`.

`GET /me/tickets` lists what the caller has to deliver.

## Tables

An order sets its table to `ordering`; once everything is served it is `seated`.
It becomes `available` when the order is paid or cancelled and no other
unfinished order is on it.

## Guests

Public, no token. The venue must be active. Without a table code the menu can
only be read.

- `POST /public/venues/{slug}/tables/{code}/orders`: `guest_name` (required),
  `guest_phone`, `notes`, `drinks_timing`, `client_key`, `lines` as above. At
  most 30 lines, 20 of each, and a size must be chosen when a dish has sizes.
- `GET /public/venues/{slug}/orders/{token}`: progress. The token is random and
  is the only key to the order. It shows no staff names and no internal ids.
- `POST /public/venues/{slug}/tables/{code}/call-waiter` `{ "note": "The bill" }`.

Limits: 6 orders a minute per table, 8 orders per table that nobody started yet,
40 reads a minute per token. A table that is out of service takes no orders.

Each part of a tracked order (`Food`, `Drinks`) is `received`, `preparing`,
`ready`, `on_the_way`, `served` or `cancelled`. `mobile_link`
(`tavola://track/{slug}/{token}`) opens the same order in the guest app.

## Reading

- `GET /orders?status=&type=`, `GET /orders/{id}`, `POST /orders/{id}/cancel`
  (`orders.cancel`, not once everything is served).
- `GET /tickets?status=queued,preparing&station_id=`.
- `GET /calls?all=true`, `POST /calls/{id}/acknowledge`, `POST /calls/{id}/resolve`.
