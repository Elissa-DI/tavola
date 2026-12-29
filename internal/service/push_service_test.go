package service

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/push"
	"github.com/Elissa-DI/tavola/internal/repository"
)

type fakeDevices struct {
	repository.PushDeviceRepository
	mu    sync.Mutex
	staff map[uuid.UUID][]string
	guest []string
	told  map[uuid.UUID]bool
	dead  []string
}

func (f *fakeDevices) StaffTokens(_ context.Context, _, userID uuid.UUID) ([]string, error) {
	return f.staff[userID], nil
}
func (f *fakeDevices) GuestTarget(context.Context, uuid.UUID) (repository.GuestTarget, error) {
	return repository.GuestTarget{Tokens: f.guest, VenueSlug: "bistro", PublicToken: "tok"}, nil
}
func (f *fakeDevices) ClaimOutNews(_ context.Context, ids []uuid.UUID) (fresh []uuid.UUID, _ error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, id := range ids {
		if !f.told[id] {
			f.told[id] = true
			fresh = append(fresh, id)
		}
	}
	return fresh, nil
}
func (f *fakeDevices) SaveGuest(context.Context, string, string, domain.PushDevice) error {
	return domain.ErrConflict
}
func (f *fakeDevices) DeleteDead(_ context.Context, tokens []string, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dead = append(f.dead, tokens...)
	return nil
}

type fakeSender struct {
	mu   sync.Mutex
	sent []domain.PushMessage
	hold chan struct{} // when set, Send waits for it
	dead string
}

func (f *fakeSender) Send(_ context.Context, msgs []domain.PushMessage) []push.Result {
	if f.hold != nil {
		<-f.hold
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, msgs...)
	out := make([]push.Result, len(msgs))
	for i, m := range msgs {
		if out[i].Receipt = "r-" + m.Token; m.Token == f.dead {
			out[i] = push.Result{Error: "DeviceNotRegistered"}
		}
	}
	return out
}
func (f *fakeSender) Receipts(_ context.Context, ids []string) (map[string]push.Result, error) {
	return map[string]push.Result{ids[0]: {Error: "DeviceNotRegistered"}}, nil
}

func TestPushReachesEveryPhoneOfThePerson(t *testing.T) {
	user, link := uuid.New(), "/orders/1"
	devices := &fakeDevices{staff: map[uuid.UUID][]string{user: {"a", "b"}}}
	sender := &fakeSender{dead: "b"}
	s := NewPushService(devices, sender)
	item := domain.InAppNotification{ID: uuid.New(), UserID: user, Kind: "ticket_assigned", Title: "Deliver", WebLink: &link,
		Metadata: map[string]any{"order_id": "o1", "secret": "s"}}
	s.Push(item)
	item.Kind = "ticket_preparing" // silent
	s.Push(item)
	s.Push(domain.InAppNotification{UserID: uuid.New(), Kind: "waiter_call"}) // no phone
	s.Close()

	if len(sender.sent) != 2 {
		t.Fatalf("sent %d messages, want 2", len(sender.sent))
	}
	m := sender.sent[0]
	if m.Channel != "deliver" || m.Data["web_link"] != link || m.Data["order_id"] != "o1" || m.Data["secret"] != "" || m.Data["notification_id"] != item.ID.String() {
		t.Errorf("message = %+v", m)
	}
	if !slices.Equal(devices.dead, []string{"b"}) {
		t.Errorf("removed %v, want the dead phone", devices.dead)
	}
	s.Push(item) // after Close: ignored, no panic
}

func TestPushNeverBlocks(t *testing.T) {
	user := uuid.New()
	sender := &fakeSender{hold: make(chan struct{})}
	s := NewPushService(&fakeDevices{staff: map[uuid.UUID][]string{user: {"a"}}}, sender)
	done := make(chan struct{})
	go func() {
		for range pushQueue * 2 {
			s.Push(domain.InAppNotification{UserID: user})
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("a stuck push service held up the caller")
	}
	close(sender.hold)
	s.Close()
}

func TestReceiptsRemoveDeadPhones(t *testing.T) {
	user := uuid.New()
	devices := &fakeDevices{staff: map[uuid.UUID][]string{user: {"a"}}}
	s := NewPushService(devices, &fakeSender{})
	s.Push(domain.InAppNotification{UserID: user})
	s.Close()
	s.readReceipts(time.Now().Add(-time.Hour))
	if len(devices.dead) != 0 || len(s.receipts) != 1 {
		t.Fatal("a fresh receipt was read too early")
	}
	s.readReceipts(time.Now().Add(time.Second))
	if !slices.Equal(devices.dead, []string{"a"}) || len(s.receipts) != 0 {
		t.Errorf("dead = %v, left = %d", devices.dead, len(s.receipts))
	}
}

func TestGuestNewsText(t *testing.T) {
	food := domain.Ticket{StationKind: domain.StationKitchen, AssignedWaiterName: "Ana",
		Items: []domain.OrderItem{{Quantity: 1, NameSnapshot: "Burger"}}}
	drinks := domain.Ticket{StationKind: domain.StationBar, Items: []domain.OrderItem{{Quantity: 2, NameSnapshot: "Cola"}}}
	for _, tc := range []struct {
		news        GuestNews
		title, body string
	}{
		{GuestNews{}, "", ""},
		{GuestNews{Started: []domain.Ticket{food}}, "Your food is being prepared", "1x Burger"},
		{GuestNews{Out: []domain.Ticket{drinks}}, "Your drinks are on their way", "2x Cola"},
		{GuestNews{Out: []domain.Ticket{drinks, food}}, "Your food and drinks are on their way", "2x Cola, 1x Burger"},
		{GuestNews{Out: []domain.Ticket{drinks}, Cancelled: []domain.Ticket{food}},
			"Your food was cancelled", "Your drinks are on their way."},
		{GuestNews{Cancelled: []domain.Ticket{food}, AllCancelled: true},
			"Your order was cancelled", "Please ask a member of staff if you did not expect this."},
	} {
		if title, body := tc.news.text(); title != tc.title || body != tc.body {
			t.Errorf("got %q / %q, want %q / %q", title, body, tc.title, tc.body)
		}
	}
}

func TestGuestHearsOnceThatFoodIsComing(t *testing.T) {
	devices := &fakeDevices{guest: []string{"g"}, told: map[uuid.UUID]bool{}}
	sender := &fakeSender{}
	s := NewPushService(devices, sender)
	ticket := domain.Ticket{BaseEntity: domain.BaseEntity{ID: uuid.New()}, StationKind: domain.StationKitchen}
	for range 2 { // the second time another waiter took over
		s.OrderNews(GuestNews{OrderID: uuid.New(), Out: []domain.Ticket{ticket}})
	}
	s.Close()
	if len(sender.sent) != 1 {
		t.Fatalf("sent %d messages, want 1", len(sender.sent))
	}
	if m := sender.sent[0]; m.Channel != "order" || m.Data["mobile_link"] != "tavola://track/bistro/tok" {
		t.Errorf("message = %+v", m)
	}
}

func TestRegisterChecksTheToken(t *testing.T) {
	s := NewPushService(&fakeDevices{}, nil)
	defer s.Close()
	good := domain.PushDevice{Token: "ExponentPushToken[abcDEF123_-abcDEF1234]", Platform: "ios"}
	for _, d := range []domain.PushDevice{{Token: "nope", Platform: "ios"}, {Token: good.Token, Platform: "web"}, good} {
		// The last one is fine but the order already has its phones.
		if err := s.RegisterGuest(context.Background(), "bistro", "tok", d); !errors.Is(err, domain.ErrInvalidInput) {
			t.Errorf("%+v: err = %v", d, err)
		}
	}
}
