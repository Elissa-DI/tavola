package notification

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/email"
)

// fakeRepo is an in-memory NotificationRepository for tests.
type fakeRepo struct {
	inserted []*domain.Notification
	sent     map[uuid.UUID]bool
	failed   map[uuid.UUID]string
	inApp    []*domain.InAppNotification
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{sent: map[uuid.UUID]bool{}, failed: map[uuid.UUID]string{}}
}

func (f *fakeRepo) Insert(_ context.Context, n *domain.Notification) error {
	f.inserted = append(f.inserted, n)
	return nil
}
func (f *fakeRepo) MarkSent(_ context.Context, id uuid.UUID) error { f.sent[id] = true; return nil }
func (f *fakeRepo) MarkFailed(_ context.Context, id uuid.UUID, msg string) error {
	f.failed[id] = msg
	return nil
}
func (f *fakeRepo) InsertInApp(_ context.Context, n *domain.InAppNotification) error {
	f.inApp = append(f.inApp, n)
	return nil
}
func (f *fakeRepo) ListInApp(context.Context, uuid.UUID, uuid.UUID, int) ([]domain.InAppNotification, error) {
	return nil, nil
}
func (f *fakeRepo) MarkInAppRead(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) error {
	return nil
}

func (f *fakeRepo) MarkInAppReadMany(context.Context, uuid.UUID, uuid.UUID, []uuid.UUID) (int, error) {
	return 0, nil
}

// fakeEmail records calls and can be told to fail.
type fakeEmail struct {
	calls int
	fail  bool
}

func (e *fakeEmail) Send(context.Context, string, string, string) error {
	e.calls++
	if e.fail {
		return errors.New("smtp down")
	}
	return nil
}

func (e *fakeEmail) SendWithAttachments(context.Context, string, string, string, []email.Attachment) error {
	e.calls++
	if e.fail {
		return errors.New("smtp down")
	}
	return nil
}

func TestDispatcher_EmailAndInApp(t *testing.T) {
	repo := newFakeRepo()
	mail := &fakeEmail{}
	d := NewDispatcher(mail, nil, repo)

	vid, uid := uuid.New(), uuid.New()
	err := d.Notify(context.Background(), Request{
		VenueID:  &vid,
		UserID:   &uid,
		Channels: []domain.NotificationChannel{domain.ChannelEmail, domain.ChannelInApp},
		Email:    "guest@example.com",
		Subject:  "Welcome",
		Body:     "Hi there",
	})
	if err != nil {
		t.Fatalf("Notify returned error: %v", err)
	}
	if mail.calls != 1 {
		t.Errorf("expected 1 email send, got %d", mail.calls)
	}
	if len(repo.inApp) != 1 {
		t.Errorf("expected 1 in-app insert, got %d", len(repo.inApp))
	}
	if len(repo.inserted) != 2 {
		t.Errorf("expected 2 notification records, got %d", len(repo.inserted))
	}
	if len(repo.sent) != 2 {
		t.Errorf("expected 2 marked sent, got %d", len(repo.sent))
	}
}

func TestDispatcher_EmailFailureIsRecorded(t *testing.T) {
	repo := newFakeRepo()
	mail := &fakeEmail{fail: true}
	d := NewDispatcher(mail, nil, repo)

	err := d.Notify(context.Background(), Request{
		Channels: []domain.NotificationChannel{domain.ChannelEmail},
		Email:    "guest@example.com",
		Subject:  "Hi",
	})
	if err == nil {
		t.Fatal("expected an error from failing email channel")
	}
	if len(repo.failed) != 1 {
		t.Errorf("expected 1 failed record, got %d", len(repo.failed))
	}
	if len(repo.sent) != 0 {
		t.Errorf("expected 0 sent, got %d", len(repo.sent))
	}
}

func TestDispatcher_SMSDisabledWhenNilSender(t *testing.T) {
	repo := newFakeRepo()
	d := NewDispatcher(nil, nil, repo)

	err := d.Notify(context.Background(), Request{
		Channels: []domain.NotificationChannel{domain.ChannelSMS},
		Phone:    "+250700000000",
		Body:     "hello",
	})
	if err == nil {
		t.Fatal("expected error: SMS sender not configured")
	}
	if msg := repo.failed[repo.inserted[0].ID]; msg == "" {
		t.Error("expected the failure to be recorded with a reason")
	}
}
