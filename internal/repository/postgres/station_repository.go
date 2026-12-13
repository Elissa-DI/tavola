package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// StationRepo is the Postgres implementation of repository.StationRepository.
type StationRepo struct{ *Store }

// NewStationRepo constructs a StationRepo.
func NewStationRepo(s *Store) *StationRepo { return &StationRepo{s} }

var _ repository.StationRepository = (*StationRepo)(nil)

const stationCols = `id, venue_id, name, kind, sort_order, active, created_at, updated_at, deleted_at`

func scanStation(s scanner) (*domain.Station, error) {
	var st domain.Station
	err := s.Scan(&st.ID, &st.VenueID, &st.Name, &st.Kind, &st.SortOrder, &st.Active,
		&st.CreatedAt, &st.UpdatedAt, &st.DeletedAt)
	if err != nil {
		return nil, err
	}
	return &st, nil
}

func (r *StationRepo) Create(ctx context.Context, s *domain.Station) error {
	_, err := r.q(ctx).Exec(ctx, `
		INSERT INTO stations (id, venue_id, name, kind, sort_order, active, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		s.ID, s.VenueID, s.Name, s.Kind, s.SortOrder, s.Active, s.CreatedAt, s.UpdatedAt)
	return err
}

func (r *StationRepo) GetByID(ctx context.Context, venueID, id uuid.UUID) (*domain.Station, error) {
	st, err := scanStation(r.q(ctx).QueryRow(ctx,
		`SELECT `+stationCols+` FROM stations WHERE venue_id=$1 AND id=$2 AND deleted_at IS NULL`, venueID, id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return st, nil
}

func (r *StationRepo) ListByVenue(ctx context.Context, venueID uuid.UUID) ([]domain.Station, error) {
	rows, err := r.q(ctx).Query(ctx,
		`SELECT `+stationCols+` FROM stations WHERE venue_id=$1 AND deleted_at IS NULL
		 ORDER BY sort_order, name`, venueID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Station{}
	for rows.Next() {
		st, err := scanStation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *st)
	}
	return out, rows.Err()
}

func (r *StationRepo) Update(ctx context.Context, s *domain.Station) error {
	ct, err := r.q(ctx).Exec(ctx, `
		UPDATE stations SET name=$3, kind=$4, sort_order=$5, active=$6, updated_at=now()
		WHERE venue_id=$1 AND id=$2 AND deleted_at IS NULL`,
		s.VenueID, s.ID, s.Name, s.Kind, s.SortOrder, s.Active)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *StationRepo) SoftDelete(ctx context.Context, venueID, id uuid.UUID) error {
	ct, err := r.q(ctx).Exec(ctx,
		`UPDATE stations SET deleted_at=now(), updated_at=now()
		 WHERE venue_id=$1 AND id=$2 AND deleted_at IS NULL`, venueID, id)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}
