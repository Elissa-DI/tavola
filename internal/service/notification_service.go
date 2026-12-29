package service

import (
	"context"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/notification"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// NotificationService exposes the in-app feed and a convenience send that
// delegates to the reusable Notifier. Other features inject the Notifier
// directly; this service backs the user-facing feed endpoints.
type NotificationService struct {
	repo     repository.NotificationRepository
	notifier notification.Notifier
}

// NewNotificationService constructs a NotificationService.
func NewNotificationService(repo repository.NotificationRepository, n notification.Notifier) *NotificationService {
	return &NotificationService{repo: repo, notifier: n}
}

// Feed returns a user's in-app notifications, newest first.
func (s *NotificationService) Feed(ctx context.Context, venueID, userID uuid.UUID, limit int) ([]domain.InAppNotification, error) {
	return s.repo.ListInApp(ctx, venueID, userID, limit)
}

// MarkRead marks one in-app notification read for the owning user.
func (s *NotificationService) MarkRead(ctx context.Context, venueID, userID, id uuid.UUID) error {
	return s.repo.MarkInAppRead(ctx, venueID, userID, id)
}

// MarkManyRead marks the user's own notifications read and returns how many were
// unread. Ids that are unknown or belong to somebody else are ignored.
func (s *NotificationService) MarkManyRead(ctx context.Context, venueID, userID uuid.UUID, ids []uuid.UUID) (int, error) {
	return s.repo.MarkInAppReadMany(ctx, venueID, userID, ids)
}

// Send delivers a notification across channels via the Notifier.
func (s *NotificationService) Send(ctx context.Context, req notification.Request) error {
	return s.notifier.Notify(ctx, req)
}
