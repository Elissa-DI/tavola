package service

import (
	"context"
	"fmt"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/config"
	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/email"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// Setting keys as stored.
const (
	setBrandName    = "brand_name"
	setBrandTagLine = "brand_tagline"
	setBrandWebsite = "brand_website"
	setSupportEmail = "support_email"
	setLockAfter    = "lockout_threshold"
	setLockMinutes  = "lockout_minutes"
	setMaintenance  = "maintenance_message"
)

// SettingsService holds the platform settings in force and applies them: the
// brand to every email, the lockout policy to every sign-in, and the banner text
// to venue users. Values an admin has not set come from the environment.
type SettingsService struct {
	repo     repository.SettingsRepository
	mail     *email.Builder
	defaults domain.PlatformSettings
	brand    email.Brand // carries the parts that are not settings (location, colour)
	current  atomic.Pointer[domain.PlatformSettings]
}

// NewSettingsService constructs a SettingsService on the environment's values.
func NewSettingsService(repo repository.SettingsRepository, mail *email.Builder, cfg *config.Config) *SettingsService {
	s := &SettingsService{
		repo: repo, mail: mail, brand: mail.Brand(),
		defaults: domain.PlatformSettings{
			BrandName:        cfg.Email.BrandName,
			BrandTagLine:     cfg.Email.BrandTagLine,
			BrandWebsite:     cfg.Email.Website,
			SupportEmail:     cfg.Email.SupportEmail,
			LockoutThreshold: cfg.Auth.MaxFailedLogins,
			LockoutMinutes:   int(cfg.Auth.LockDuration.Minutes()),
		},
	}
	s.current.Store(&s.defaults)
	return s
}

// SettingsView is what the settings page shows.
type SettingsView struct {
	Values   domain.PlatformSettings `json:"values"`
	Defaults domain.PlatformSettings `json:"defaults"`
	// Overridden lists the keys an admin has set.
	Overridden []string `json:"overridden"`
}

// Current returns the settings in force.
func (s *SettingsService) Current() domain.PlatformSettings { return *s.current.Load() }

// Refresh reloads the stored settings and applies them. On an error the values
// already in force stay, so a database problem never loosens the lockout.
func (s *SettingsService) Refresh(ctx context.Context) error {
	_, err := s.load(ctx)
	return err
}

// Get returns the settings with their defaults.
func (s *SettingsService) Get(ctx context.Context) (*SettingsView, error) {
	stored, err := s.load(ctx)
	if err != nil {
		return nil, err
	}
	view := &SettingsView{Values: s.Current(), Defaults: s.defaults, Overridden: []string{}}
	for k := range stored {
		view.Overridden = append(view.Overridden, k)
	}
	return view, nil
}

func (s *SettingsService) load(ctx context.Context) (map[string]string, error) {
	stored, err := s.repo.All(ctx)
	if err != nil {
		return nil, err
	}
	v := s.defaults
	text := func(key string, dst *string) {
		if x, ok := stored[key]; ok {
			*dst = x
		}
	}
	number := func(key string, dst *int) (override int) {
		if n, err := strconv.Atoi(stored[key]); err == nil && n > 0 {
			*dst = n
			return n
		}
		return 0
	}
	text(setBrandName, &v.BrandName)
	text(setBrandTagLine, &v.BrandTagLine)
	text(setBrandWebsite, &v.BrandWebsite)
	text(setSupportEmail, &v.SupportEmail)
	text(setMaintenance, &v.MaintenanceMessage)
	threshold := number(setLockAfter, &v.LockoutThreshold)
	minutes := number(setLockMinutes, &v.LockoutMinutes)

	brand := s.brand
	brand.Name, brand.TagLine, brand.Website, brand.SupportEmail =
		v.BrandName, v.BrandTagLine, v.BrandWebsite, v.SupportEmail
	s.mail.SetBrand(brand)
	setLockoutOverride(threshold, time.Duration(minutes)*time.Minute)
	s.current.Store(&v)
	return stored, nil
}

// SettingsInput replaces every setting; an empty string or 0 means "use the
// default".
type SettingsInput struct {
	BrandName, BrandTagLine, BrandWebsite, SupportEmail, MaintenanceMessage string
	LockoutThreshold, LockoutMinutes                                        int
}

// Update validates, stores and applies the settings.
func (s *SettingsService) Update(ctx context.Context, by uuid.UUID, in SettingsInput) (*SettingsView, error) {
	invalid := func(msg string) error { return fmt.Errorf("%w: %s", domain.ErrInvalidInput, msg) }

	website := strings.TrimSpace(in.BrandWebsite)
	if website != "" {
		u, err := url.Parse(website)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return nil, invalid("website must start with http:// or https://")
		}
	}
	support := strings.TrimSpace(in.SupportEmail)
	if support != "" {
		if a, err := mail.ParseAddress(support); err != nil || a.Address != support {
			return nil, invalid("support email is not a valid address")
		}
	}
	if in.LockoutThreshold != 0 && (in.LockoutThreshold < minLockoutThreshold || in.LockoutThreshold > 20) {
		return nil, invalid("lock after 3 to 20 failed sign-ins")
	}
	if in.LockoutMinutes != 0 && (in.LockoutMinutes < 1 || in.LockoutMinutes > 1440) {
		return nil, invalid("lock for 1 to 1440 minutes")
	}

	values := map[string]*string{}
	put := func(key, value string) {
		if value = strings.TrimSpace(value); value == "" || value == "0" {
			values[key] = nil
			return
		}
		values[key] = &value
	}
	put(setBrandName, in.BrandName)
	put(setBrandTagLine, in.BrandTagLine)
	put(setBrandWebsite, website)
	put(setSupportEmail, support)
	put(setMaintenance, in.MaintenanceMessage)
	put(setLockAfter, strconv.Itoa(in.LockoutThreshold))
	put(setLockMinutes, strconv.Itoa(in.LockoutMinutes))
	if err := s.repo.Save(ctx, values, by); err != nil {
		return nil, err
	}
	return s.Get(ctx)
}
