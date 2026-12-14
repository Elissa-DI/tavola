package domain

import (
	"time"

	"github.com/google/uuid"
)

// GuestStage is where a guest sits in their relationship with the venue. It is
// derived from recency, frequency and spend by ClassifyStage.
type GuestStage string

const (
	StageProspect  GuestStage = "prospect"   // known (opted in) but no recorded visit yet
	StageFirstTime GuestStage = "first_time" // exactly one visit
	StageReturning GuestStage = "returning"  // a few visits, still active
	StageRegular   GuestStage = "regular"    // frequent, active
	StageVIP       GuestStage = "vip"        // high spend
	StageAtRisk    GuestStage = "at_risk"    // was active, now going quiet
	StageChurned   GuestStage = "churned"    // long inactive
)

// Guest is a per-venue guest profile. Guests are captured on explicit opt-in and
// never shared across venues.
type Guest struct {
	BaseEntity
	VenueID          uuid.UUID  `json:"venue_id"`
	Name             string     `json:"name,omitempty"`
	Email            string     `json:"email,omitempty"`
	Phone            string     `json:"phone,omitempty"`
	Birthday         *time.Time `json:"birthday,omitempty"`
	EmailOptIn       bool       `json:"email_opt_in"`
	SMSOptIn         bool       `json:"sms_opt_in"`
	VisitCount       int        `json:"visit_count"`
	TotalSpentCents  int64      `json:"total_spent_cents"`
	PointsBalance    int        `json:"points_balance"`
	Tier             string     `json:"tier,omitempty"`
	Stage            GuestStage `json:"stage"`
	FirstVisitAt     *time.Time `json:"first_visit_at,omitempty"`
	LastVisitAt      *time.Time `json:"last_visit_at,omitempty"`
	WelcomeSentAt    *time.Time `json:"welcome_sent_at,omitempty"`
	WinbackSentAt    *time.Time `json:"winback_sent_at,omitempty"`
	LastBirthdayYear int        `json:"last_birthday_year"`
}

// LifecycleConfig holds the owner-tunable thresholds the stage classifier and
// the journey jobs use. Zero fields fall back to DefaultLifecycleConfig.
type LifecycleConfig struct {
	RegularVisits  int   `json:"regular_visits"`  // visits to count as a regular
	VIPSpendCents  int64 `json:"vip_spend_cents"` // lifetime spend to count as VIP
	AtRiskDays     int   `json:"at_risk_days"`    // inactivity before "at risk"
	ChurnDays      int   `json:"churn_days"`      // inactivity before "churned"
	WinbackDays    int   `json:"winback_days"`    // inactivity that triggers a win-back nudge
	BirthdayWindow int   `json:"birthday_window"` // days around a birthday to send the reward
	WelcomeEnabled bool  `json:"welcome_enabled"` // send a welcome on opt-in
}

// DefaultLifecycleConfig is the starting point before an owner customizes it.
func DefaultLifecycleConfig() LifecycleConfig {
	return LifecycleConfig{
		RegularVisits:  5,
		VIPSpendCents:  50000, // 500.00
		AtRiskDays:     45,
		ChurnDays:      120,
		WinbackDays:    60,
		BirthdayWindow: 7,
		WelcomeEnabled: true,
	}
}

// WithDefaults returns a copy where any zero field is replaced by the default,
// so a partially-specified owner config is still complete and safe to run.
func (c LifecycleConfig) WithDefaults() LifecycleConfig {
	d := DefaultLifecycleConfig()
	if c.RegularVisits <= 0 {
		c.RegularVisits = d.RegularVisits
	}
	if c.VIPSpendCents <= 0 {
		c.VIPSpendCents = d.VIPSpendCents
	}
	if c.AtRiskDays <= 0 {
		c.AtRiskDays = d.AtRiskDays
	}
	if c.ChurnDays <= 0 {
		c.ChurnDays = d.ChurnDays
	}
	if c.WinbackDays <= 0 {
		c.WinbackDays = d.WinbackDays
	}
	if c.BirthdayWindow <= 0 {
		c.BirthdayWindow = d.BirthdayWindow
	}
	return c
}

// ClassifyStage decides a guest's lifecycle stage from their visit count, spend,
// and days since their last visit, against the venue's thresholds. The order of
// the checks is the algorithm:
//
//  1. No visit yet            → prospect
//  2. Inactive beyond churn   → churned        (recency dominates: a lapsed VIP
//  3. Inactive beyond at-risk → at_risk         is still a retention problem)
//  4. Lifetime spend ≥ VIP    → vip
//  5. Visits ≥ regular        → regular
//  6. Exactly one visit       → first_time
//  7. Otherwise               → returning
//
// Recency is checked before value on purpose: a high-value guest who has gone
// quiet must surface as at_risk/churned so win-back can act, not stay "VIP".
func ClassifyStage(visitCount int, totalSpentCents int64, daysSinceLastVisit int, cfg LifecycleConfig) GuestStage {
	cfg = cfg.WithDefaults()
	if visitCount <= 0 {
		return StageProspect
	}
	if daysSinceLastVisit >= cfg.ChurnDays {
		return StageChurned
	}
	if daysSinceLastVisit >= cfg.AtRiskDays {
		return StageAtRisk
	}
	if totalSpentCents >= cfg.VIPSpendCents {
		return StageVIP
	}
	if visitCount >= cfg.RegularVisits {
		return StageRegular
	}
	if visitCount == 1 {
		return StageFirstTime
	}
	return StageReturning
}
