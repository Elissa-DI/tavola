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

// GuestRepo is the Postgres implementation of repository.GuestRepository.
type GuestRepo struct{ *Store }

// NewGuestRepo constructs a GuestRepo.
func NewGuestRepo(s *Store) *GuestRepo { return &GuestRepo{s} }

var _ repository.GuestRepository = (*GuestRepo)(nil)

const guestCols = `id, venue_id, name, email, phone, birthday, email_opt_in, sms_opt_in,
	visit_count, total_spent_cents, points_balance, tier, stage, first_visit_at, last_visit_at,
	welcome_sent_at, winback_sent_at, last_birthday_year, created_at, updated_at, deleted_at`

func scanGuest(s scanner) (*domain.Guest, error) {
	var g domain.Guest
	err := s.Scan(&g.ID, &g.VenueID, &g.Name, &g.Email, &g.Phone, &g.Birthday, &g.EmailOptIn, &g.SMSOptIn,
		&g.VisitCount, &g.TotalSpentCents, &g.PointsBalance, &g.Tier, &g.Stage, &g.FirstVisitAt, &g.LastVisitAt,
		&g.WelcomeSentAt, &g.WinbackSentAt, &g.LastBirthdayYear, &g.CreatedAt, &g.UpdatedAt, &g.DeletedAt)
	if err != nil {
		return nil, err
	}
	return &g, nil
}

func (r *GuestRepo) Create(ctx context.Context, g *domain.Guest) error {
	_, err := r.q(ctx).Exec(ctx, `
		INSERT INTO guests (id, venue_id, name, email, phone, birthday, email_opt_in, sms_opt_in,
			stage, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		g.ID, g.VenueID, g.Name, g.Email, g.Phone, g.Birthday, g.EmailOptIn, g.SMSOptIn,
		g.Stage, g.CreatedAt, g.UpdatedAt)
	if err != nil && isUnique(err) {
		return domain.ErrConflict
	}
	return err
}

func (r *GuestRepo) GetByID(ctx context.Context, venueID, id uuid.UUID) (*domain.Guest, error) {
	return r.one(ctx, `WHERE venue_id=$1 AND id=$2 AND deleted_at IS NULL`, venueID, id)
}

func (r *GuestRepo) GetByEmail(ctx context.Context, venueID uuid.UUID, email string) (*domain.Guest, error) {
	return r.one(ctx, `WHERE venue_id=$1 AND lower(email)=lower($2) AND email<>'' AND deleted_at IS NULL`, venueID, email)
}

func (r *GuestRepo) GetByPhone(ctx context.Context, venueID uuid.UUID, phone string) (*domain.Guest, error) {
	return r.one(ctx, `WHERE venue_id=$1 AND phone=$2 AND phone<>'' AND deleted_at IS NULL`, venueID, phone)
}

func (r *GuestRepo) one(ctx context.Context, where string, args ...any) (*domain.Guest, error) {
	g, err := scanGuest(r.q(ctx).QueryRow(ctx, `SELECT `+guestCols+` FROM guests `+where, args...))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return g, nil
}

func (r *GuestRepo) List(ctx context.Context, venueID uuid.UUID, f repository.GuestFilter) ([]domain.Guest, error) {
	return r.many(ctx, `
		WHERE venue_id=$1 AND deleted_at IS NULL AND ($2 = '' OR stage = $2)
		ORDER BY last_visit_at DESC NULLS LAST, created_at DESC`, venueID, string(f.Stage))
}

func (r *GuestRepo) ListInactive(ctx context.Context, venueID uuid.UUID, before time.Time) ([]domain.Guest, error) {
	return r.many(ctx, `
		WHERE venue_id=$1 AND deleted_at IS NULL AND visit_count > 0
		  AND last_visit_at IS NOT NULL AND last_visit_at < $2
		  AND (email_opt_in OR sms_opt_in)
		ORDER BY last_visit_at`, venueID, before)
}

func (r *GuestRepo) ListWithBirthday(ctx context.Context, month, day int) ([]domain.Guest, error) {
	return r.many(ctx, `
		WHERE deleted_at IS NULL AND birthday IS NOT NULL
		  AND EXTRACT(MONTH FROM birthday) = $1 AND EXTRACT(DAY FROM birthday) = $2
		  AND (email_opt_in OR sms_opt_in)`, month, day)
}

func (r *GuestRepo) ListForStageRefresh(ctx context.Context) ([]domain.Guest, error) {
	return r.many(ctx, `WHERE deleted_at IS NULL AND visit_count > 0`)
}

func (r *GuestRepo) many(ctx context.Context, where string, args ...any) ([]domain.Guest, error) {
	rows, err := r.q(ctx).Query(ctx, `SELECT `+guestCols+` FROM guests `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Guest{}
	for rows.Next() {
		g, err := scanGuest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *g)
	}
	return out, rows.Err()
}

func (r *GuestRepo) Update(ctx context.Context, g *domain.Guest) error {
	ct, err := r.q(ctx).Exec(ctx, `
		UPDATE guests SET name=$3, email=$4, phone=$5, birthday=$6, email_opt_in=$7, sms_opt_in=$8,
			visit_count=$9, total_spent_cents=$10, points_balance=$11, tier=$12, stage=$13,
			first_visit_at=$14, last_visit_at=$15, welcome_sent_at=$16, winback_sent_at=$17,
			last_birthday_year=$18, updated_at=now()
		WHERE venue_id=$1 AND id=$2 AND deleted_at IS NULL`,
		g.VenueID, g.ID, g.Name, g.Email, g.Phone, g.Birthday, g.EmailOptIn, g.SMSOptIn,
		g.VisitCount, g.TotalSpentCents, g.PointsBalance, g.Tier, g.Stage, g.FirstVisitAt,
		g.LastVisitAt, g.WelcomeSentAt, g.WinbackSentAt, g.LastBirthdayYear)
	if err != nil {
		if isUnique(err) {
			return domain.ErrConflict
		}
		return err
	}
	if ct.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *GuestRepo) SoftDelete(ctx context.Context, venueID, id uuid.UUID) error {
	ct, err := r.q(ctx).Exec(ctx,
		`UPDATE guests SET deleted_at=now(), updated_at=now() WHERE venue_id=$1 AND id=$2 AND deleted_at IS NULL`,
		venueID, id)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}
