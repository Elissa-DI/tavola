package service

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// AuditService persists audit-trail entries.
type AuditService struct {
	repo repository.AuditRepository
}

// NewAuditService constructs an AuditService.
func NewAuditService(repo repository.AuditRepository) *AuditService {
	return &AuditService{repo: repo}
}

// Record persists one audit entry. Caller supplies a non-cancelled context so
// the write survives request completion.
func (s *AuditService) Record(ctx context.Context, venueID, actorID *uuid.UUID, action, path string, status int, requestID, ip string) error {
	return s.repo.Insert(ctx, &domain.AuditLog{
		ID:          uuid.New(),
		VenueID:     venueID,
		ActorUserID: actorID,
		Action:      action,
		Path:        path,
		Status:      status,
		RequestID:   requestID,
		IP:          ip,
		CreatedAt:   time.Now().UTC(),
	})
}
