package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// BillingRepo is the Postgres implementation of repository.BillingRepository.
type BillingRepo struct{ *Store }

// NewBillingRepo constructs a BillingRepo.
func NewBillingRepo(s *Store) *BillingRepo { return &BillingRepo{s} }

var _ repository.BillingRepository = (*BillingRepo)(nil)

func (r *BillingRepo) LockVenue(ctx context.Context, venueID uuid.UUID) error {
	_, err := r.q(ctx).Exec(ctx,
		`SELECT pg_advisory_xact_lock(hashtextextended('subscription:' || $1::text, 0))`, venueID.String())
	return err
}

const subPaymentCols = `id, venue_id, package_id, package_name, billing_cycle, kind, status, provider,
	provider_ref, is_test, method, currency, price_cents, credit_cents, amount_cents, period_start,
	period_end, from_package_id, from_billing_cycle, from_state, from_period_end, idempotency_key,
	error, created_by, expires_at, paid_at, created_at, updated_at`

func (r *BillingRepo) Create(ctx context.Context, p *domain.SubscriptionPayment) error {
	_, err := r.q(ctx).Exec(ctx, `INSERT INTO subscription_payments (`+subPaymentCols+`)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28)`,
		p.ID, p.VenueID, p.PackageID, p.PackageName, p.BillingCycle, p.Kind, p.Status, p.Provider,
		p.ProviderRef, p.IsTest, p.Method, p.Currency, p.PriceCents, p.CreditCents, p.AmountCents, p.PeriodStart,
		p.PeriodEnd, p.FromPackageID, p.FromBillingCycle, p.FromState, p.FromPeriodEnd, p.IdempotencyKey,
		p.Error, p.CreatedBy, p.ExpiresAt, p.PaidAt, p.CreatedAt, p.UpdatedAt)
	if isUnique(err) {
		return domain.ErrConflict
	}
	return err
}

func scanSubPayment(row scanner) (*domain.SubscriptionPayment, error) {
	var p domain.SubscriptionPayment
	err := row.Scan(&p.ID, &p.VenueID, &p.PackageID, &p.PackageName, &p.BillingCycle, &p.Kind, &p.Status,
		&p.Provider, &p.ProviderRef, &p.IsTest, &p.Method, &p.Currency, &p.PriceCents, &p.CreditCents,
		&p.AmountCents, &p.PeriodStart, &p.PeriodEnd, &p.FromPackageID, &p.FromBillingCycle, &p.FromState,
		&p.FromPeriodEnd, &p.IdempotencyKey, &p.Error, &p.CreatedBy, &p.ExpiresAt, &p.PaidAt,
		&p.CreatedAt, &p.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func (r *BillingRepo) Get(ctx context.Context, venueID, id uuid.UUID) (*domain.SubscriptionPayment, error) {
	return scanSubPayment(r.q(ctx).QueryRow(ctx,
		`SELECT `+subPaymentCols+` FROM subscription_payments WHERE venue_id=$1 AND id=$2`, venueID, id))
}

func (r *BillingRepo) GetByIdempotencyKey(ctx context.Context, venueID uuid.UUID, key string) (*domain.SubscriptionPayment, error) {
	return scanSubPayment(r.q(ctx).QueryRow(ctx,
		`SELECT `+subPaymentCols+` FROM subscription_payments WHERE venue_id=$1 AND idempotency_key=$2`, venueID, key))
}

func (r *BillingRepo) List(ctx context.Context, venueID uuid.UUID) ([]domain.SubscriptionPayment, error) {
	rows, err := r.q(ctx).Query(ctx, `SELECT `+subPaymentCols+` FROM subscription_payments
		WHERE venue_id=$1 AND status IN ('succeeded','failed','processing')
		ORDER BY created_at DESC`, venueID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.SubscriptionPayment{}
	for rows.Next() {
		p, err := scanSubPayment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

func (r *BillingRepo) ExpirePending(ctx context.Context, venueID uuid.UUID) error {
	_, err := r.q(ctx).Exec(ctx, `UPDATE subscription_payments SET status='expired', updated_at=now()
		WHERE venue_id=$1 AND status='pending'`, venueID)
	return err
}

func (r *BillingRepo) Claim(ctx context.Context, venueID, id uuid.UUID, method domain.PaymentMethod, staleBefore time.Time) (bool, error) {
	ct, err := r.q(ctx).Exec(ctx, `
		UPDATE subscription_payments SET status='processing', method=$3, processing_at=now(), updated_at=now()
		WHERE venue_id=$1 AND id=$2
		  AND (status='pending' OR (status='processing' AND processing_at < $4))`,
		venueID, id, method, staleBefore)
	if isUnique(err) {
		return false, nil // another checkout of this venue is being charged
	}
	if err != nil {
		return false, err
	}
	return ct.RowsAffected() == 1, nil
}

func (r *BillingRepo) Finish(ctx context.Context, p *domain.SubscriptionPayment) (bool, error) {
	ct, err := r.q(ctx).Exec(ctx, `
		UPDATE subscription_payments SET status=$3, provider_ref=$4, error=$5, paid_at=$6, updated_at=now()
		WHERE venue_id=$1 AND id=$2 AND status='processing'`,
		p.VenueID, p.ID, p.Status, p.ProviderRef, p.Error, p.PaidAt)
	if err != nil {
		return false, err
	}
	return ct.RowsAffected() == 1, nil
}

func (r *BillingRepo) ClaimNotice(ctx context.Context, id uuid.UUID) (bool, error) {
	ct, err := r.q(ctx).Exec(ctx, `UPDATE subscription_payments SET notified_at=now()
		WHERE id=$1 AND status='succeeded' AND notified_at IS NULL`, id)
	if err != nil {
		return false, err
	}
	return ct.RowsAffected() == 1, nil
}

func (r *BillingRepo) Usage(ctx context.Context, venueID uuid.UUID) (repository.VenueUsage, error) {
	var u repository.VenueUsage
	err := r.q(ctx).QueryRow(ctx, `SELECT
		(SELECT count(*) FROM users WHERE venue_id=$1 AND deleted_at IS NULL AND status <> 'disabled'),
		(SELECT count(*) FROM stations WHERE venue_id=$1 AND deleted_at IS NULL)`, venueID).
		Scan(&u.Staff, &u.Stations)
	return u, err
}

func (r *BillingRepo) Contacts(ctx context.Context, venueID uuid.UUID) ([]repository.BillingContact, error) {
	rows, err := r.q(ctx).Query(ctx, `
		SELECT u.id, u.email, bool_or(ro.name = 'Owner')
		FROM users u
		JOIN user_roles ur ON ur.user_id = u.id
		JOIN roles ro ON ro.id = ur.role_id AND ro.is_system AND ro.name IN ('Owner','Manager')
		WHERE u.venue_id=$1 AND u.deleted_at IS NULL AND u.status='active'
		GROUP BY u.id, u.email`, venueID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []repository.BillingContact{}
	for rows.Next() {
		var c repository.BillingContact
		if err := rows.Scan(&c.UserID, &c.Email, &c.IsOwner); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (r *BillingRepo) DueVenues(ctx context.Context, now time.Time) ([]uuid.UUID, error) {
	rows, err := r.q(ctx).Query(ctx, `
		SELECT venue_id FROM subscriptions
		WHERE state='active' AND ((provider <> $2 AND current_period_end <= $1) OR pending_change_at <= $1)`,
		now, domain.ManualProvider)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []uuid.UUID{}
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
