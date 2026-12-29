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

// PushDeviceRepo is the Postgres implementation of repository.PushDeviceRepository.
type PushDeviceRepo struct{ *Store }

// NewPushDeviceRepo constructs a PushDeviceRepo.
func NewPushDeviceRepo(s *Store) *PushDeviceRepo { return &PushDeviceRepo{s} }

var _ repository.PushDeviceRepository = (*PushDeviceRepo)(nil)

func (r *PushDeviceRepo) SaveStaff(ctx context.Context, d domain.StaffPushDevice) error {
	return r.WithTx(ctx, func(ctx context.Context) error {
		// The lock puts two registrations of one session in line.
		var id uuid.UUID
		err := r.q(ctx).QueryRow(ctx, `
			SELECT id FROM sessions
			WHERE id=$1 AND user_id=$2 AND venue_id=$3 AND revoked_at IS NULL AND expires_at > now()
			FOR UPDATE`, d.SessionID, d.UserID, d.VenueID).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrUnauthorized
		}
		if err != nil {
			return err
		}
		// The phone got a new token: the old one is gone.
		if _, err := r.q(ctx).Exec(ctx,
			`DELETE FROM staff_push_devices WHERE session_id=$1 AND token<>$2`, d.SessionID, d.Token); err != nil {
			return err
		}
		_, err = r.q(ctx).Exec(ctx, `
			INSERT INTO staff_push_devices (token, session_id, user_id, venue_id, platform)
			VALUES ($1,$2,$3,$4,$5)
			ON CONFLICT (token) DO UPDATE SET session_id=EXCLUDED.session_id, user_id=EXCLUDED.user_id,
				venue_id=EXCLUDED.venue_id, platform=EXCLUDED.platform, last_seen_at=now()`,
			d.Token, d.SessionID, d.UserID, d.VenueID, d.Platform)
		return err
	})
}

func (r *PushDeviceRepo) DeleteStaff(ctx context.Context, userID uuid.UUID, token string) error {
	_, err := r.q(ctx).Exec(ctx, `DELETE FROM staff_push_devices WHERE user_id=$1 AND token=$2`, userID, token)
	return err
}

// StaffTokens applies the rules that end access (see GatedSessionRepo.IsActive),
// except that a session waiting for a token with new permissions still counts:
// the person is signed in, their app was just not opened since.
func (r *PushDeviceRepo) StaffTokens(ctx context.Context, venueID, userID uuid.UUID) ([]string, error) {
	return r.tokens(ctx, `
		SELECT d.token
		FROM staff_push_devices d
		JOIN sessions s ON s.id = d.session_id AND s.user_id = d.user_id
		JOIN users u ON u.id = d.user_id
		JOIN venues v ON v.id = d.venue_id
		WHERE d.user_id=$1 AND d.venue_id=$2
		  AND s.revoked_at IS NULL AND s.expires_at > now()
		  AND u.deleted_at IS NULL AND u.status='active'
		  AND (u.admin_locked_until IS NULL OR u.admin_locked_until <= now())
		  AND v.deleted_at IS NULL AND v.status='active'`, userID, venueID)
}

func (r *PushDeviceRepo) SaveGuest(ctx context.Context, slug, orderToken string, d domain.PushDevice) error {
	return r.WithTx(ctx, func(ctx context.Context) error {
		// The lock keeps phones that register at once from passing the limit.
		var orderID uuid.UUID
		err := r.q(ctx).QueryRow(ctx, `
			SELECT o.id FROM orders o JOIN venues v ON v.id = o.venue_id
			WHERE v.slug=$1 AND v.deleted_at IS NULL AND v.status='active'
			  AND o.public_token=$2 AND o.source='guest' AND o.deleted_at IS NULL
			FOR UPDATE OF o`, slug, orderToken).Scan(&orderID)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrNotFound
		}
		if err != nil {
			return err
		}
		var others int
		if err := r.q(ctx).QueryRow(ctx,
			`SELECT count(*) FROM guest_push_devices WHERE order_id=$1 AND token<>$2`, orderID, d.Token).Scan(&others); err != nil {
			return err
		}
		if others >= domain.MaxGuestDevices {
			return domain.ErrConflict
		}
		_, err = r.q(ctx).Exec(ctx, `
			INSERT INTO guest_push_devices (token, order_id, platform) VALUES ($1,$2,$3)
			ON CONFLICT (token) DO UPDATE SET order_id=EXCLUDED.order_id, platform=EXCLUDED.platform, last_seen_at=now()`,
			d.Token, orderID, d.Platform)
		return err
	})
}

func (r *PushDeviceRepo) GuestTarget(ctx context.Context, orderID uuid.UUID) (repository.GuestTarget, error) {
	var t repository.GuestTarget
	err := r.q(ctx).QueryRow(ctx, `
		SELECT v.slug, o.public_token, array_agg(d.token)
		FROM guest_push_devices d
		JOIN orders o ON o.id = d.order_id
		JOIN venues v ON v.id = o.venue_id
		WHERE d.order_id=$1 AND o.source='guest' AND o.public_token IS NOT NULL AND o.deleted_at IS NULL
		GROUP BY v.slug, o.public_token`, orderID).Scan(&t.VenueSlug, &t.PublicToken, &t.Tokens)
	if errors.Is(err, pgx.ErrNoRows) {
		return repository.GuestTarget{}, nil
	}
	return t, err
}

func (r *PushDeviceRepo) ClaimOutNews(ctx context.Context, ticketIDs []uuid.UUID) ([]uuid.UUID, error) {
	rows, err := r.q(ctx).Query(ctx, `
		UPDATE tickets SET guest_told_out_at=now()
		WHERE id = ANY($1) AND guest_told_out_at IS NULL RETURNING id`, ticketIDs)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

func (r *PushDeviceRepo) DeleteDead(ctx context.Context, tokens []string, seenBefore time.Time) error {
	for _, table := range []string{"staff_push_devices", "guest_push_devices"} {
		if _, err := r.q(ctx).Exec(ctx,
			`DELETE FROM `+table+` WHERE token = ANY($1) AND last_seen_at < $2`, tokens, seenBefore); err != nil {
			return err
		}
	}
	return nil
}

func (r *PushDeviceRepo) tokens(ctx context.Context, q string, args ...any) ([]string, error) {
	rows, err := r.q(ctx).Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
