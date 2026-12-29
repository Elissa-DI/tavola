package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// ShiftRepo is the Postgres implementation of repository.ShiftRepository.
type ShiftRepo struct{ *Store }

// NewShiftRepo constructs a ShiftRepo.
func NewShiftRepo(s *Store) *ShiftRepo { return &ShiftRepo{s} }

var _ repository.ShiftRepository = (*ShiftRepo)(nil)

func (r *ShiftRepo) Lock(ctx context.Context, venueID uuid.UUID) error {
	_, err := r.q(ctx).Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('shifts:' || $1::text, 0))`, venueID.String())
	return err
}

func (r *ShiftRepo) VenuesSwitchedOn(ctx context.Context) ([]uuid.UUID, error) {
	rows, err := r.q(ctx).Query(ctx, `
		SELECT id FROM venues
		WHERE deleted_at IS NULL AND status = $1
		  AND modules @> '{"shifts": true, "staff": true}'::jsonb`, domain.VenueActive)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

func (r *ShiftRepo) Timezone(ctx context.Context, venueID uuid.UUID) (string, error) {
	var name string
	err := r.q(ctx).QueryRow(ctx,
		`SELECT timezone FROM venues WHERE id=$1 AND deleted_at IS NULL`, venueID).Scan(&name)
	return name, notFound(err)
}

func (r *ShiftRepo) SetTimezone(ctx context.Context, venueID uuid.UUID, name string) error {
	return r.changeOne(ctx, `UPDATE venues SET timezone=$2, updated_at=now()
		WHERE id=$1 AND deleted_at IS NULL`, venueID, name)
}

// --- templates ---

func (r *ShiftRepo) ListTemplates(ctx context.Context, venueID uuid.UUID) ([]domain.ShiftTemplate, error) {
	rows, err := r.q(ctx).Query(ctx, `
		SELECT id, venue_id, name, start_minute, end_minute, color, days, break_minutes, min_staff,
			takes_orders, times_changed_at, created_at, updated_at, deleted_at
		FROM shift_templates WHERE venue_id=$1 ORDER BY start_minute, name`, venueID)
	if err != nil {
		return nil, err
	}
	return collect(rows, func(t *domain.ShiftTemplate) []any {
		return []any{&t.ID, &t.VenueID, &t.Name, &t.StartMinute, &t.EndMinute, &t.Color, &t.Days,
			&t.BreakMinutes, &t.MinStaff, &t.TakesOrders, &t.TimesChangedAt, &t.CreatedAt, &t.UpdatedAt, &t.DeletedAt}
	})
}

func (r *ShiftRepo) CreateTemplate(ctx context.Context, t *domain.ShiftTemplate) error {
	_, err := r.q(ctx).Exec(ctx, `
		INSERT INTO shift_templates (id, venue_id, name, start_minute, end_minute, color, days,
			break_minutes, min_staff, takes_orders, times_changed_at, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
		t.ID, t.VenueID, t.Name, t.StartMinute, t.EndMinute, t.Color, t.Days,
		t.BreakMinutes, t.MinStaff, t.TakesOrders, t.TimesChangedAt, t.CreatedAt, t.UpdatedAt)
	return conflict(err)
}

func (r *ShiftRepo) UpdateTemplate(ctx context.Context, t *domain.ShiftTemplate) error {
	return r.changeOne(ctx, `
		UPDATE shift_templates SET name=$3, start_minute=$4, end_minute=$5, color=$6, days=$7,
			break_minutes=$8, min_staff=$9, takes_orders=$10, times_changed_at=$11, updated_at=now()
		WHERE venue_id=$1 AND id=$2 AND deleted_at IS NULL`,
		t.VenueID, t.ID, t.Name, t.StartMinute, t.EndMinute, t.Color, t.Days,
		t.BreakMinutes, t.MinStaff, t.TakesOrders, t.TimesChangedAt)
}

func (r *ShiftRepo) DeleteTemplate(ctx context.Context, venueID, id uuid.UUID) error {
	return r.changeOne(ctx, `UPDATE shift_templates SET deleted_at=now(), updated_at=now()
		WHERE venue_id=$1 AND id=$2 AND deleted_at IS NULL`, venueID, id)
}

// --- assignments ---

func (r *ShiftRepo) ListAssignments(ctx context.Context, venueID uuid.UUID, from domain.Day) ([]domain.ShiftAssignment, error) {
	rows, err := r.q(ctx).Query(ctx, `
		SELECT id, venue_id, user_id, template_id, days, start_date::text, end_date::text,
			created_by, created_at, updated_at
		FROM shift_assignments
		WHERE venue_id=$1 AND deleted_at IS NULL AND (end_date IS NULL OR end_date >= $2::text::date)
		ORDER BY start_date, created_at`, venueID, string(from))
	if err != nil {
		return nil, err
	}
	return collect(rows, func(a *domain.ShiftAssignment) []any {
		return []any{&a.ID, &a.VenueID, &a.UserID, &a.TemplateID, &a.Days, &a.StartDate, &a.EndDate,
			&a.CreatedBy, &a.CreatedAt, &a.UpdatedAt}
	})
}

func (r *ShiftRepo) CreateAssignment(ctx context.Context, a *domain.ShiftAssignment) error {
	_, err := r.q(ctx).Exec(ctx, `
		INSERT INTO shift_assignments (id, venue_id, user_id, template_id, days, start_date, end_date,
			created_by, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6::text::date,$7::text::date,$8,$9,$10)`,
		a.ID, a.VenueID, a.UserID, a.TemplateID, a.Days, string(a.StartDate), (*string)(a.EndDate),
		a.CreatedBy, a.CreatedAt, a.UpdatedAt)
	return err
}

func (r *ShiftRepo) EndAssignment(ctx context.Context, venueID, id uuid.UUID, last domain.Day) error {
	return r.changeOne(ctx, `UPDATE shift_assignments SET end_date=$3::text::date, updated_at=now()
		WHERE venue_id=$1 AND id=$2 AND deleted_at IS NULL`, venueID, id, string(last))
}

func (r *ShiftRepo) DeleteAssignment(ctx context.Context, venueID, id uuid.UUID) error {
	return r.changeOne(ctx, `UPDATE shift_assignments SET deleted_at=now(), updated_at=now()
		WHERE venue_id=$1 AND id=$2 AND deleted_at IS NULL`, venueID, id)
}

// --- exceptions ---

func (r *ShiftRepo) ListExceptions(ctx context.Context, venueID uuid.UUID, from domain.Day) ([]domain.ShiftException, error) {
	rows, err := r.q(ctx).Query(ctx, `
		SELECT e.id, e.venue_id, e.assignment_id, e.date::text, e.kind, e.replacement_user_id, e.note,
			e.created_by, e.created_at
		FROM shift_exceptions e JOIN shift_assignments a ON a.id = e.assignment_id AND a.deleted_at IS NULL
		WHERE e.venue_id=$1 AND e.date >= $2::text::date ORDER BY e.date`, venueID, string(from))
	if err != nil {
		return nil, err
	}
	return collect(rows, func(e *domain.ShiftException) []any {
		return []any{&e.ID, &e.VenueID, &e.AssignmentID, &e.Date, &e.Kind, &e.ReplacementUserID, &e.Note,
			&e.CreatedBy, &e.CreatedAt}
	})
}

func (r *ShiftRepo) PutException(ctx context.Context, e *domain.ShiftException) error {
	_, err := r.q(ctx).Exec(ctx, `
		INSERT INTO shift_exceptions (id, venue_id, assignment_id, date, kind, replacement_user_id, note, created_by, created_at)
		VALUES ($1,$2,$3,$4::text::date,$5,$6,$7,$8,$9)
		ON CONFLICT (assignment_id, date) DO UPDATE SET id=EXCLUDED.id, kind=EXCLUDED.kind,
			replacement_user_id=EXCLUDED.replacement_user_id, note=EXCLUDED.note,
			created_by=EXCLUDED.created_by, created_at=EXCLUDED.created_at`,
		e.ID, e.VenueID, e.AssignmentID, string(e.Date), e.Kind, e.ReplacementUserID, e.Note, e.CreatedBy, e.CreatedAt)
	return err
}

func (r *ShiftRepo) DeleteException(ctx context.Context, venueID, assignmentID uuid.UUID, date domain.Day) error {
	return r.changeOne(ctx, `DELETE FROM shift_exceptions
		WHERE venue_id=$1 AND assignment_id=$2 AND date=$3::text::date`, venueID, assignmentID, string(date))
}

// --- people and attendance ---

func (r *ShiftRepo) ListPeople(ctx context.Context, venueID uuid.UUID) ([]domain.ShiftPerson, error) {
	rows, err := r.q(ctx).Query(ctx, `
		SELECT u.id, u.first_name, u.last_name, u.email, u.status,
			ARRAY(SELECT ro.name FROM user_roles ur JOIN roles ro ON ro.id = ur.role_id
				WHERE ur.user_id = u.id ORDER BY ro.name),
			EXISTS (SELECT 1 FROM user_roles ur JOIN role_permissions rp ON rp.role_id = ur.role_id
				WHERE ur.user_id = u.id AND rp.permission_code = $2),
			COALESCE(w.available, false), w.updated_at
		FROM users u
		LEFT JOIN waiter_availability w ON w.user_id = u.id AND w.venue_id = u.venue_id
		WHERE u.venue_id=$1 AND u.deleted_at IS NULL
		ORDER BY lower(u.first_name), lower(u.last_name), u.email`, venueID, domain.PermOrdersCreate)
	if err != nil {
		return nil, err
	}
	return collect(rows, func(p *domain.ShiftPerson) []any {
		return []any{&p.ID, &p.FirstName, &p.LastName, &p.Email, &p.Status, &p.Roles, &p.TakesOrders,
			&p.Available, &p.AvailableAt}
	})
}

const attendanceCols = `t.id, t.venue_id, t.user_id,
	COALESCE(NULLIF(trim(u.first_name || ' ' || u.last_name), ''), u.email),
	t.assignment_id, t.template_id, t.shift_name, t.date::text, t.scheduled_start, t.scheduled_end,
	t.break_minutes, t.clocked_in_at, t.clocked_out_at, t.close_reason`

func attendanceFields(a *domain.ShiftAttendance) []any {
	return []any{&a.ID, &a.VenueID, &a.UserID, &a.UserName, &a.AssignmentID, &a.TemplateID, &a.ShiftName,
		&a.Date, &a.ScheduledStart, &a.ScheduledEnd, &a.BreakMinutes, &a.ClockedInAt, &a.ClockedOutAt, &a.CloseReason}
}

func (r *ShiftRepo) AttendanceToSync(ctx context.Context, venueID uuid.UUID, since domain.Day) ([]domain.ShiftAttendance, error) {
	rows, err := r.q(ctx).Query(ctx, `SELECT `+attendanceCols+`
		FROM shift_attendance t JOIN users u ON u.id = t.user_id
		WHERE t.venue_id=$1 AND (t.clocked_out_at IS NULL OR t.date >= $2::text::date)`, venueID, string(since))
	if err != nil {
		return nil, err
	}
	return collect(rows, attendanceFields)
}

func (r *ShiftRepo) ListAttendance(ctx context.Context, venueID uuid.UUID, from, to domain.Day, userID *uuid.UUID) ([]domain.ShiftAttendance, error) {
	rows, err := r.q(ctx).Query(ctx, `SELECT `+attendanceCols+`
		FROM shift_attendance t JOIN users u ON u.id = t.user_id
		WHERE t.venue_id=$1 AND t.date BETWEEN $2::text::date AND $3::text::date
		  AND ($4::uuid IS NULL OR t.user_id = $4)
		ORDER BY t.scheduled_start DESC, 4`, venueID, string(from), string(to), userID)
	if err != nil {
		return nil, err
	}
	return collect(rows, attendanceFields)
}

func (r *ShiftRepo) CreateAttendance(ctx context.Context, a *domain.ShiftAttendance) error {
	_, err := r.q(ctx).Exec(ctx, `
		INSERT INTO shift_attendance (id, venue_id, user_id, assignment_id, template_id, shift_name, date,
			scheduled_start, scheduled_end, break_minutes, clocked_in_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7::text::date,$8,$9,$10,$11)
		ON CONFLICT (assignment_id, date, user_id) DO NOTHING`,
		a.ID, a.VenueID, a.UserID, a.AssignmentID, a.TemplateID, a.ShiftName, string(a.Date),
		a.ScheduledStart, a.ScheduledEnd, a.BreakMinutes, a.ClockedInAt)
	return err
}

func (r *ShiftRepo) UpdateAttendance(ctx context.Context, a *domain.ShiftAttendance) error {
	return r.changeOne(ctx, `
		UPDATE shift_attendance SET shift_name=$3, scheduled_start=$4, scheduled_end=$5, break_minutes=$6,
			clocked_out_at=$7, close_reason=$8
		WHERE venue_id=$1 AND id=$2`,
		a.VenueID, a.ID, a.ShiftName, a.ScheduledStart, a.ScheduledEnd, a.BreakMinutes, a.ClockedOutAt, a.CloseReason)
}

// --- helpers ---

// changeOne runs a statement that must touch a row, else ErrNotFound.
func (r *ShiftRepo) changeOne(ctx context.Context, sql string, args ...any) error {
	ct, err := r.q(ctx).Exec(ctx, sql, args...)
	if err != nil {
		return conflict(err)
	}
	if ct.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func conflict(err error) error {
	if isUnique(err) {
		return domain.ErrConflict
	}
	return err
}

func notFound(err error) error {
	if err == pgx.ErrNoRows {
		return domain.ErrNotFound
	}
	return err
}

// collect scans every row into a T whose destinations fields returns.
func collect[T any](rows pgx.Rows, fields func(*T) []any) ([]T, error) {
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		var v T
		if err := rows.Scan(fields(&v)...); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
