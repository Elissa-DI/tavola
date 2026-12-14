package postgres

import (
	"context"
	"encoding/json"
	"errors"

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

const orderCols = `id, venue_id, table_id, type, status, guest_name, guest_phone, notes,
	subtotal_cents, currency, created_by, eta_at, placed_at, ready_at, served_at, completed_at,
	cancelled_at, cancel_reason, created_at, updated_at, deleted_at`

func scanOrder(s scanner) (*domain.Order, error) {
	var o domain.Order
	err := s.Scan(&o.ID, &o.VenueID, &o.TableID, &o.Type, &o.Status, &o.GuestName, &o.GuestPhone,
		&o.Notes, &o.SubtotalCents, &o.Currency, &o.CreatedBy, &o.ETAAt, &o.PlacedAt, &o.ReadyAt,
		&o.ServedAt, &o.CompletedAt, &o.CancelledAt, &o.CancelReason, &o.CreatedAt, &o.UpdatedAt, &o.DeletedAt)
	if err != nil {
		return nil, err
	}
	return &o, nil
}

func (r *OrderRepo) CreateOrder(ctx context.Context, o *domain.Order) error {
	_, err := r.q(ctx).Exec(ctx, `
		INSERT INTO orders (id, venue_id, table_id, type, status, guest_name, guest_phone, notes,
			subtotal_cents, currency, created_by, eta_at, placed_at, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)`,
		o.ID, o.VenueID, o.TableID, o.Type, o.Status, o.GuestName, o.GuestPhone, o.Notes,
		o.SubtotalCents, o.Currency, o.CreatedBy, o.ETAAt, o.PlacedAt, o.CreatedAt, o.UpdatedAt)
	return err
}

func (r *OrderRepo) GetOrder(ctx context.Context, venueID, id uuid.UUID) (*domain.Order, error) {
	o, err := scanOrder(r.q(ctx).QueryRow(ctx,
		`SELECT `+orderCols+` FROM orders WHERE venue_id=$1 AND id=$2 AND deleted_at IS NULL`, venueID, id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return o, nil
}

func (r *OrderRepo) ListOrders(ctx context.Context, venueID uuid.UUID, f repository.OrderFilter) ([]domain.Order, error) {
	rows, err := r.q(ctx).Query(ctx, `
		SELECT `+orderCols+` FROM orders
		WHERE venue_id=$1 AND deleted_at IS NULL
		  AND ($2 = '' OR status = $2)
		  AND ($3 = '' OR type = $3)
		ORDER BY placed_at DESC`,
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

func (r *OrderRepo) UpdateOrder(ctx context.Context, o *domain.Order) error {
	ct, err := r.q(ctx).Exec(ctx, `
		UPDATE orders SET status=$3, subtotal_cents=$4, notes=$5, eta_at=$6, ready_at=$7,
			served_at=$8, completed_at=$9, cancelled_at=$10, cancel_reason=$11, updated_at=now()
		WHERE venue_id=$1 AND id=$2 AND deleted_at IS NULL`,
		o.VenueID, o.ID, o.Status, o.SubtotalCents, o.Notes, o.ETAAt, o.ReadyAt,
		o.ServedAt, o.CompletedAt, o.CancelledAt, o.CancelReason)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// --- tickets ---

const ticketCols = `id, venue_id, order_id, station_id, status, serve_timing, assigned_waiter_id, est_prep_minutes,
	queued_at, preparing_at, ready_at, served_at, cancelled_at, created_at, updated_at`

func scanTicket(s scanner) (*domain.Ticket, error) {
	var t domain.Ticket
	err := s.Scan(&t.ID, &t.VenueID, &t.OrderID, &t.StationID, &t.Status, &t.ServeTiming, &t.AssignedWaiterID,
		&t.EstPrepMinutes, &t.QueuedAt, &t.PreparingAt, &t.ReadyAt, &t.ServedAt, &t.CancelledAt,
		&t.CreatedAt, &t.UpdatedAt)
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
	t, err := scanTicket(r.q(ctx).QueryRow(ctx,
		`SELECT `+ticketCols+` FROM tickets WHERE venue_id=$1 AND id=$2`, venueID, id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return t, nil
}

func (r *OrderRepo) ListTickets(ctx context.Context, venueID uuid.UUID, f repository.TicketFilter) ([]domain.Ticket, error) {
	rows, err := r.q(ctx).Query(ctx, `
		SELECT `+ticketCols+` FROM tickets
		WHERE venue_id=$1
		  AND ($2 = '' OR status = $2)
		  AND ($3::uuid IS NULL OR station_id = $3)
		  AND ($4::uuid IS NULL OR assigned_waiter_id = $4)
		ORDER BY queued_at`,
		venueID, string(f.Status), f.StationID, f.WaiterID)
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

func (r *OrderRepo) ListTicketsByOrder(ctx context.Context, orderID uuid.UUID) ([]domain.Ticket, error) {
	rows, err := r.q(ctx).Query(ctx,
		`SELECT `+ticketCols+` FROM tickets WHERE order_id=$1 ORDER BY queued_at`, orderID)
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

func (r *OrderRepo) UpdateTicket(ctx context.Context, t *domain.Ticket) error {
	ct, err := r.q(ctx).Exec(ctx, `
		UPDATE tickets SET status=$3, serve_timing=$4, assigned_waiter_id=$5, preparing_at=$6, ready_at=$7,
			served_at=$8, cancelled_at=$9, updated_at=now()
		WHERE venue_id=$1 AND id=$2`,
		t.VenueID, t.ID, t.Status, t.ServeTiming, t.AssignedWaiterID, t.PreparingAt, t.ReadyAt, t.ServedAt, t.CancelledAt)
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
	return r.listItems(ctx, `WHERE order_id=$1 ORDER BY created_at`, orderID)
}

func (r *OrderRepo) ListItemsByTicket(ctx context.Context, ticketID uuid.UUID) ([]domain.OrderItem, error) {
	return r.listItems(ctx, `WHERE ticket_id=$1 ORDER BY created_at`, ticketID)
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
