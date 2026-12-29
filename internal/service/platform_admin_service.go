package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/config"
	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/email"
	"github.com/Elissa-DI/tavola/internal/notification"
	"github.com/Elissa-DI/tavola/internal/repository"
	"github.com/Elissa-DI/tavola/pkg/hash"
	"github.com/Elissa-DI/tavola/pkg/secret"
)

// PlatformAdminService manages the people who run the platform console, and an
// admin's own profile and sessions.
type PlatformAdminService struct {
	admins   repository.PlatformAdminManager
	sessions repository.PlatformSessionManager
	tx       repository.Tx
	notifier notification.Notifier
	mail     *email.Builder
	cfg      *config.Config
}

// NewPlatformAdminService constructs a PlatformAdminService.
func NewPlatformAdminService(
	admins repository.PlatformAdminManager,
	sessions repository.PlatformSessionManager,
	tx repository.Tx,
	notifier notification.Notifier,
	mail *email.Builder,
	cfg *config.Config,
) *PlatformAdminService {
	return &PlatformAdminService{admins: admins, sessions: sessions, tx: tx, notifier: notifier, mail: mail, cfg: cfg}
}

// List returns every admin that is not deleted.
func (s *PlatformAdminService) List(ctx context.Context) ([]domain.PlatformAdminView, error) {
	return s.admins.List(ctx)
}

// Invite creates an admin and emails a link to choose a password.
func (s *PlatformAdminService) Invite(ctx context.Context, name, emailAddr string) (*domain.PlatformAdmin, error) {
	name, emailAddr = strings.TrimSpace(name), strings.ToLower(strings.TrimSpace(emailAddr))
	if name == "" || emailAddr == "" {
		return nil, fmt.Errorf("%w: name and email are required", domain.ErrInvalidInput)
	}
	// Nobody ever learns this password; it only fills the column.
	randomPw, err := secret.Token(32)
	if err != nil {
		return nil, err
	}
	pwHash, err := hash.Password(randomPw)
	if err != nil {
		return nil, err
	}

	existing, err := s.admins.GetAnyByEmail(ctx, emailAddr)
	switch {
	case err == nil && existing.DeletedAt == nil:
		return nil, domain.Rule("A platform admin with this email already exists.")
	case err == nil:
		if err := s.admins.Revive(ctx, existing.ID, name, pwHash); err != nil {
			return nil, err
		}
	case errors.Is(err, domain.ErrNotFound):
		now := time.Now().UTC()
		existing = &domain.PlatformAdmin{
			ID: uuid.New(), Email: emailAddr, Name: name, PasswordHash: pwHash,
			Status: domain.UserInvited, MustChangePassword: true, CreatedAt: now, UpdatedAt: now,
		}
		if err := s.admins.Create(ctx, existing); err != nil {
			return nil, err
		}
	default:
		return nil, err
	}

	admin, err := s.admins.GetByID(ctx, existing.ID)
	if err != nil {
		return nil, err
	}
	// Best-effort: a delivery failure is logged, and the link can be sent again.
	_ = s.sendLink(ctx, admin)
	return admin, nil
}

// SendPasswordLink emails a fresh link and cancels earlier ones.
func (s *PlatformAdminService) SendPasswordLink(ctx context.Context, actor, id uuid.UUID) error {
	admin, err := s.other(ctx, actor, id)
	if err != nil {
		return err
	}
	if admin.Status == domain.UserDisabled {
		return domain.Rule("Reactivate this admin before sending a link.")
	}
	return s.sendLink(ctx, admin)
}

func (s *PlatformAdminService) sendLink(ctx context.Context, admin *domain.PlatformAdmin) error {
	raw, err := secret.Token(32)
	if err != nil {
		return err
	}
	ttl := s.cfg.Auth.InviteTokenTTL
	now := time.Now().UTC()
	err = s.tx.WithTx(ctx, func(ctx context.Context) error {
		if err := s.admins.DeleteTokens(ctx, admin.ID); err != nil {
			return err
		}
		return s.admins.CreateToken(ctx, &domain.PlatformAdminToken{
			ID: uuid.New(), AdminID: admin.ID, TokenHash: hashToken(raw), ExpiresAt: now.Add(ttl), CreatedAt: now,
		})
	})
	if err != nil {
		return err
	}
	brand := s.mail.Brand().Name
	link := fmt.Sprintf("%s/admin/set-password?token=%s", s.cfg.Auth.AppBaseURL, raw)
	heading := "Set your platform password"
	intro := fmt.Sprintf("You are a platform administrator of %s. Use the button below to choose your password, then sign in to the platform console.", brand)
	expiry := fmt.Sprintf("This link works once and expires in %s. If you did not expect this email, you can ignore it.", ttl)
	return s.notifier.Notify(ctx, notification.Request{
		Channels: []domain.NotificationChannel{domain.ChannelEmail},
		Email:    admin.Email,
		Subject:  heading,
		Body:     heading + "\n\n" + intro + "\n" + link + "\n\n" + expiry,
		HTMLBody: s.mail.Render(s.mail.Heading(heading) + s.mail.Paragraph(intro) +
			s.mail.Button("Set your password", link) + s.mail.Muted(expiry)),
		Template: "platform_password_setup",
	})
}

// SetPassword consumes a set-password link. It activates an invited admin and
// ends any session they had.
func (s *PlatformAdminService) SetPassword(ctx context.Context, rawToken, password string) error {
	if !validatePasswordStrength(password) {
		return fmt.Errorf("%w: password must be 8-200 characters", domain.ErrInvalidInput)
	}
	pwHash, err := hash.Password(password)
	if err != nil {
		return err
	}
	return s.tx.WithTx(ctx, func(ctx context.Context) error {
		id, err := s.admins.ConsumeToken(ctx, hashToken(rawToken))
		if err != nil {
			return domain.Rule("This link has expired or was already used. Ask another admin for a new one.")
		}
		admin, err := s.admins.GetByID(ctx, id)
		if err != nil || admin.Status == domain.UserDisabled {
			return domain.Rule("This account can no longer sign in.")
		}
		if err := s.admins.SetPassword(ctx, id, pwHash, false); err != nil {
			return err
		}
		if admin.Status == domain.UserInvited {
			if err := s.admins.SetStatus(ctx, id, domain.UserActive); err != nil {
				return err
			}
		}
		if err := s.admins.DeleteTokens(ctx, id); err != nil {
			return err
		}
		return s.sessions.RevokeAllForAdmin(ctx, id)
	})
}

// SetSuspended suspends or reactivates another admin.
func (s *PlatformAdminService) SetSuspended(ctx context.Context, actor, id uuid.UUID, suspended bool) error {
	admin, err := s.other(ctx, actor, id)
	if err != nil {
		return err
	}
	if !suspended {
		if admin.Status != domain.UserDisabled {
			return domain.Rule("This admin is not suspended.")
		}
		status := domain.UserActive
		if admin.MustChangePassword {
			status = domain.UserInvited
		}
		return s.admins.SetStatus(ctx, id, status)
	}
	return s.restrict(ctx, id, "suspended", func(ctx context.Context) error {
		return s.admins.SetStatus(ctx, id, domain.UserDisabled)
	})
}

// Delete soft-deletes another admin.
func (s *PlatformAdminService) Delete(ctx context.Context, actor, id uuid.UUID) error {
	if _, err := s.other(ctx, actor, id); err != nil {
		return err
	}
	return s.restrict(ctx, id, "deleted", func(ctx context.Context) error {
		return s.admins.SoftDelete(ctx, id)
	})
}

// ForceLogout ends every session of another admin.
func (s *PlatformAdminService) ForceLogout(ctx context.Context, actor, id uuid.UUID) error {
	if _, err := s.other(ctx, actor, id); err != nil {
		return err
	}
	return s.sessions.RevokeAllForAdmin(ctx, id)
}

// Unlock lifts another admin's failed sign-in lock.
func (s *PlatformAdminService) Unlock(ctx context.Context, actor, id uuid.UUID) error {
	if _, err := s.other(ctx, actor, id); err != nil {
		return err
	}
	return s.admins.ResetLoginState(ctx, id)
}

// restrict takes an admin's access away, keeping at least one who can sign in.
func (s *PlatformAdminService) restrict(ctx context.Context, id uuid.UUID, verb string, apply func(context.Context) error) error {
	return s.tx.WithTx(ctx, func(ctx context.Context) error {
		active, err := s.admins.LockActive(ctx)
		if err != nil {
			return err
		}
		if lastOne(active, id) {
			return domain.Rule("This is the last active platform admin, so the account cannot be " + verb + ".")
		}
		if err := apply(ctx); err != nil {
			return err
		}
		if err := s.admins.DeleteTokens(ctx, id); err != nil {
			return err
		}
		return s.sessions.RevokeAllForAdmin(ctx, id)
	})
}

// other loads the target and refuses when it is the acting admin.
func (s *PlatformAdminService) other(ctx context.Context, actor, id uuid.UUID) (*domain.PlatformAdmin, error) {
	if actor == id {
		return nil, domain.Rule("You cannot do this to your own account. Use your profile page.")
	}
	return s.admins.GetByID(ctx, id)
}

// --- The signed-in admin ---

// Me returns the signed-in admin.
func (s *PlatformAdminService) Me(ctx context.Context, id uuid.UUID) (*domain.PlatformAdmin, error) {
	return s.admins.GetByID(ctx, id)
}

// UpdateMe changes the signed-in admin's name.
func (s *PlatformAdminService) UpdateMe(ctx context.Context, id uuid.UUID, name string) (*domain.PlatformAdmin, error) {
	if name = strings.TrimSpace(name); name == "" {
		return nil, fmt.Errorf("%w: name is required", domain.ErrInvalidInput)
	}
	if err := s.admins.UpdateName(ctx, id, name); err != nil {
		return nil, err
	}
	return s.admins.GetByID(ctx, id)
}

// PlatformSessionView is one of the admin's own sessions.
type PlatformSessionView struct {
	ID        uuid.UUID  `json:"id"`
	UserAgent string     `json:"user_agent"`
	IP        string     `json:"ip"`
	ExpiresAt time.Time  `json:"expires_at"`
	RevokedAt *time.Time `json:"revoked_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	Current   bool       `json:"current"`
	Active    bool       `json:"active"`
}

// MySessions lists the signed-in admin's sessions.
func (s *PlatformAdminService) MySessions(ctx context.Context, id, current uuid.UUID) ([]PlatformSessionView, error) {
	sessions, err := s.sessions.ListByAdmin(ctx, id)
	if err != nil {
		return nil, err
	}
	out := make([]PlatformSessionView, 0, len(sessions))
	for _, x := range sessions {
		out = append(out, PlatformSessionView{ID: x.ID, UserAgent: x.UserAgent, IP: x.IP, ExpiresAt: x.ExpiresAt,
			RevokedAt: x.RevokedAt, CreatedAt: x.CreatedAt, Current: x.ID == current, Active: x.IsActive()})
	}
	return out, nil
}

// RevokeMySession ends one of the admin's own sessions.
func (s *PlatformAdminService) RevokeMySession(ctx context.Context, id, sessionID uuid.UUID) error {
	sess, err := s.sessions.GetByID(ctx, sessionID)
	if err != nil {
		return err
	}
	if sess.AdminID != id {
		return domain.ErrNotFound
	}
	return s.sessions.Revoke(ctx, sessionID)
}

// RevokeMyOtherSessions signs the admin out everywhere else.
func (s *PlatformAdminService) RevokeMyOtherSessions(ctx context.Context, id, current uuid.UUID) error {
	return s.sessions.RevokeAllForAdminExcept(ctx, id, current)
}

// Reauthenticate checks the admin's password before a dangerous action. Mistakes
// count towards the same lockout as failed sign-ins.
func (s *PlatformAdminService) Reauthenticate(ctx context.Context, id uuid.UUID, password string) error {
	admin, err := s.admins.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if admin.IsLocked() {
		return domain.ErrAccountLocked
	}
	if !hash.Compare(admin.PasswordHash, password) {
		locked, ferr := recordFailure(ctx, s.admins, id, s.cfg.Auth.MaxFailedLogins, s.cfg.Auth.LockDuration)
		if locked && ferr == nil {
			return domain.ErrAccountLocked
		}
		return domain.ErrWrongPassword
	}
	return s.admins.ResetLoginState(ctx, id)
}
