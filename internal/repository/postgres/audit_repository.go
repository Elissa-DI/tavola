package postgres

import (
	"context"
	"encoding/json"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// AuditRepo is the Postgres implementation of repository.AuditRepository.
type AuditRepo struct{ *Store }

// NewAuditRepo constructs an AuditRepo.
func NewAuditRepo(s *Store) *AuditRepo { return &AuditRepo{s} }

var _ repository.AuditRepository = (*AuditRepo)(nil)

func (r *AuditRepo) Insert(ctx context.Context, a *domain.AuditLog) error {
	meta, err := json.Marshal(a.Metadata)
	if err != nil {
		meta = []byte(`{}`)
	}
	_, err = r.q(ctx).Exec(ctx, `
		INSERT INTO audit_logs (id, venue_id, actor_user_id, action, path, status, request_id, ip, metadata, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		a.ID, a.VenueID, a.ActorUserID, a.Action, a.Path, a.Status, a.RequestID, a.IP, meta, a.CreatedAt)
	return err
}
