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

// SubscriptionRepo is the Postgres implementation of
// repository.SubscriptionRepository.
type SubscriptionRepo struct{ *Store }

// NewSubscriptionRepo constructs a SubscriptionRepo.
func NewSubscriptionRepo(s *Store) *SubscriptionRepo { return &SubscriptionRepo{s} }

var _ repository.SubscriptionRepository = (*SubscriptionRepo)(nil)

const subColumns = `s.id, s.venue_id, s.package_id, p.key, s.state, s.billing_cycle,
	s.trial_ends_at, s.current_period_end, s.grace_until, s.canceled_at,
	s.provider, s.provider_ref, s.grants, s.revokes, s.created_at, s.updated_at,
	s.current_period_start, s.current_period_paid_cents,
	s.pending_package_id, coalesce(pp.key, ''), s.pending_billing_cycle, s.pending_change_at`

const subTables = `subscriptions s JOIN packages p ON p.id = s.package_id
	LEFT JOIN packages pp ON pp.id = s.pending_package_id`

func (r *SubscriptionRepo) Create(ctx context.Context, s *domain.Subscription) error {
	grants, _ := json.Marshal(features(s.Grants))
	revokes, _ := json.Marshal(features(s.Revokes))
	_, err := r.q(ctx).Exec(ctx, `
		INSERT INTO subscriptions (id, venue_id, package_id, state, billing_cycle,
			trial_ends_at, current_period_end, grace_until, canceled_at, provider, provider_ref,
			grants, revokes, created_at, updated_at, current_period_start, current_period_paid_cents)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)`,
		s.ID, s.VenueID, s.PackageID, s.State, s.BillingCycle,
		s.TrialEndsAt, s.CurrentPeriodEnd, s.GraceUntil, s.CanceledAt, s.Provider, s.ProviderRef,
		grants, revokes, s.CreatedAt, s.UpdatedAt, s.CurrentPeriodStart, s.CurrentPeriodPaidCents)
	if err != nil {
		if isUnique(err) {
			return domain.ErrConflict
		}
		return err
	}
	return nil
}

func (r *SubscriptionRepo) GetByVenue(ctx context.Context, venueID uuid.UUID) (*domain.Subscription, error) {
	row := r.q(ctx).QueryRow(ctx, `
		SELECT `+subColumns+`
		FROM `+subTables+`
		WHERE s.venue_id = $1`, venueID)
	return scanSubscription(row)
}

func (r *SubscriptionRepo) List(ctx context.Context) ([]domain.Subscription, error) {
	rows, err := r.q(ctx).Query(ctx, `
		SELECT `+subColumns+`
		FROM `+subTables+`
		ORDER BY s.created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Subscription{}
	for rows.Next() {
		s, err := scanSubscription(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *s)
	}
	return out, rows.Err()
}

func (r *SubscriptionRepo) Update(ctx context.Context, s *domain.Subscription) error {
	grants, _ := json.Marshal(features(s.Grants))
	revokes, _ := json.Marshal(features(s.Revokes))
	ct, err := r.q(ctx).Exec(ctx, `
		UPDATE subscriptions SET package_id=$2, state=$3, billing_cycle=$4,
			trial_ends_at=$5, current_period_end=$6, grace_until=$7, canceled_at=$8,
			provider=$9, provider_ref=$10, grants=$11, revokes=$12,
			current_period_start=$13, current_period_paid_cents=$14, pending_package_id=$15,
			pending_billing_cycle=$16, pending_change_at=$17, updated_at=now()
		WHERE id=$1`,
		s.ID, s.PackageID, s.State, s.BillingCycle, s.TrialEndsAt, s.CurrentPeriodEnd,
		s.GraceUntil, s.CanceledAt, s.Provider, s.ProviderRef, grants, revokes,
		s.CurrentPeriodStart, s.CurrentPeriodPaidCents, s.PendingPackageID,
		s.PendingBillingCycle, s.PendingChangeAt)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *SubscriptionRepo) CountByPackage(ctx context.Context, packageID uuid.UUID) (int, error) {
	var n int
	err := r.q(ctx).QueryRow(ctx, `SELECT count(*) FROM subscriptions WHERE package_id=$1 OR pending_package_id=$1`, packageID).Scan(&n)
	return n, err
}

func scanSubscription(row scanner) (*domain.Subscription, error) {
	var s domain.Subscription
	var grants, revokes []byte
	err := row.Scan(&s.ID, &s.VenueID, &s.PackageID, &s.PackageKey, &s.State, &s.BillingCycle,
		&s.TrialEndsAt, &s.CurrentPeriodEnd, &s.GraceUntil, &s.CanceledAt,
		&s.Provider, &s.ProviderRef, &grants, &revokes, &s.CreatedAt, &s.UpdatedAt,
		&s.CurrentPeriodStart, &s.CurrentPeriodPaidCents,
		&s.PendingPackageID, &s.PendingPackageKey, &s.PendingBillingCycle, &s.PendingChangeAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	s.Grants = unmarshalFeatures(grants)
	s.Revokes = unmarshalFeatures(revokes)
	return &s, nil
}

// features returns a non-nil slice so it marshals as [] not null.
func features(f []domain.Feature) []domain.Feature {
	if f == nil {
		return []domain.Feature{}
	}
	return f
}

func unmarshalFeatures(b []byte) []domain.Feature {
	out := []domain.Feature{}
	if len(b) > 0 {
		_ = json.Unmarshal(b, &out)
	}
	return out
}
