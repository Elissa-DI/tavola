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

// AuditRepo is the Postgres implementation of repository.AuditStore.
type AuditRepo struct{ *Store }

// NewAuditRepo constructs an AuditRepo.
func NewAuditRepo(s *Store) *AuditRepo { return &AuditRepo{s} }

var _ repository.AuditStore = (*AuditRepo)(nil)

// Insert stores one entry, looking up what the request did not carry: the
// actor's email, and the venue behind a slug or a user.
func (r *AuditRepo) Insert(ctx context.Context, a *domain.AuditLog) error {
	meta, err := json.Marshal(a.Metadata)
	if err != nil || a.Metadata == nil {
		meta = []byte(`{}`)
	}
	_, err = r.q(ctx).Exec(ctx, `
		INSERT INTO audit_logs (id, venue_id, actor_type, actor_user_id, actor_admin_id, actor_email,
			action, method, path, target_type, target_id, status, request_id, ip, user_agent, metadata, created_at)
		VALUES ($1,
			COALESCE($2, (SELECT id FROM venues WHERE slug = NULLIF($18, ''))),
			$3, $4, $5,
			COALESCE(NULLIF($6, ''), (SELECT email FROM users WHERE id = $4),
				(SELECT email FROM platform_admins WHERE id = $5), ''),
			$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)`,
		a.ID, a.VenueID, a.ActorType, a.ActorUserID, a.ActorAdminID, a.ActorEmail,
		a.Action, a.Method, a.Path, a.TargetType, a.TargetID, a.Status, a.RequestID, a.IP, a.UserAgent,
		meta, a.CreatedAt, a.VenueSlug)
	return err
}

const auditSelect = `SELECT a.id, a.venue_id, COALESCE(v.name, ''), a.actor_type, a.actor_user_id,
	a.actor_admin_id, a.actor_email, a.action, a.method, a.path, a.target_type, a.target_id, a.status,
	a.request_id, a.ip, a.user_agent, a.created_at`

const auditFrom = ` FROM audit_logs a LEFT JOIN venues v ON v.id = a.venue_id`

var auditSorts = map[string]string{
	"time":   "a.created_at",
	"actor":  "lower(a.actor_email)",
	"action": "a.action",
	"venue":  "lower(COALESCE(v.name, ''))",
	"status": "a.status",
}

func auditWhere(f domain.AuditFilter) *where {
	w := &where{}
	if f.VenueScope != nil {
		w.add(`a.venue_id = ?`, *f.VenueScope)
	}
	if f.Query != "" {
		p := like(f.Query)
		if f.VenueScope != nil {
			// The venue never sees who at Tavola acted, so it cannot search for it.
			w.add(`((a.actor_type <> 'platform' AND a.actor_email ILIKE ?) OR a.action ILIKE ? OR a.target_id ILIKE ?)`, p, p, p)
		} else {
			w.add(`(a.actor_email ILIKE ? OR a.action ILIKE ? OR a.target_id ILIKE ? OR v.name ILIKE ? OR a.ip ILIKE ?)`, p, p, p, p, p)
		}
	}
	if len(f.VenueIDs) > 0 {
		w.add(`a.venue_id = ANY(?)`, f.VenueIDs)
	}
	if f.PersonID != nil {
		w.add(`(a.actor_user_id = ? OR a.actor_admin_id = ? OR a.target_id = ?)`, *f.PersonID, *f.PersonID, f.PersonID.String())
	}
	if len(f.ActorTypes) > 0 {
		w.add(`a.actor_type = ANY(?)`, f.ActorTypes)
	}
	if len(f.Actions) > 0 {
		w.add(`a.action = ANY(?)`, f.Actions)
	}
	if len(f.Outcomes) == 1 {
		if f.Outcomes[0] == "failed" {
			w.add(`a.status >= 400`)
		} else {
			w.add(`a.status < 400`)
		}
	}
	if f.From != nil {
		w.add(`a.created_at >= ?`, *f.From)
	}
	if f.To != nil {
		w.add(`a.created_at <= ?`, *f.To)
	}
	if f.TimeFrom != "" || f.TimeTo != "" {
		from, to := f.TimeFrom, f.TimeTo
		if from == "" {
			from = "00:00"
		}
		if to == "" {
			to = "23:59"
		}
		const at = `date_trunc('minute', a.created_at AT TIME ZONE ?)::time`
		op := "AND"
		if from > to { // past midnight
			op = "OR"
		}
		w.add(`(`+at+` >= ?::text::time `+op+` `+at+` <= ?::text::time)`, f.TimeZone, from, f.TimeZone, to)
	}
	return w
}

func auditOrder(f domain.AuditFilter) string {
	order, ok := auditSorts[f.Sort]
	if !ok {
		return " ORDER BY a.created_at DESC, a.id"
	}
	if f.Desc {
		order += " DESC"
	}
	return " ORDER BY " + order + ", a.created_at DESC, a.id"
}

func (r *AuditRepo) List(ctx context.Context, f domain.AuditFilter) ([]domain.AuditLog, int, error) {
	w := auditWhere(f)
	var total int
	if err := r.q(ctx).QueryRow(ctx, `SELECT count(*)`+auditFrom+w.sql(), w.args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	out := []domain.AuditLog{}
	err := r.Each(ctx, f, func(a domain.AuditLog) error {
		out = append(out, a)
		return nil
	})
	return out, total, err
}

func (r *AuditRepo) Each(ctx context.Context, f domain.AuditFilter, fn func(domain.AuditLog) error) error {
	w := auditWhere(f)
	cond := w.sql()
	rows, err := r.q(ctx).Query(ctx, auditSelect+auditFrom+cond+auditOrder(f)+
		" LIMIT "+w.arg(f.Limit)+" OFFSET "+w.arg(f.Offset), w.args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var a domain.AuditLog
		if err := rows.Scan(&a.ID, &a.VenueID, &a.VenueName, &a.ActorType, &a.ActorUserID, &a.ActorAdminID,
			&a.ActorEmail, &a.Action, &a.Method, &a.Path, &a.TargetType, &a.TargetID, &a.Status,
			&a.RequestID, &a.IP, &a.UserAgent, &a.CreatedAt); err != nil {
			return err
		}
		if err := fn(a); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (r *AuditRepo) Stats(ctx context.Context, f domain.AuditFilter) (domain.AuditStats, error) {
	w := auditWhere(f)
	cond := w.sql()
	var s domain.AuditStats
	err := r.q(ctx).QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE a.status >= 400),
		count(*) FILTER (WHERE a.status >= 400 AND a.action = ANY(`+w.arg(domain.SignInActions)+`)),
		count(DISTINCT COALESCE(a.actor_user_id, a.actor_admin_id))`+auditFrom+cond, w.args...).
		Scan(&s.Total, &s.Failed, &s.FailedSignIns, &s.Actors)
	return s, err
}

func (r *AuditRepo) Actions(ctx context.Context, venueID *uuid.UUID) ([]string, error) {
	rows, err := r.q(ctx).Query(ctx, `SELECT DISTINCT action FROM audit_logs
		WHERE $1::uuid IS NULL OR venue_id = $1 ORDER BY action`, venueID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func (r *AuditRepo) NameLegacy(ctx context.Context, name func(method, route string) (string, string)) error {
	rows, err := r.q(ctx).Query(ctx, `SELECT DISTINCT action, path FROM audit_logs
		WHERE action IN ('POST', 'PUT', 'PATCH', 'DELETE')`)
	if err != nil {
		return err
	}
	type route struct{ Method, Path string }
	routes, err := pgx.CollectRows(rows, pgx.RowToStructByPos[route])
	if err != nil {
		return err
	}
	for _, rt := range routes {
		action, target := name(rt.Method, rt.Path)
		if _, err := r.q(ctx).Exec(ctx, `UPDATE audit_logs SET action=$3, target_type=$4, method=$1
			WHERE action=$1 AND path=$2`, rt.Method, rt.Path, action, target); err != nil {
			return err
		}
	}
	return nil
}

func (r *AuditRepo) FindUser(ctx context.Context, venueSlug, email string) (*uuid.UUID, error) {
	return r.findID(ctx, `SELECT u.id FROM users u JOIN venues v ON v.id = u.venue_id
		WHERE v.slug=$1 AND lower(u.email)=lower($2) AND u.deleted_at IS NULL`, venueSlug, email)
}

func (r *AuditRepo) FindAdmin(ctx context.Context, email string) (*uuid.UUID, error) {
	return r.findID(ctx, `SELECT id FROM platform_admins WHERE lower(email)=lower($1) AND deleted_at IS NULL`, email)
}

func (r *AuditRepo) findID(ctx context.Context, sql string, args ...any) (*uuid.UUID, error) {
	var id uuid.UUID
	err := r.q(ctx).QueryRow(ctx, sql, args...).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &id, nil
}
