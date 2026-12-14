package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// ProvisioningRepo is the Postgres implementation of
// repository.ProvisioningRepository.
type ProvisioningRepo struct{ *Store }

// NewProvisioningRepo constructs a ProvisioningRepo.
func NewProvisioningRepo(s *Store) *ProvisioningRepo { return &ProvisioningRepo{s} }

var _ repository.ProvisioningRepository = (*ProvisioningRepo)(nil)

func (r *ProvisioningRepo) Get(ctx context.Context, venueID uuid.UUID) (*domain.Provisioning, error) {
	var p domain.Provisioning
	err := r.q(ctx).QueryRow(ctx, `
		SELECT venue_id, status, notes, requested_at, activated_at, updated_at
		FROM venue_provisioning WHERE venue_id = $1`, venueID).
		Scan(&p.VenueID, &p.Status, &p.Notes, &p.RequestedAt, &p.ActivatedAt, &p.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return &p, nil
}

func (r *ProvisioningRepo) Upsert(ctx context.Context, p *domain.Provisioning) error {
	_, err := r.q(ctx).Exec(ctx, `
		INSERT INTO venue_provisioning (venue_id, status, notes, requested_at, activated_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,now())
		ON CONFLICT (venue_id) DO UPDATE SET
			status=EXCLUDED.status, notes=EXCLUDED.notes,
			requested_at=EXCLUDED.requested_at, activated_at=EXCLUDED.activated_at, updated_at=now()`,
		p.VenueID, p.Status, p.Notes, p.RequestedAt, p.ActivatedAt)
	return err
}

func (r *ProvisioningRepo) List(ctx context.Context) ([]domain.Provisioning, error) {
	rows, err := r.q(ctx).Query(ctx, `
		SELECT venue_id, status, notes, requested_at, activated_at, updated_at
		FROM venue_provisioning ORDER BY updated_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Provisioning{}
	for rows.Next() {
		var p domain.Provisioning
		if err := rows.Scan(&p.VenueID, &p.Status, &p.Notes, &p.RequestedAt, &p.ActivatedAt, &p.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
