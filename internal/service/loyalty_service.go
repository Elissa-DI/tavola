package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/email"
	"github.com/Elissa-DI/tavola/internal/notification"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// LoyaltyService runs the loyalty engine and guest lifecycle: owner-configured
// programs (points, stamps, tiers, birthday, welcome, …), promotions/discounts
// applied to invoices, the rewards ledger, and the journeys (welcome, win-back,
// birthday) plus stage classification that keep guests engaged. It accrues
// rewards when an invoice is paid (as an InvoicePaidObserver). Everything is
// per-venue and config-driven; the owner turns each program on or off.
type LoyaltyService struct {
	guests   repository.GuestRepository
	loyalty  repository.LoyaltyRepository
	invoices repository.InvoiceRepository
	venues   repository.VenueRepository
	notifier notification.Notifier
	mail     *email.Builder
	tx       repository.Tx
}

// NewLoyaltyService constructs a LoyaltyService.
func NewLoyaltyService(
	guests repository.GuestRepository,
	loyalty repository.LoyaltyRepository,
	invoices repository.InvoiceRepository,
	venues repository.VenueRepository,
	notifier notification.Notifier,
	mail *email.Builder,
	tx repository.Tx,
) *LoyaltyService {
	return &LoyaltyService{guests: guests, loyalty: loyalty, invoices: invoices,
		venues: venues, notifier: notifier, mail: mail, tx: tx}
}

// requireModule guards owner-facing config behind the venue's loyalty module.
func (s *LoyaltyService) requireModule(ctx context.Context, venueID uuid.UUID) error {
	v, err := s.venues.GetByID(ctx, venueID)
	if err != nil {
		return err
	}
	if !v.ModuleEnabled(domain.ModuleLoyalty) {
		return domain.ErrModuleDisabled
	}
	return nil
}

// --- settings ---

// Settings returns the venue's lifecycle settings, falling back to defaults.
func (s *LoyaltyService) Settings(ctx context.Context, venueID uuid.UUID) (domain.LifecycleConfig, error) {
	cfg, err := s.loyalty.GetSettings(ctx, venueID)
	if err != nil {
		if err == domain.ErrNotFound {
			return domain.DefaultLifecycleConfig(), nil
		}
		return domain.LifecycleConfig{}, err
	}
	return cfg.WithDefaults(), nil
}

// SaveSettings stores the venue's lifecycle thresholds (owner-tunable).
func (s *LoyaltyService) SaveSettings(ctx context.Context, venueID uuid.UUID, cfg domain.LifecycleConfig) (domain.LifecycleConfig, error) {
	if err := s.requireModule(ctx, venueID); err != nil {
		return domain.LifecycleConfig{}, err
	}
	if err := s.loyalty.SaveSettings(ctx, venueID, cfg); err != nil {
		return domain.LifecycleConfig{}, err
	}
	return s.Settings(ctx, venueID)
}

// --- programs ---

// ProgramInput creates or updates a loyalty program.
type ProgramInput struct {
	Type        domain.ProgramType
	Name        string
	Description string
	Active      bool
	Config      json.RawMessage
	StartsAt    *time.Time
	EndsAt      *time.Time
}

// CreateProgram adds a loyalty program for the venue.
func (s *LoyaltyService) CreateProgram(ctx context.Context, venueID uuid.UUID, in ProgramInput) (*domain.LoyaltyProgram, error) {
	if err := s.requireModule(ctx, venueID); err != nil {
		return nil, err
	}
	if !domain.ValidProgramType(in.Type) {
		return nil, fmt.Errorf("%w: invalid program type %q", domain.ErrInvalidInput, in.Type)
	}
	if strings.TrimSpace(in.Name) == "" {
		return nil, fmt.Errorf("%w: a program needs a name", domain.ErrInvalidInput)
	}
	if err := validateProgramConfig(in.Type, in.Config); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	p := &domain.LoyaltyProgram{
		BaseEntity: domain.BaseEntity{ID: uuid.New(), CreatedAt: now, UpdatedAt: now},
		VenueID:    venueID, Type: in.Type, Name: strings.TrimSpace(in.Name),
		Description: strings.TrimSpace(in.Description), Active: in.Active, Config: in.Config,
		StartsAt: in.StartsAt, EndsAt: in.EndsAt,
	}
	if err := s.loyalty.CreateProgram(ctx, p); err != nil {
		return nil, err
	}
	return s.loyalty.GetProgram(ctx, venueID, p.ID)
}

// UpdateProgram edits a program (including its active toggle and config).
func (s *LoyaltyService) UpdateProgram(ctx context.Context, venueID, id uuid.UUID, in ProgramInput) (*domain.LoyaltyProgram, error) {
	if err := s.requireModule(ctx, venueID); err != nil {
		return nil, err
	}
	p, err := s.loyalty.GetProgram(ctx, venueID, id)
	if err != nil {
		return nil, err
	}
	if err := validateProgramConfig(p.Type, in.Config); err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Name) != "" {
		p.Name = strings.TrimSpace(in.Name)
	}
	p.Description = strings.TrimSpace(in.Description)
	p.Active = in.Active
	if len(in.Config) > 0 {
		p.Config = in.Config
	}
	p.StartsAt, p.EndsAt = in.StartsAt, in.EndsAt
	if err := s.loyalty.UpdateProgram(ctx, p); err != nil {
		return nil, err
	}
	return s.loyalty.GetProgram(ctx, venueID, id)
}

// SetProgramActive enables or disables a program.
func (s *LoyaltyService) SetProgramActive(ctx context.Context, venueID, id uuid.UUID, active bool) (*domain.LoyaltyProgram, error) {
	p, err := s.loyalty.GetProgram(ctx, venueID, id)
	if err != nil {
		return nil, err
	}
	p.Active = active
	if err := s.loyalty.UpdateProgram(ctx, p); err != nil {
		return nil, err
	}
	return s.loyalty.GetProgram(ctx, venueID, id)
}

// ListPrograms returns the venue's programs.
func (s *LoyaltyService) ListPrograms(ctx context.Context, venueID uuid.UUID) ([]domain.LoyaltyProgram, error) {
	return s.loyalty.ListPrograms(ctx, venueID)
}

// GetProgram returns one program.
func (s *LoyaltyService) GetProgram(ctx context.Context, venueID, id uuid.UUID) (*domain.LoyaltyProgram, error) {
	return s.loyalty.GetProgram(ctx, venueID, id)
}

// DeleteProgram soft-deletes a program.
func (s *LoyaltyService) DeleteProgram(ctx context.Context, venueID, id uuid.UUID) error {
	return s.loyalty.SoftDeleteProgram(ctx, venueID, id)
}

// validateProgramConfig checks the config parses for the program type and holds
// sane values, so a misconfigured program can't silently misbehave later.
func validateProgramConfig(t domain.ProgramType, raw json.RawMessage) error {
	if len(raw) == 0 {
		return nil
	}
	p := domain.LoyaltyProgram{Type: t, Config: raw}
	switch t {
	case domain.ProgramPoints:
		c, err := p.PointsConfig()
		if err != nil {
			return fmt.Errorf("%w: bad points config: %v", domain.ErrInvalidInput, err)
		}
		if c.PointsPerUnit < 0 || c.RedeemPoints < 0 || c.RedeemValueCents < 0 {
			return fmt.Errorf("%w: points config values cannot be negative", domain.ErrInvalidInput)
		}
	case domain.ProgramStamp:
		c, err := p.StampConfig()
		if err != nil {
			return fmt.Errorf("%w: bad stamp config: %v", domain.ErrInvalidInput, err)
		}
		if c.Threshold < 0 {
			return fmt.Errorf("%w: stamp threshold cannot be negative", domain.ErrInvalidInput)
		}
	case domain.ProgramTier:
		if _, err := p.TierConfig(); err != nil {
			return fmt.Errorf("%w: bad tier config: %v", domain.ErrInvalidInput, err)
		}
	case domain.ProgramBirthday:
		if _, err := p.BirthdayConfig(); err != nil {
			return fmt.Errorf("%w: bad birthday config: %v", domain.ErrInvalidInput, err)
		}
	}
	return nil
}

// --- guests ---

// GuestInput captures or updates a guest profile.
type GuestInput struct {
	Name       string
	Email      string
	Phone      string
	Birthday   *time.Time
	EmailOptIn bool
	SMSOptIn   bool
}

// CreateGuest registers a guest (explicit opt-in capture) and, when welcome is
// enabled, sends the welcome journey.
func (s *LoyaltyService) CreateGuest(ctx context.Context, venueID uuid.UUID, in GuestInput) (*domain.Guest, error) {
	if err := s.requireModule(ctx, venueID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Email) == "" && strings.TrimSpace(in.Phone) == "" {
		return nil, fmt.Errorf("%w: a guest needs an email or a phone", domain.ErrInvalidInput)
	}
	now := time.Now().UTC()
	g := &domain.Guest{
		BaseEntity: domain.BaseEntity{ID: uuid.New(), CreatedAt: now, UpdatedAt: now},
		VenueID:    venueID, Name: strings.TrimSpace(in.Name), Email: strings.TrimSpace(in.Email),
		Phone: strings.TrimSpace(in.Phone), Birthday: in.Birthday, EmailOptIn: in.EmailOptIn,
		SMSOptIn: in.SMSOptIn, Stage: domain.StageProspect,
	}
	if err := s.guests.Create(ctx, g); err != nil {
		return nil, err
	}
	s.maybeWelcome(ctx, venueID, g)
	return s.guests.GetByID(ctx, venueID, g.ID)
}

// UpdateGuest edits a guest's profile and consent.
func (s *LoyaltyService) UpdateGuest(ctx context.Context, venueID, id uuid.UUID, in GuestInput) (*domain.Guest, error) {
	g, err := s.guests.GetByID(ctx, venueID, id)
	if err != nil {
		return nil, err
	}
	g.Name = strings.TrimSpace(in.Name)
	g.Email = strings.TrimSpace(in.Email)
	g.Phone = strings.TrimSpace(in.Phone)
	g.Birthday = in.Birthday
	g.EmailOptIn = in.EmailOptIn
	g.SMSOptIn = in.SMSOptIn
	if g.Email == "" && g.Phone == "" {
		return nil, fmt.Errorf("%w: a guest needs an email or a phone", domain.ErrInvalidInput)
	}
	if err := s.guests.Update(ctx, g); err != nil {
		return nil, err
	}
	return s.guests.GetByID(ctx, venueID, id)
}

// GetGuest returns a guest.
func (s *LoyaltyService) GetGuest(ctx context.Context, venueID, id uuid.UUID) (*domain.Guest, error) {
	return s.guests.GetByID(ctx, venueID, id)
}

// ListGuests returns the venue's guests, optionally filtered by stage.
func (s *LoyaltyService) ListGuests(ctx context.Context, venueID uuid.UUID, f repository.GuestFilter) ([]domain.Guest, error) {
	return s.guests.List(ctx, venueID, f)
}

// DeleteGuest soft-deletes a guest (full erasure is the perfectionism-1 spec).
func (s *LoyaltyService) DeleteGuest(ctx context.Context, venueID, id uuid.UUID) error {
	return s.guests.SoftDelete(ctx, venueID, id)
}

// GuestRewards returns a guest's loyalty ledger (most recent first).
func (s *LoyaltyService) GuestRewards(ctx context.Context, venueID, guestID uuid.UUID, limit int) ([]domain.GuestReward, error) {
	if _, err := s.guests.GetByID(ctx, venueID, guestID); err != nil {
		return nil, err
	}
	return s.loyalty.ListRewards(ctx, venueID, guestID, limit)
}

// --- promotions ---

// PromotionInput creates or updates a promotion.
type PromotionInput struct {
	Name             string
	Code             string
	Kind             domain.PromotionKind
	PercentBps       int
	AmountCents      int64
	MinSpendCents    int64
	MaxDiscountCents int64
	Active           bool
	AutoApply        bool
	UsageLimit       int
	PerGuestLimit    int
	StartsAt         *time.Time
	EndsAt           *time.Time
}

// CreatePromotion adds a discount/coupon.
func (s *LoyaltyService) CreatePromotion(ctx context.Context, venueID uuid.UUID, in PromotionInput) (*domain.Promotion, error) {
	if err := s.requireModule(ctx, venueID); err != nil {
		return nil, err
	}
	if !domain.ValidPromotionKind(in.Kind) {
		return nil, fmt.Errorf("%w: invalid promotion kind %q", domain.ErrInvalidInput, in.Kind)
	}
	if strings.TrimSpace(in.Name) == "" {
		return nil, fmt.Errorf("%w: a promotion needs a name", domain.ErrInvalidInput)
	}
	if in.PercentBps < 0 || in.PercentBps > 10000 {
		return nil, fmt.Errorf("%w: percent must be between 0 and 100%%", domain.ErrInvalidInput)
	}
	if in.AmountCents < 0 {
		return nil, fmt.Errorf("%w: amount cannot be negative", domain.ErrInvalidInput)
	}
	now := time.Now().UTC()
	p := &domain.Promotion{
		BaseEntity: domain.BaseEntity{ID: uuid.New(), CreatedAt: now, UpdatedAt: now},
		VenueID:    venueID, Name: strings.TrimSpace(in.Name), Code: strings.TrimSpace(in.Code),
		Kind: in.Kind, PercentBps: in.PercentBps, AmountCents: in.AmountCents,
		MinSpendCents: in.MinSpendCents, MaxDiscountCents: in.MaxDiscountCents, Active: in.Active,
		AutoApply: in.AutoApply, UsageLimit: in.UsageLimit, PerGuestLimit: in.PerGuestLimit,
		StartsAt: in.StartsAt, EndsAt: in.EndsAt,
	}
	if err := s.loyalty.CreatePromotion(ctx, p); err != nil {
		return nil, err
	}
	return s.loyalty.GetPromotion(ctx, venueID, p.ID)
}

// UpdatePromotion edits a promotion.
func (s *LoyaltyService) UpdatePromotion(ctx context.Context, venueID, id uuid.UUID, in PromotionInput) (*domain.Promotion, error) {
	if err := s.requireModule(ctx, venueID); err != nil {
		return nil, err
	}
	p, err := s.loyalty.GetPromotion(ctx, venueID, id)
	if err != nil {
		return nil, err
	}
	if in.PercentBps < 0 || in.PercentBps > 10000 || in.AmountCents < 0 {
		return nil, fmt.Errorf("%w: invalid discount values", domain.ErrInvalidInput)
	}
	p.Name = strings.TrimSpace(in.Name)
	p.Code = strings.TrimSpace(in.Code)
	if domain.ValidPromotionKind(in.Kind) {
		p.Kind = in.Kind
	}
	p.PercentBps, p.AmountCents = in.PercentBps, in.AmountCents
	p.MinSpendCents, p.MaxDiscountCents = in.MinSpendCents, in.MaxDiscountCents
	p.Active, p.AutoApply = in.Active, in.AutoApply
	p.UsageLimit, p.PerGuestLimit = in.UsageLimit, in.PerGuestLimit
	p.StartsAt, p.EndsAt = in.StartsAt, in.EndsAt
	if err := s.loyalty.UpdatePromotion(ctx, p); err != nil {
		return nil, err
	}
	return s.loyalty.GetPromotion(ctx, venueID, id)
}

// ListPromotions returns the venue's promotions.
func (s *LoyaltyService) ListPromotions(ctx context.Context, venueID uuid.UUID) ([]domain.Promotion, error) {
	return s.loyalty.ListPromotions(ctx, venueID)
}

// DeletePromotion soft-deletes a promotion.
func (s *LoyaltyService) DeletePromotion(ctx context.Context, venueID, id uuid.UUID) error {
	return s.loyalty.SoftDeletePromotion(ctx, venueID, id)
}

// maybeWelcome sends the welcome journey to a freshly opted-in guest when the
// venue has welcome enabled. Best-effort.
func (s *LoyaltyService) maybeWelcome(ctx context.Context, venueID uuid.UUID, g *domain.Guest) {
	cfg, err := s.Settings(ctx, venueID)
	if err != nil || !cfg.WelcomeEnabled {
		return
	}
	if !g.EmailOptIn && !g.SMSOptIn {
		return
	}
	brand := s.venueName(ctx, venueID)
	body := fmt.Sprintf("Welcome to %s! Thanks for joining — we'll keep you posted on rewards and treats.", brand)
	s.notifyGuest(ctx, venueID, g, fmt.Sprintf("Welcome to %s", brand), body,
		s.mail.Heading("Welcome!")+s.mail.Paragraph(body), "loyalty_welcome", nil)

	now := time.Now().UTC()
	g.WelcomeSentAt = &now
	if err := s.guests.Update(ctx, g); err != nil {
		log.Warn().Err(err).Str("guest", g.ID.String()).Msg("loyalty: welcome stamp failed")
	}
}

// venueName returns the venue's display name (for messages), defaulting safely.
func (s *LoyaltyService) venueName(ctx context.Context, venueID uuid.UUID) string {
	if v, err := s.venues.GetByID(ctx, venueID); err == nil && v != nil && v.Name != "" {
		return v.Name
	}
	return "our venue"
}

// notifyGuest sends across the guest's opted-in channels. Best-effort.
func (s *LoyaltyService) notifyGuest(ctx context.Context, venueID uuid.UUID, g *domain.Guest, subject, body, html, template string, meta map[string]any) {
	if s.notifier == nil {
		return
	}
	channels := []domain.NotificationChannel{}
	if g.EmailOptIn && g.Email != "" {
		channels = append(channels, domain.ChannelEmail)
	}
	if g.SMSOptIn && g.Phone != "" {
		channels = append(channels, domain.ChannelSMS)
	}
	if len(channels) == 0 {
		return
	}
	vid := venueID
	if err := s.notifier.Notify(ctx, notification.Request{
		VenueID: &vid, Channels: channels, Email: g.Email, Phone: g.Phone,
		Subject: subject, Body: body, HTMLBody: html, Template: template, Metadata: meta,
	}); err != nil {
		log.Warn().Err(err).Str("guest", g.ID.String()).Str("template", template).Msg("loyalty notification failed")
	}
}
