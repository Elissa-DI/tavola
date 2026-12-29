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

// InvoiceRepo is the Postgres implementation of repository.InvoiceRepository.
type InvoiceRepo struct{ *Store }

// NewInvoiceRepo constructs an InvoiceRepo.
func NewInvoiceRepo(s *Store) *InvoiceRepo { return &InvoiceRepo{s} }

var _ repository.InvoiceRepository = (*InvoiceRepo)(nil)

// NextNumber upserts the venue's counter and returns the allocated value. Run
// inside the invoice-creating Tx so numbering is gap-free under concurrency.
func (r *InvoiceRepo) NextNumber(ctx context.Context, venueID uuid.UUID) (int64, error) {
	var n int64
	err := r.q(ctx).QueryRow(ctx, `
		INSERT INTO invoice_counters (venue_id, next_value) VALUES ($1, 2)
		ON CONFLICT (venue_id) DO UPDATE SET next_value = invoice_counters.next_value + 1
		RETURNING next_value - 1`, venueID).Scan(&n)
	return n, err
}

// --- invoices ---

const invoiceCols = `id, venue_id, order_id, number, status, currency, subtotal_cents, tax_cents,
	tip_cents, discount_cents, total_cents, amount_paid_cents, guest_name, guest_email, guest_phone,
	notes, issued_by, issued_at, paid_at, voided_at, created_at, updated_at, deleted_at`

func scanInvoice(s scanner) (*domain.Invoice, error) {
	var i domain.Invoice
	err := s.Scan(&i.ID, &i.VenueID, &i.OrderID, &i.Number, &i.Status, &i.Currency, &i.SubtotalCents,
		&i.TaxCents, &i.TipCents, &i.DiscountCents, &i.TotalCents, &i.AmountPaidCents, &i.GuestName,
		&i.GuestEmail, &i.GuestPhone, &i.Notes, &i.IssuedBy, &i.IssuedAt, &i.PaidAt, &i.VoidedAt,
		&i.CreatedAt, &i.UpdatedAt, &i.DeletedAt)
	if err != nil {
		return nil, err
	}
	return &i, nil
}

func (r *InvoiceRepo) CreateInvoice(ctx context.Context, i *domain.Invoice) error {
	_, err := r.q(ctx).Exec(ctx, `
		INSERT INTO invoices (id, venue_id, order_id, number, status, currency, subtotal_cents, tax_cents,
			tip_cents, discount_cents, total_cents, amount_paid_cents, guest_name, guest_email, guest_phone,
			notes, issued_by, issued_at, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20)`,
		i.ID, i.VenueID, i.OrderID, i.Number, i.Status, i.Currency, i.SubtotalCents, i.TaxCents,
		i.TipCents, i.DiscountCents, i.TotalCents, i.AmountPaidCents, i.GuestName, i.GuestEmail,
		i.GuestPhone, i.Notes, i.IssuedBy, i.IssuedAt, i.CreatedAt, i.UpdatedAt)
	if err != nil && isUnique(err) {
		return domain.ErrConflict
	}
	return err
}

func (r *InvoiceRepo) GetInvoice(ctx context.Context, venueID, id uuid.UUID) (*domain.Invoice, error) {
	return r.getInvoice(ctx, venueID, id, "")
}

// LockInvoice is GetInvoice with a row lock held until the Tx ends.
func (r *InvoiceRepo) LockInvoice(ctx context.Context, venueID, id uuid.UUID) (*domain.Invoice, error) {
	return r.getInvoice(ctx, venueID, id, " FOR UPDATE")
}

func (r *InvoiceRepo) getInvoice(ctx context.Context, venueID, id uuid.UUID, lock string) (*domain.Invoice, error) {
	inv, err := scanInvoice(r.q(ctx).QueryRow(ctx,
		`SELECT `+invoiceCols+` FROM invoices WHERE venue_id=$1 AND id=$2 AND deleted_at IS NULL`+lock, venueID, id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return inv, nil
}

func (r *InvoiceRepo) GetActiveByOrder(ctx context.Context, venueID, orderID uuid.UUID) (*domain.Invoice, error) {
	inv, err := scanInvoice(r.q(ctx).QueryRow(ctx,
		`SELECT `+invoiceCols+` FROM invoices
		 WHERE venue_id=$1 AND order_id=$2 AND status <> 'void' AND deleted_at IS NULL
		 ORDER BY created_at DESC LIMIT 1`, venueID, orderID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return inv, nil
}

func (r *InvoiceRepo) ListInvoices(ctx context.Context, venueID uuid.UUID, f repository.InvoiceFilter) ([]domain.Invoice, error) {
	rows, err := r.q(ctx).Query(ctx, `
		SELECT `+invoiceCols+` FROM invoices
		WHERE venue_id=$1 AND deleted_at IS NULL
		  AND ($2 = '' OR status = $2)
		ORDER BY issued_at DESC`, venueID, string(f.Status))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Invoice{}
	for rows.Next() {
		inv, err := scanInvoice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *inv)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, r.fillPaymentMethods(ctx, venueID, out)
}

// fillPaymentMethods adds how each listed invoice was paid, in one query.
func (r *InvoiceRepo) fillPaymentMethods(ctx context.Context, venueID uuid.UUID, invoices []domain.Invoice) error {
	rows, err := r.q(ctx).Query(ctx, `
		SELECT invoice_id, array_agg(DISTINCT method ORDER BY method) FROM payments
		WHERE venue_id=$1 AND status='succeeded' GROUP BY invoice_id`, venueID)
	if err != nil {
		return err
	}
	defer rows.Close()
	methods := map[uuid.UUID][]domain.PaymentMethod{}
	for rows.Next() {
		var id uuid.UUID
		var used []string
		if err := rows.Scan(&id, &used); err != nil {
			return err
		}
		for _, m := range used {
			methods[id] = append(methods[id], domain.PaymentMethod(m))
		}
	}
	for i := range invoices {
		invoices[i].PaymentMethods = methods[invoices[i].ID]
	}
	return rows.Err()
}

func (r *InvoiceRepo) UpdateInvoice(ctx context.Context, i *domain.Invoice) error {
	ct, err := r.q(ctx).Exec(ctx, `
		UPDATE invoices SET status=$3, currency=$4, subtotal_cents=$5, tax_cents=$6, tip_cents=$7,
			discount_cents=$8, total_cents=$9, amount_paid_cents=$10, guest_name=$11, guest_email=$12,
			guest_phone=$13, notes=$14, paid_at=$15, voided_at=$16, updated_at=now()
		WHERE venue_id=$1 AND id=$2 AND deleted_at IS NULL`,
		i.VenueID, i.ID, i.Status, i.Currency, i.SubtotalCents, i.TaxCents, i.TipCents,
		i.DiscountCents, i.TotalCents, i.AmountPaidCents, i.GuestName, i.GuestEmail,
		i.GuestPhone, i.Notes, i.PaidAt, i.VoidedAt)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// --- invoice items ---

func (r *InvoiceRepo) CreateInvoiceItem(ctx context.Context, it *domain.InvoiceItem) error {
	_, err := r.q(ctx).Exec(ctx, `
		INSERT INTO invoice_items (id, invoice_id, venue_id, description, quantity, unit_price_cents,
			line_total_cents, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		it.ID, it.InvoiceID, it.VenueID, it.Description, it.Quantity, it.UnitPriceCents,
		it.LineTotalCents, it.CreatedAt)
	return err
}

func (r *InvoiceRepo) ListItemsByInvoice(ctx context.Context, invoiceID uuid.UUID) ([]domain.InvoiceItem, error) {
	rows, err := r.q(ctx).Query(ctx, `
		SELECT id, invoice_id, venue_id, description, quantity, unit_price_cents, line_total_cents, created_at
		FROM invoice_items WHERE invoice_id=$1 ORDER BY created_at`, invoiceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.InvoiceItem{}
	for rows.Next() {
		var it domain.InvoiceItem
		if err := rows.Scan(&it.ID, &it.InvoiceID, &it.VenueID, &it.Description, &it.Quantity,
			&it.UnitPriceCents, &it.LineTotalCents, &it.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// --- payments ---

const paymentCols = `id, venue_id, invoice_id, provider, method, amount_cents, currency, status,
	provider_ref, idempotency_key, error, created_by, metadata, captured_at, created_at, updated_at`

func scanPayment(s scanner) (*domain.Payment, error) {
	var p domain.Payment
	var meta []byte
	err := s.Scan(&p.ID, &p.VenueID, &p.InvoiceID, &p.Provider, &p.Method, &p.AmountCents, &p.Currency,
		&p.Status, &p.ProviderRef, &p.IdempotencyKey, &p.Error, &p.CreatedBy, &meta, &p.CapturedAt,
		&p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		return nil, err
	}
	if len(meta) > 0 {
		_ = json.Unmarshal(meta, &p.Metadata)
	}
	return &p, nil
}

func (r *InvoiceRepo) CreatePayment(ctx context.Context, p *domain.Payment) error {
	meta, err := json.Marshal(p.Metadata)
	if err != nil {
		return err
	}
	if len(p.Metadata) == 0 {
		meta = []byte("{}")
	}
	_, err = r.q(ctx).Exec(ctx, `
		INSERT INTO payments (id, venue_id, invoice_id, provider, method, amount_cents, currency, status,
			provider_ref, idempotency_key, error, created_by, metadata, captured_at, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
		p.ID, p.VenueID, p.InvoiceID, p.Provider, p.Method, p.AmountCents, p.Currency, p.Status,
		p.ProviderRef, p.IdempotencyKey, p.Error, p.CreatedBy, meta, p.CapturedAt, p.CreatedAt, p.UpdatedAt)
	if err != nil && isUnique(err) {
		return domain.ErrConflict
	}
	return err
}

func (r *InvoiceRepo) GetPaymentByIdempotencyKey(ctx context.Context, venueID uuid.UUID, key string) (*domain.Payment, error) {
	p, err := scanPayment(r.q(ctx).QueryRow(ctx,
		`SELECT `+paymentCols+` FROM payments WHERE venue_id=$1 AND idempotency_key=$2`, venueID, key))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return p, nil
}

func (r *InvoiceRepo) ListPaymentsByInvoice(ctx context.Context, invoiceID uuid.UUID) ([]domain.Payment, error) {
	rows, err := r.q(ctx).Query(ctx,
		`SELECT `+paymentCols+` FROM payments WHERE invoice_id=$1 ORDER BY created_at`, invoiceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Payment{}
	for rows.Next() {
		p, err := scanPayment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}
