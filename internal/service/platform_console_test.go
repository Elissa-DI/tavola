package service

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/config"
	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/email"
	"github.com/Elissa-DI/tavola/internal/repository"
)

func TestCSVSafe(t *testing.T) {
	for in, want := range map[string]string{
		"":             "",
		"a@b.com":      "a@b.com",
		"=1+1":         "'=1+1",
		"+44":          "'+44",
		"-2":           "'-2",
		"@SUM(A1)":     "'@SUM(A1)",
		"  =HYPERLINK": "'  =HYPERLINK",
		"\t=1":         "'\t=1",
		"\r=1":         "'\r=1",
	} {
		if got := csvSafe(in); got != want {
			t.Errorf("csvSafe(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLockoutOverride(t *testing.T) {
	t.Cleanup(func() { lockoutOverride.Store(nil) })
	check := func(name string, wantN int, wantD time.Duration) {
		t.Helper()
		if n, d := effectiveLockout(5, 15*time.Minute); n != wantN || d != wantD {
			t.Errorf("%s: got %d, %s", name, n, d)
		}
	}
	lockoutOverride.Store(nil)
	check("unset", 5, 15*time.Minute)
	setLockoutOverride(0, 0)
	check("cleared", 5, 15*time.Minute)
	setLockoutOverride(8, 0)
	check("threshold only", 8, 15*time.Minute)
	setLockoutOverride(1, time.Second)
	check("below the floor", 3, time.Minute)
	setLockoutOverride(-4, -time.Hour)
	check("negative", 3, time.Minute)
}

type memSettings struct {
	values map[string]string
	err    error
}

func (m *memSettings) All(context.Context) (map[string]string, error) { return m.values, m.err }
func (m *memSettings) Save(_ context.Context, values map[string]*string, _ uuid.UUID) error {
	for k, v := range values {
		if v == nil {
			delete(m.values, k)
		} else {
			m.values[k] = *v
		}
	}
	return nil
}

func TestSettings(t *testing.T) {
	t.Cleanup(func() { lockoutOverride.Store(nil) })
	cfg := &config.Config{}
	cfg.Email.BrandName, cfg.Email.SupportEmail = "Env", "env@example.com"
	cfg.Auth.MaxFailedLogins, cfg.Auth.LockDuration = 5, 15*time.Minute
	mail := email.NewBuilder(email.Brand{Name: "Env", Location: "Kigali"})
	repo := &memSettings{values: map[string]string{}}
	s := NewSettingsService(repo, mail, cfg)
	ctx := context.Background()

	for name, in := range map[string]SettingsInput{
		"script website":  {BrandWebsite: "javascript:alert(1)"},
		"bare website":    {BrandWebsite: "tavola.app"},
		"named email":     {SupportEmail: "Bob <bob@example.com>"},
		"low threshold":   {LockoutThreshold: 1},
		"endless lockout": {LockoutMinutes: 5000},
	} {
		if _, err := s.Update(ctx, uuid.New(), in); !errors.Is(err, domain.ErrInvalidInput) {
			t.Errorf("%s: got %v", name, err)
		}
	}

	if _, err := s.Update(ctx, uuid.New(), SettingsInput{BrandName: " Mesa ", LockoutThreshold: 9}); err != nil {
		t.Fatal(err)
	}
	if b := mail.Brand(); b.Name != "Mesa" || b.SupportEmail != "env@example.com" || b.Location != "Kigali" {
		t.Errorf("brand not applied over the environment: %+v", b)
	}
	if n, d := effectiveLockout(5, 15*time.Minute); n != 9 || d != 15*time.Minute {
		t.Errorf("lockout not applied: %d, %s", n, d)
	}

	// A failed read keeps what is in force.
	repo.err = errors.New("down")
	if s.Refresh(ctx) == nil || s.Current().BrandName != "Mesa" {
		t.Error("a failed refresh must keep the current settings")
	}
	repo.err = nil

	if _, err := s.Update(ctx, uuid.New(), SettingsInput{}); err != nil {
		t.Fatal(err)
	}
	if mail.Brand().Name != "Env" {
		t.Error("clearing a setting must bring the default back")
	}
	if n, _ := effectiveLockout(5, time.Minute); n != 5 {
		t.Error("clearing the threshold must bring the default back")
	}
}

func TestLastOne(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	if !lastOne([]uuid.UUID{a}, a) || lastOne([]uuid.UUID{a, b}, a) || lastOne([]uuid.UUID{b}, a) || lastOne(nil, a) {
		t.Error("only the single remaining member is protected")
	}
}

// memAudit implements what these tests use of the store.
type memAudit struct {
	repository.AuditStore
	user    uuid.UUID
	entries []domain.AuditLog
	block   chan struct{}
}

func (m *memAudit) Insert(_ context.Context, a *domain.AuditLog) error {
	if m.block != nil {
		<-m.block
	}
	m.entries = append(m.entries, *a)
	return nil
}
func (m *memAudit) FindUser(context.Context, string, string) (*uuid.UUID, error) { return &m.user, nil }
func (m *memAudit) Each(_ context.Context, _ domain.AuditFilter, fn func(domain.AuditLog) error) error {
	for _, e := range m.entries {
		if err := fn(e); err != nil {
			return err
		}
	}
	return nil
}

func TestAuditSignInAttribution(t *testing.T) {
	store := &memAudit{user: uuid.New()}
	s := &AuditService{repo: store}
	s.write(domain.AuditLog{ActorType: domain.ActorAnonymous, ActorEmail: "a@b.co", Action: domain.ActionSignIn, Status: 200})
	s.write(domain.AuditLog{ActorType: domain.ActorAnonymous, ActorEmail: "a@b.co", Action: domain.ActionSignIn, Status: 401})
	good, bad := store.entries[0], store.entries[1]
	if good.ActorType != domain.ActorUser || good.ActorUserID == nil || *good.ActorUserID != store.user {
		t.Errorf("a successful sign-in belongs to the user: %+v", good)
	}
	if bad.ActorType != domain.ActorAnonymous || bad.ActorUserID != nil || bad.TargetID != store.user.String() {
		t.Errorf("a failed sign-in must not be pinned on the user: %+v", bad)
	}
}

func TestAuditQueueNeverBlocks(t *testing.T) {
	store := &memAudit{block: make(chan struct{})}
	s := NewAuditService(store, nil)
	finished := make(chan struct{})
	go func() {
		for range auditBuffer + 100 {
			s.Enqueue(domain.AuditLog{Action: "x", ActorType: domain.ActorUser})
		}
		close(finished)
	}()
	select {
	case <-finished:
	case <-time.After(10 * time.Second):
		t.Fatal("Enqueue blocked on a stuck database")
	}
	s.mu.Lock()
	s.closed = true // stop here; the workers are parked on purpose
	s.mu.Unlock()
	s.Enqueue(domain.AuditLog{}) // after closing it must not panic
}

func TestAuditExportRedactsPlatformActorsForVenues(t *testing.T) {
	admin, venue := uuid.New(), uuid.New()
	store := &memAudit{entries: []domain.AuditLog{{
		ActorType: domain.ActorPlatform, ActorAdminID: &admin, ActorEmail: "staff@tavola.local", IP: "10.9.8.7", UserAgent: "Secret/1",
	}}}
	s := &AuditService{repo: store}
	var forVenue, forPlatform bytes.Buffer
	if err := s.ExportCSV(context.Background(), domain.AuditFilter{VenueScope: &venue}, &forVenue); err != nil {
		t.Fatal(err)
	}
	if err := s.ExportCSV(context.Background(), domain.AuditFilter{}, &forPlatform); err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"staff@tavola.local", "10.9.8.7", "Secret/1"} {
		if strings.Contains(forVenue.String(), secret) {
			t.Errorf("the venue export leaks %q", secret)
		}
		if !strings.Contains(forPlatform.String(), secret) {
			t.Errorf("the platform export misses %q", secret)
		}
	}
}
