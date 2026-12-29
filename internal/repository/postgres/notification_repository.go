package postgres

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// NotificationRepo is the Postgres implementation of repository.NotificationRepository.
type NotificationRepo struct{ *Store }

// NewNotificationRepo constructs a NotificationRepo.
func NewNotificationRepo(s *Store) *NotificationRepo { return &NotificationRepo{s} }

var _ repository.NotificationRepository = (*NotificationRepo)(nil)

func (r *NotificationRepo) Insert(ctx context.Context, n *domain.Notification) error {
	meta, err := json.Marshal(n.Metadata)
	if err != nil {
		meta = []byte(`{}`)
	}
	_, err = r.q(ctx).Exec(ctx, `
		INSERT INTO notifications (id, venue_id, user_id, channel, recipient, template, subject, body, status, error, metadata, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
		n.ID, n.VenueID, n.UserID, n.Channel, n.Recipient, n.Template, n.Subject, n.Body, n.Status, n.Error, meta, n.CreatedAt)
	return err
}

func (r *NotificationRepo) MarkSent(ctx context.Context, id uuid.UUID) error {
	_, err := r.q(ctx).Exec(ctx, `UPDATE notifications SET status='sent', sent_at=now() WHERE id=$1`, id)
	return err
}

func (r *NotificationRepo) MarkFailed(ctx context.Context, id uuid.UUID, errMsg string) error {
	_, err := r.q(ctx).Exec(ctx, `UPDATE notifications SET status='failed', error=$2 WHERE id=$1`, id, errMsg)
	return err
}

func (r *NotificationRepo) InsertInApp(ctx context.Context, n *domain.InAppNotification) error {
	_, err := r.q(ctx).Exec(ctx, `
		INSERT INTO in_app_notifications (id, notification_id, venue_id, user_id, title, body, web_link, mobile_link, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		n.ID, n.NotificationID, n.VenueID, n.UserID, n.Title, n.Body, n.WebLink, n.MobileLink, n.CreatedAt)
	return err
}

func (r *NotificationRepo) ListInApp(ctx context.Context, venueID, userID uuid.UUID, limit int) ([]domain.InAppNotification, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := r.q(ctx).Query(ctx, `
		SELECT i.id, i.notification_id, i.venue_id, i.user_id, COALESCE(n.template, ''),
		       i.title, i.body, i.web_link, i.mobile_link, i.read_at, i.created_at, n.metadata
		FROM in_app_notifications i
		LEFT JOIN notifications n ON n.id = i.notification_id
		WHERE i.venue_id=$1 AND i.user_id=$2
		ORDER BY i.created_at DESC LIMIT $3`, venueID, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.InAppNotification{}
	for rows.Next() {
		var n domain.InAppNotification
		var meta []byte
		if err := rows.Scan(&n.ID, &n.NotificationID, &n.VenueID, &n.UserID, &n.Kind,
			&n.Title, &n.Body, &n.WebLink, &n.MobileLink, &n.ReadAt, &n.CreatedAt, &meta); err != nil {
			return nil, err
		}
		if len(meta) > 0 {
			if err := json.Unmarshal(meta, &n.Metadata); err != nil {
				return nil, err
			}
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (r *NotificationRepo) MarkInAppReadMany(ctx context.Context, venueID, userID uuid.UUID, ids []uuid.UUID) (int, error) {
	ct, err := r.q(ctx).Exec(ctx, `
		UPDATE in_app_notifications SET read_at=now()
		WHERE id = ANY($1) AND venue_id=$2 AND user_id=$3 AND read_at IS NULL`, ids, venueID, userID)
	return int(ct.RowsAffected()), err
}

func (r *NotificationRepo) MarkInAppRead(ctx context.Context, venueID, userID, id uuid.UUID) error {
	ct, err := r.q(ctx).Exec(ctx, `
		UPDATE in_app_notifications SET read_at=now()
		WHERE id=$1 AND venue_id=$2 AND user_id=$3 AND read_at IS NULL`, id, venueID, userID)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}
