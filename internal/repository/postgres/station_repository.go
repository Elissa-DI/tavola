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

func (r *StationRepo) SetStaff(ctx context.Context, venueID, stationID uuid.UUID, userIDs []uuid.UUID) error {
	return r.WithTx(ctx, func(ctx context.Context) error {
		if _, err := r.q(ctx).Exec(ctx,
			`DELETE FROM station_staff WHERE venue_id=$1 AND station_id=$2`, venueID, stationID); err != nil {
			return err
		}
		_, err := r.q(ctx).Exec(ctx, `
			INSERT INTO station_staff (station_id, user_id, venue_id)
			SELECT $2, unnest($3::uuid[]), $1 ON CONFLICT DO NOTHING`, venueID, stationID, userIDs)
		return err
	})
}

var staffCols = `u.id, ` + staffName("u") + `,
	ARRAY(SELECT r.name FROM user_roles ur JOIN roles r ON r.id = ur.role_id WHERE ur.user_id = u.id ORDER BY r.name)`

func (r *StationRepo) ListStaff(ctx context.Context, venueID uuid.UUID) (map[uuid.UUID][]domain.StationStaff, error) {
	rows, err := r.q(ctx).Query(ctx, `
		SELECT ss.station_id, `+staffCols+`
		FROM station_staff ss JOIN users u ON u.id = ss.user_id AND u.deleted_at IS NULL AND u.status = 'active'
		WHERE ss.venue_id=$1 ORDER BY 3, 2`, venueID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID][]domain.StationStaff{}
	for rows.Next() {
		var station uuid.UUID
		var p domain.StationStaff
		if err := rows.Scan(&station, &p.ID, &p.Name, &p.Roles); err != nil {
			return nil, err
		}
		out[station] = append(out[station], p)
	}
	return out, rows.Err()
}

func (r *StationRepo) ListEligibleStaff(ctx context.Context, venueID uuid.UUID) ([]domain.StationStaff, error) {
	rows, err := r.q(ctx).Query(ctx, `
		SELECT `+staffCols+` FROM users u
		WHERE u.venue_id=$1 AND u.deleted_at IS NULL AND u.status='active'
		  AND EXISTS (SELECT 1 FROM user_roles ur JOIN role_permissions rp ON rp.role_id=ur.role_id
		              WHERE ur.user_id=u.id AND rp.permission_code=$2)
		  AND EXISTS (SELECT 1 FROM user_roles ur JOIN role_permissions rp ON rp.role_id=ur.role_id
		              WHERE ur.user_id=u.id AND rp.permission_code=$3)
		ORDER BY 2`, venueID, domain.PermOrdersUpdate, domain.PermStationsView)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.StationStaff{}
	for rows.Next() {
		var p domain.StationStaff
		if err := rows.Scan(&p.ID, &p.Name, &p.Roles); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// stationWorkers pairs every active station (s) with the active users (u) who
// work it: its assigned staff or, when it has none, everyone holding the
// default role for its kind.
const stationWorkers = `
	FROM stations s
	JOIN users u ON u.venue_id = s.venue_id AND u.deleted_at IS NULL AND u.status = 'active'
	WHERE s.venue_id = $1 AND s.active AND s.deleted_at IS NULL
	  AND CASE WHEN EXISTS (
	        SELECT 1 FROM station_staff ss
	        JOIN users su ON su.id = ss.user_id AND su.deleted_at IS NULL AND su.status = 'active'
	        WHERE ss.station_id = s.id)
	      THEN EXISTS (SELECT 1 FROM station_staff ss WHERE ss.station_id = s.id AND ss.user_id = u.id)
	      ELSE EXISTS (
	        SELECT 1 FROM user_roles ur JOIN roles r ON r.id = ur.role_id
	        WHERE ur.user_id = u.id
	          AND r.name = CASE s.kind WHEN 'kitchen' THEN 'Kitchen' WHEN 'bar' THEN 'Bar' END)
	      END`

func (r *StationRepo) ListForWorker(ctx context.Context, venueID, userID uuid.UUID) ([]domain.Station, error) {
	rows, err := r.q(ctx).Query(ctx, `
		SELECT s.id, s.venue_id, s.name, s.kind, s.sort_order, s.active, s.created_at, s.updated_at, s.deleted_at`+
		stationWorkers+` AND u.id=$2 ORDER BY s.sort_order, s.name`, venueID, userID)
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

func (r *StationRepo) WorkersFor(ctx context.Context, venueID, stationID uuid.UUID) ([]uuid.UUID, error) {
	return r.userIDs(ctx, `SELECT u.id`+stationWorkers+` AND s.id=$2`, venueID, stationID)
}

func (r *StationRepo) Managers(ctx context.Context, venueID uuid.UUID) ([]uuid.UUID, error) {
	return r.userIDs(ctx, `
		SELECT u.id FROM users u
		WHERE u.venue_id=$1 AND u.deleted_at IS NULL AND u.status='active'
		  AND EXISTS (SELECT 1 FROM user_roles ur JOIN role_permissions rp ON rp.role_id=ur.role_id
		              WHERE ur.user_id=u.id AND rp.permission_code=$2)`, venueID, domain.PermStationsManage)
}

func (r *StationRepo) PaymentTakers(ctx context.Context, venueID uuid.UUID) (map[uuid.UUID]bool, error) {
	rows, err := r.q(ctx).Query(ctx, `
		SELECT u.id, bool_or(rp.permission_code=$3) FROM users u
		JOIN user_roles ur ON ur.user_id=u.id
		JOIN role_permissions rp ON rp.role_id=ur.role_id
		WHERE u.venue_id=$1 AND u.deleted_at IS NULL AND u.status='active'
		GROUP BY u.id HAVING bool_or(rp.permission_code=$2)`,
		venueID, domain.PermInvoicesManage, domain.PermStationsManage)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]bool{}
	for rows.Next() {
		var id uuid.UUID
		var manages bool
		if err := rows.Scan(&id, &manages); err != nil {
			return nil, err
		}
		out[id] = manages
	}
	return out, rows.Err()
}

func (r *StationRepo) userIDs(ctx context.Context, q string, args ...any) ([]uuid.UUID, error) {
	rows, err := r.q(ctx).Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

func (r *StationRepo) HasLiveTickets(ctx context.Context, venueID, stationID uuid.UUID) (bool, error) {
	var live bool
	err := r.q(ctx).QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM tickets WHERE venue_id=$1 AND station_id=$2 AND status IN ('queued','preparing'))`,
		venueID, stationID).Scan(&live)
	return live, err
}
