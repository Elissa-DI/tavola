package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// OrderRepo is the Postgres implementation of repository.OrderRepository.
type OrderRepo struct{ *Store }

// NewOrderRepo constructs an OrderRepo.
func NewOrderRepo(s *Store) *OrderRepo { return &OrderRepo{s} }

var _ repository.OrderRepository = (*OrderRepo)(nil)

// --- orders ---

// staffName renders a user's display name, falling back to the email.
func staffName(alias string) string {
	return `COALESCE(NULLIF(TRIM(` + alias + `.first_name || ' ' || ` + alias + `.last_name), ''), ` + alias + `.email, '')`
}

var orderSelect = `SELECT o.id, o.venue_id, o.table_id, o.type, o.status, o.guest_name, o.guest_phone, o.notes,
	o.subtotal_cents, o.currency, o.created_by, o.eta_at, o.placed_at, o.ready_at, o.served_at, o.completed_at,
	o.cancelled_at, o.cancel_reason, o.created_at, o.updated_at, o.deleted_at,
	o.source, o.drinks_timing, COALESCE(o.public_token, ''), COALESCE(o.client_key, ''),
	o.pay_first, o.released_at, bill.id, COALESCE(bill.number, ''), COALESCE(bill.status, ''),
	COALESCE(tb.label, ''), ` + staffName("cu") + `,
	ARRAY(SELECT DISTINCT s.name FROM tickets t JOIN stations s ON s.id = t.station_id WHERE t.order_id = o.id ORDER BY s.name)
	FROM orders o
	LEFT JOIN tables tb ON tb.id = o.table_id
	LEFT JOIN users cu ON cu.id = o.created_by
	LEFT JOIN LATERAL (
		SELECT i.id, i.number, i.status FROM invoices i
		WHERE i.venue_id = o.venue_id AND i.order_id = o.id AND i.status <> 'void' AND i.deleted_at IS NULL
		ORDER BY i.created_at DESC LIMIT 1
	) bill ON true `

func scanOrder(s scanner) (*domain.Order, error) {
	var o domain.Order
	var billID *uuid.UUID
	var bill domain.OrderBill
	err := s.Scan(&o.ID, &o.VenueID, &o.TableID, &o.Type, &o.Status, &o.GuestName, &o.GuestPhone,
		&o.Notes, &o.SubtotalCents, &o.Currency, &o.CreatedBy, &o.ETAAt, &o.PlacedAt, &o.ReadyAt,
		&o.ServedAt, &o.CompletedAt, &o.CancelledAt, &o.CancelReason, &o.CreatedAt, &o.UpdatedAt, &o.DeletedAt,
		&o.Source, &o.DrinksTiming, &o.PublicToken, &o.ClientKey,
		&o.PayFirst, &o.ReleasedAt, &billID, &bill.Number, &bill.Status,
		&o.TableLabel, &o.CreatedByName, &o.StationNames)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	if billID != nil {
		bill.ID = *billID
		o.Bill = &bill
	}
	return &o, nil
}

func (r *OrderRepo) CreateOrder(ctx context.Context, o *domain.Order) error {
	_, err := r.q(ctx).Exec(ctx, `
		INSERT INTO orders (id, venue_id, table_id, type, status, guest_name, guest_phone, notes,
			subtotal_cents, currency, created_by, eta_at, placed_at, created_at, updated_at,
			source, drinks_timing, public_token, client_key, pay_first)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,NULLIF($18,''),NULLIF($19,''),$20)`,
		o.ID, o.VenueID, o.TableID, o.Type, o.Status, o.GuestName, o.GuestPhone, o.Notes,
		o.SubtotalCents, o.Currency, o.CreatedBy, o.ETAAt, o.PlacedAt, o.CreatedAt, o.UpdatedAt,
		o.Source, o.DrinksTiming, o.PublicToken, o.ClientKey, o.PayFirst)
	if err != nil && isUnique(err) {
		return domain.ErrConflict
	}
	return err
}

func (r *OrderRepo) GetOrder(ctx context.Context, venueID, id uuid.UUID) (*domain.Order, error) {
	return scanOrder(r.q(ctx).QueryRow(ctx,
		orderSelect+`WHERE o.venue_id=$1 AND o.id=$2 AND o.deleted_at IS NULL`, venueID, id))
}

func (r *OrderRepo) GetOrderByClientKey(ctx context.Context, venueID uuid.UUID, key string) (*domain.Order, error) {
	return scanOrder(r.q(ctx).QueryRow(ctx,
		orderSelect+`WHERE o.venue_id=$1 AND o.client_key=$2 AND o.deleted_at IS NULL`, venueID, key))
}

func (r *OrderRepo) GetOrderByPublicToken(ctx context.Context, venueID uuid.UUID, token string) (*domain.Order, error) {
	return scanOrder(r.q(ctx).QueryRow(ctx,
		orderSelect+`WHERE o.venue_id=$1 AND o.public_token=$2 AND o.deleted_at IS NULL`, venueID, token))
}

func (r *OrderRepo) ListOrders(ctx context.Context, venueID uuid.UUID, f repository.OrderFilter) ([]domain.Order, error) {
	rows, err := r.q(ctx).Query(ctx, orderSelect+`
		WHERE o.venue_id=$1 AND o.deleted_at IS NULL
		  AND ($2 = '' OR o.status = $2)
		  AND ($3 = '' OR o.type = $3)
		ORDER BY o.placed_at DESC`,
		venueID, string(f.Status), string(f.Type))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Order{}
	for rows.Next() {
		o, err := scanOrder(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *o)
	}
	return out, rows.Err()
}

func (r *OrderRepo) LockOrder(ctx context.Context, venueID, id uuid.UUID) error {
	var got uuid.UUID
	err := r.q(ctx).QueryRow(ctx,
		`SELECT id FROM orders WHERE venue_id=$1 AND id=$2 AND deleted_at IS NULL FOR UPDATE`, venueID, id).Scan(&got)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	return err
}

func (r *OrderRepo) OpenBillNumber(ctx context.Context, venueID, orderID uuid.UUID) (string, error) {
	var number string
	err := r.q(ctx).QueryRow(ctx, `
		SELECT number FROM invoices
		WHERE venue_id=$1 AND order_id=$2 AND status NOT IN ('void','refunded') AND deleted_at IS NULL
		ORDER BY created_at DESC LIMIT 1`, venueID, orderID).Scan(&number)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return number, err
}

func (r *OrderRepo) CountUnstartedGuestOrders(ctx context.Context, venueID, tableID uuid.UUID) (int, error) {
	var n int
	err := r.q(ctx).QueryRow(ctx, `
		SELECT count(*) FROM orders
		WHERE venue_id=$1 AND table_id=$2 AND source='guest' AND status='open' AND deleted_at IS NULL`,
		venueID, tableID).Scan(&n)
	return n, err
}

func (r *OrderRepo) UpdateOrder(ctx context.Context, o *domain.Order) error {
	ct, err := r.q(ctx).Exec(ctx, `
		UPDATE orders SET status=$3, subtotal_cents=$4, notes=$5, eta_at=$6, ready_at=$7,
			served_at=$8, completed_at=$9, cancelled_at=$10, cancel_reason=$11, pay_first=$12,
			released_at=$13, updated_at=now()
		WHERE venue_id=$1 AND id=$2 AND deleted_at IS NULL`,
		o.VenueID, o.ID, o.Status, o.SubtotalCents, o.Notes, o.ETAAt, o.ReadyAt,
		o.ServedAt, o.CompletedAt, o.CancelledAt, o.CancelReason, o.PayFirst, o.ReleasedAt)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// --- the order's table ---

// tableHasLiveOrder matches tables another order still needs: one that is not
// settled yet, or one with something on its way. A served order whose bill was
// never settled stops counting after 12 hours, so it cannot block a table for ever.
const tableHasLiveOrder = `EXISTS (
	SELECT 1 FROM orders o
	WHERE o.table_id = tables.id AND o.venue_id = tables.venue_id AND o.deleted_at IS NULL
	  AND (o.status IN ('open','in_progress','ready')
	       OR (o.status = 'served' AND o.served_at > now() - interval '12 hours')
	       OR (o.status = 'completed' AND EXISTS (
	           SELECT 1 FROM tickets t WHERE t.order_id = o.id AND t.status IN ('queued','preparing','ready')))))`

func (r *OrderRepo) OccupyTable(ctx context.Context, venueID, tableID uuid.UUID) error {
	// Always writes, so it waits for a concurrent release of the same table.
	_, err := r.q(ctx).Exec(ctx, `
		UPDATE tables SET
			state = CASE WHEN state = 'out_of_service' THEN state ELSE 'ordering' END,
			held_until = NULL, updated_at = now()
		WHERE venue_id=$1 AND id=$2 AND deleted_at IS NULL`, venueID, tableID)
	return err
}

func (r *OrderRepo) SeatTable(ctx context.Context, venueID, tableID uuid.UUID) error {
	_, err := r.q(ctx).Exec(ctx, `
		UPDATE tables SET state='seated', updated_at=now()
		WHERE venue_id=$1 AND id=$2 AND state='ordering' AND deleted_at IS NULL
		  AND NOT EXISTS (SELECT 1 FROM orders o WHERE o.table_id=tables.id AND o.deleted_at IS NULL
		                  AND o.status IN ('open','in_progress','ready'))`, venueID, tableID)
	return err
}

func (r *OrderRepo) ReleaseTableIfIdle(ctx context.Context, venueID, tableID uuid.UUID) error {
	// Lock first: the check below must see an order placed a moment ago.
	if _, err := r.q(ctx).Exec(ctx,
		`SELECT 1 FROM tables WHERE venue_id=$1 AND id=$2 FOR UPDATE`, venueID, tableID); err != nil {
		return err
	}
	_, err := r.q(ctx).Exec(ctx, `
		UPDATE tables SET state='available', held_until=NULL, updated_at=now()
		WHERE venue_id=$1 AND id=$2 AND deleted_at IS NULL
		  AND state IN ('seated','ordering','bill_requested')
		  AND NOT `+tableHasLiveOrder, venueID, tableID)
	return err
}

// --- tickets ---

var ticketSelect = `SELECT t.id, t.venue_id, t.order_id, t.station_id, t.status, t.serve_timing, t.assigned_waiter_id,
	t.est_prep_minutes, t.queued_at, t.preparing_at, t.ready_at, t.served_at, t.cancelled_at, t.created_at, t.updated_at,
	t.assigned_at, t.waiting_notified_at, t.auto_served,
	COALESCE(st.name, ''), COALESCE(st.kind, ''), ` + staffName("wu") + `,
	o.type, o.source, o.notes, o.guest_name, COALESCE(tb.label, ''), o.placed_at, o.created_by, ` + staffName("cu") + `
	FROM tickets t
	JOIN orders o ON o.id = t.order_id
	LEFT JOIN stations st ON st.id = t.station_id
	LEFT JOIN users wu ON wu.id = t.assigned_waiter_id
	LEFT JOIN tables tb ON tb.id = o.table_id
	LEFT JOIN users cu ON cu.id = o.created_by `

func scanTicket(s scanner) (*domain.Ticket, error) {
	var t domain.Ticket
	err := s.Scan(&t.ID, &t.VenueID, &t.OrderID, &t.StationID, &t.Status, &t.ServeTiming, &t.AssignedWaiterID,
		&t.EstPrepMinutes, &t.QueuedAt, &t.PreparingAt, &t.ReadyAt, &t.ServedAt, &t.CancelledAt,
		&t.CreatedAt, &t.UpdatedAt, &t.AssignedAt, &t.WaitingNotifiedAt, &t.AutoServed,
		&t.StationName, &t.StationKind, &t.AssignedWaiterName,
		&t.OrderType, &t.OrderSource, &t.OrderNotes, &t.GuestName, &t.TableLabel, &t.PlacedAt,
		&t.CreatedBy, &t.CreatedByName)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func (r *OrderRepo) CreateTicket(ctx context.Context, t *domain.Ticket) error {
	_, err := r.q(ctx).Exec(ctx, `
		INSERT INTO tickets (id, venue_id, order_id, station_id, status, serve_timing, assigned_waiter_id,
			est_prep_minutes, queued_at, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		t.ID, t.VenueID, t.OrderID, t.StationID, t.Status, t.ServeTiming, t.AssignedWaiterID,
		t.EstPrepMinutes, t.QueuedAt, t.CreatedAt, t.UpdatedAt)
	return err
}

func (r *OrderRepo) GetTicket(ctx context.Context, venueID, id uuid.UUID) (*domain.Ticket, error) {
	t, err := scanTicket(r.q(ctx).QueryRow(ctx, ticketSelect+`WHERE t.venue_id=$1 AND t.id=$2`, venueID, id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return t, nil
}

// ListTickets returns tickets with their items, in two queries.
func (r *OrderRepo) ListTickets(ctx context.Context, venueID uuid.UUID, f repository.TicketFilter) ([]domain.Ticket, error) {
	var statuses []string
	for _, s := range f.Statuses {
		statuses = append(statuses, string(s))
	}
	out, err := r.queryTickets(ctx, ticketSelect+`
		WHERE t.venue_id=$1
		  AND (o.released_at IS NOT NULL OR NOT o.pay_first)
		  AND ($2::text[] IS NULL OR t.status = ANY($2))
		  AND ($3::uuid[] IS NULL OR t.station_id = ANY($3))
		  AND ($4::uuid IS NULL OR t.assigned_waiter_id = $4)
		  AND ($5::timestamptz IS NULL OR t.status <> 'ready' OR t.ready_at > $5)
		ORDER BY t.queued_at, t.id`,
		venueID, statuses, f.StationIDs, f.WaiterID, f.ReadySince)
	if err != nil {
		return nil, err
	}
	return out, r.attachItems(ctx, out)
}

// ListTicketsByOrder returns one order's tickets with their items.
func (r *OrderRepo) ListTicketsByOrder(ctx context.Context, orderID uuid.UUID) ([]domain.Ticket, error) {
	out, err := r.queryTickets(ctx, ticketSelect+`WHERE t.order_id=$1 ORDER BY st.sort_order NULLS LAST, t.queued_at, t.id`, orderID)
	if err != nil {
		return nil, err
	}
	return out, r.attachItems(ctx, out)
}

func (r *OrderRepo) ListOverdueTickets(ctx context.Context, assignedBefore time.Time) ([]domain.Ticket, error) {
	return r.queryTickets(ctx, ticketSelect+`
		WHERE t.status='ready' AND t.assigned_waiter_id IS NOT NULL AND t.assigned_at < $1
		ORDER BY t.assigned_at`, assignedBefore)
}

func (r *OrderRepo) queryTickets(ctx context.Context, q string, args ...any) ([]domain.Ticket, error) {
	rows, err := r.q(ctx).Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Ticket{}
	for rows.Next() {
		t, err := scanTicket(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

func (r *OrderRepo) attachItems(ctx context.Context, tickets []domain.Ticket) error {
	if len(tickets) == 0 {
		return nil
	}
	index := make(map[uuid.UUID]int, len(tickets))
	ids := make([]uuid.UUID, len(tickets))
	for i, t := range tickets {
		index[t.ID], ids[i] = i, t.ID
	}
	items, err := r.listItems(ctx, `WHERE ticket_id = ANY($1) ORDER BY created_at, id`, ids)
	if err != nil {
		return err
	}
	for _, it := range items {
		if it.TicketID != nil {
			i := index[*it.TicketID]
			tickets[i].Items = append(tickets[i].Items, it)
		}
	}
	return nil
}

func (r *OrderRepo) ListOrdersAwaitingWaiter(ctx context.Context, venueID *uuid.UUID, readySince time.Time) ([]repository.OrderRef, error) {
	return r.orderRefs(ctx, `
		SELECT t.venue_id, t.order_id FROM tickets t
		WHERE t.status='ready' AND t.assigned_waiter_id IS NULL AND t.ready_at > $2
		  AND ($1::uuid IS NULL OR t.venue_id=$1)
		GROUP BY t.venue_id, t.order_id ORDER BY MIN(t.ready_at)`, venueID, readySince)
}

func (r *OrderRepo) ReleaseOffShiftTickets(ctx context.Context, venueID *uuid.UUID) ([]repository.OrderRef, error) {
	return r.orderRefs(ctx, `
		UPDATE tickets t SET assigned_waiter_id=NULL, assigned_at=NULL, waiting_notified_at=NULL, updated_at=now()
		FROM orders o
		WHERE o.id = t.order_id AND t.status='ready' AND t.assigned_waiter_id IS NOT NULL
		  AND ($1::uuid IS NULL OR t.venue_id=$1)
		  AND NOT EXISTS (`+onShiftWaiters+` AND w.venue_id=t.venue_id AND w.user_id=t.assigned_waiter_id)
		  AND NOT (t.assigned_waiter_id = o.created_by AND NOT `+leftSince("t.venue_id", "o.created_by", "o.placed_at")+`)
		RETURNING t.venue_id, t.order_id`, venueID)
}

func (r *OrderRepo) orderRefs(ctx context.Context, q string, args ...any) ([]repository.OrderRef, error) {
	rows, err := r.q(ctx).Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (repository.OrderRef, error) {
		var ref repository.OrderRef
		err := row.Scan(&ref.VenueID, &ref.OrderID)
		return ref, err
	})
}

// SetTicketStation reroutes a ticket and its lines to another station.
func (r *OrderRepo) SetTicketStation(ctx context.Context, venueID, ticketID, stationID uuid.UUID) error {
	if _, err := r.q(ctx).Exec(ctx,
		`UPDATE tickets SET station_id=$3, updated_at=now() WHERE venue_id=$1 AND id=$2`,
		venueID, ticketID, stationID); err != nil {
		return err
	}
	_, err := r.q(ctx).Exec(ctx,
		`UPDATE order_items SET station_id=$3 WHERE venue_id=$1 AND ticket_id=$2`, venueID, ticketID, stationID)
	return err
}

func (r *OrderRepo) UpdateTicket(ctx context.Context, t *domain.Ticket) error {
	ct, err := r.q(ctx).Exec(ctx, `
		UPDATE tickets SET status=$3, serve_timing=$4, assigned_waiter_id=$5, preparing_at=$6, ready_at=$7,
			served_at=$8, cancelled_at=$9, assigned_at=$10, waiting_notified_at=$11, auto_served=$12, updated_at=now()
		WHERE venue_id=$1 AND id=$2`,
		t.VenueID, t.ID, t.Status, t.ServeTiming, t.AssignedWaiterID, t.PreparingAt, t.ReadyAt, t.ServedAt, t.CancelledAt,
		t.AssignedAt, t.WaitingNotifiedAt, t.AutoServed)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// --- order items ---

func (r *OrderRepo) CreateOrderItem(ctx context.Context, i *domain.OrderItem) error {
	mods, err := json.Marshal(i.Modifiers)
	if err != nil {
		return err
	}
	if len(i.Modifiers) == 0 {
		mods = []byte("[]")
	}
	_, err = r.q(ctx).Exec(ctx, `
		INSERT INTO order_items (id, order_id, ticket_id, venue_id, menu_item_id, variant_id, station_id,
			name_snapshot, variant_name, unit_price_cents, quantity, line_total_cents, notes, modifiers, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)`,
		i.ID, i.OrderID, i.TicketID, i.VenueID, i.MenuItemID, i.VariantID, i.StationID,
		i.NameSnapshot, i.VariantName, i.UnitPriceCents, i.Quantity, i.LineTotalCents, i.Notes, mods, i.CreatedAt)
	return err
}

const orderItemCols = `id, order_id, ticket_id, venue_id, menu_item_id, variant_id, station_id,
	name_snapshot, variant_name, unit_price_cents, quantity, line_total_cents, notes, modifiers, created_at`

func scanOrderItem(s scanner) (*domain.OrderItem, error) {
	var i domain.OrderItem
	var mods []byte
	err := s.Scan(&i.ID, &i.OrderID, &i.TicketID, &i.VenueID, &i.MenuItemID, &i.VariantID, &i.StationID,
		&i.NameSnapshot, &i.VariantName, &i.UnitPriceCents, &i.Quantity, &i.LineTotalCents, &i.Notes,
		&mods, &i.CreatedAt)
	if err != nil {
		return nil, err
	}
	if len(mods) > 0 {
		if err := json.Unmarshal(mods, &i.Modifiers); err != nil {
			return nil, err
		}
	}
	return &i, nil
}

func (r *OrderRepo) ListItemsByOrder(ctx context.Context, orderID uuid.UUID) ([]domain.OrderItem, error) {
	return r.listItems(ctx, `WHERE order_id=$1 AND NOT EXISTS (
		SELECT 1 FROM tickets t WHERE t.id = order_items.ticket_id AND t.status = 'cancelled')
		ORDER BY created_at, id`, orderID)
}

func (r *OrderRepo) listItems(ctx context.Context, where string, arg any) ([]domain.OrderItem, error) {
	rows, err := r.q(ctx).Query(ctx, `SELECT `+orderItemCols+` FROM order_items `+where, arg)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.OrderItem{}
	for rows.Next() {
		i, err := scanOrderItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *i)
	}
	return out, rows.Err()
}
