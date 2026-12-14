package domain

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// ProgramType is the kind of loyalty program. The owner creates program
// instances of these types and tunes each via its Config.
type ProgramType string

const (
	ProgramPoints    ProgramType = "points"     // earn points on spend/visits
	ProgramStamp     ProgramType = "stamp"      // buy N, get a reward (punch card)
	ProgramTier      ProgramType = "tier"       // spend/visit tiers with perks
	ProgramBirthday  ProgramType = "birthday"   // automatic birthday reward
	ProgramWelcome   ProgramType = "welcome"    // treat on opt-in
	ProgramReferral  ProgramType = "referral"   // reward for referrals
	ProgramHappyHour ProgramType = "happy_hour" // recurring time-window discount
	ProgramOccasion  ProgramType = "occasion"   // manual date-range campaign
)

// ValidProgramType reports whether t is a known program type.
func ValidProgramType(t ProgramType) bool {
	switch t {
	case ProgramPoints, ProgramStamp, ProgramTier, ProgramBirthday,
		ProgramWelcome, ProgramReferral, ProgramHappyHour, ProgramOccasion:
		return true
	default:
		return false
	}
}

// LoyaltyProgram is an owner-configured program. Config carries the type's knobs
// so an owner encodes their own rules without any code change.
type LoyaltyProgram struct {
	BaseEntity
	VenueID     uuid.UUID       `json:"venue_id"`
	Type        ProgramType     `json:"type"`
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Active      bool            `json:"active"`
	Config      json.RawMessage `json:"config"`
	StartsAt    *time.Time      `json:"starts_at,omitempty"`
	EndsAt      *time.Time      `json:"ends_at,omitempty"`
}

// Live reports whether the program is active and within its optional schedule.
func (p LoyaltyProgram) Live(now time.Time) bool {
	if !p.Active {
		return false
	}
	if p.StartsAt != nil && now.Before(*p.StartsAt) {
		return false
	}
	if p.EndsAt != nil && now.After(*p.EndsAt) {
		return false
	}
	return true
}

// --- typed configs ---

// PointsConfig tunes a points program.
//
//	EarnBasis "spend": points = (amount / UnitCents) * PointsPerUnit  (floored)
//	EarnBasis "visit": points = PointsPerUnit per paid invoice
//
// Redemption: RedeemPoints points convert into a RedeemValueCents credit.
type PointsConfig struct {
	EarnBasis        string `json:"earn_basis"` // "spend" | "visit"
	PointsPerUnit    int    `json:"points_per_unit"`
	UnitCents        int64  `json:"unit_cents"` // spend basis: the currency unit per point block
	RedeemPoints     int    `json:"redeem_points"`
	RedeemValueCents int64  `json:"redeem_value_cents"`
}

// EarnedPoints computes points earned for a paid amount under this config.
func (c PointsConfig) EarnedPoints(amountCents int64) int {
	if c.PointsPerUnit <= 0 {
		return 0
	}
	switch c.EarnBasis {
	case "visit":
		return c.PointsPerUnit
	default: // "spend"
		unit := c.UnitCents
		if unit <= 0 {
			unit = 100 // default: per one currency unit
		}
		if amountCents <= 0 {
			return 0
		}
		return int(amountCents/unit) * c.PointsPerUnit
	}
}

// StampConfig tunes a punch card: Threshold qualifying events earn the reward.
type StampConfig struct {
	Threshold         int    `json:"threshold"`
	RewardDescription string `json:"reward_description"`
	RewardValueCents  int64  `json:"reward_value_cents"` // optional: issue a credit on completion
}

// TierConfig tunes spend/visit tiers evaluated over a rolling window.
type TierConfig struct {
	Basis      string `json:"basis"`       // "spend" | "visits"
	PeriodDays int    `json:"period_days"` // rolling window (0 = lifetime)
	Tiers      []Tier `json:"tiers"`
}

// Tier is one rung: reached when the basis metric meets Min, granting DiscountBps.
type Tier struct {
	Name        string `json:"name"`
	MinCents    int64  `json:"min_cents"`    // threshold when basis is "spend"
	MinVisits   int    `json:"min_visits"`   // threshold when basis is "visits"
	DiscountBps int    `json:"discount_bps"` // auto discount granted at this tier
}

// BirthdayConfig tunes the automatic birthday reward.
type BirthdayConfig struct {
	RewardDescription string `json:"reward_description"`
	RewardValueCents  int64  `json:"reward_value_cents"`
}

// Decode helpers return the typed config for a program, defaulting on empty JSON.

func (p LoyaltyProgram) PointsConfig() (PointsConfig, error) {
	var c PointsConfig
	return c, decodeConfig(p.Config, &c)
}
func (p LoyaltyProgram) StampConfig() (StampConfig, error) {
	var c StampConfig
	return c, decodeConfig(p.Config, &c)
}
func (p LoyaltyProgram) TierConfig() (TierConfig, error) {
	var c TierConfig
	return c, decodeConfig(p.Config, &c)
}
func (p LoyaltyProgram) BirthdayConfig() (BirthdayConfig, error) {
	var c BirthdayConfig
	return c, decodeConfig(p.Config, &c)
}

func decodeConfig(raw json.RawMessage, dst any) error {
	if len(raw) == 0 {
		return nil
	}
	return json.Unmarshal(raw, dst)
}

// BestTier returns the highest tier whose threshold the metric meets, or false
// if none is reached. tiers need not be pre-sorted.
func (c TierConfig) BestTier(spentCents int64, visits int) (Tier, bool) {
	var best Tier
	found := false
	for _, t := range c.Tiers {
		meets := false
		if c.Basis == "visits" {
			meets = visits >= t.MinVisits
		} else {
			meets = spentCents >= t.MinCents
		}
		if !meets {
			continue
		}
		// "highest" = the most demanding threshold met.
		if !found || betterTier(t, best, c.Basis) {
			best, found = t, true
		}
	}
	return best, found
}

func betterTier(a, b Tier, basis string) bool {
	if basis == "visits" {
		return a.MinVisits > b.MinVisits
	}
	return a.MinCents > b.MinCents
}

// --- promotions (discounts) ---

// PromotionKind is how a promotion reduces a bill.
type PromotionKind string

const (
	PromoPercent PromotionKind = "percent" // percent off the subtotal, with an optional cap
	PromoAmount  PromotionKind = "amount"  // a fixed amount off
)

// ValidPromotionKind reports whether k is a known kind.
func ValidPromotionKind(k PromotionKind) bool {
	return k == PromoPercent || k == PromoAmount
}

// Promotion is an owner-configured discount, applied to an invoice subtotal.
type Promotion struct {
	BaseEntity
	VenueID          uuid.UUID     `json:"venue_id"`
	Name             string        `json:"name"`
	Code             string        `json:"code,omitempty"` // "" = automatic
	Kind             PromotionKind `json:"kind"`
	PercentBps       int           `json:"percent_bps"`
	AmountCents      int64         `json:"amount_cents"`
	MinSpendCents    int64         `json:"min_spend_cents"`
	MaxDiscountCents int64         `json:"max_discount_cents"` // 0 = uncapped
	Active           bool          `json:"active"`
	AutoApply        bool          `json:"auto_apply"`
	UsageLimit       int           `json:"usage_limit"`     // 0 = unlimited
	PerGuestLimit    int           `json:"per_guest_limit"` // 0 = unlimited
	UsedCount        int           `json:"used_count"`
	StartsAt         *time.Time    `json:"starts_at,omitempty"`
	EndsAt           *time.Time    `json:"ends_at,omitempty"`
}

// Live reports whether the promotion is active, in-window, and under its total cap.
func (p Promotion) Live(now time.Time) bool {
	if !p.Active {
		return false
	}
	if p.StartsAt != nil && now.Before(*p.StartsAt) {
		return false
	}
	if p.EndsAt != nil && now.After(*p.EndsAt) {
		return false
	}
	if p.UsageLimit > 0 && p.UsedCount >= p.UsageLimit {
		return false
	}
	return true
}

// DiscountFor computes the discount this promotion yields on a subtotal. It
// returns 0 when the minimum spend is not met. A percent discount is capped by
// MaxDiscountCents (when set); no discount ever exceeds the subtotal.
func (p Promotion) DiscountFor(subtotalCents int64) int64 {
	if subtotalCents <= 0 || subtotalCents < p.MinSpendCents {
		return 0
	}
	var d int64
	switch p.Kind {
	case PromoPercent:
		d = subtotalCents * int64(p.PercentBps) / 10000
		if p.MaxDiscountCents > 0 && d > p.MaxDiscountCents {
			d = p.MaxDiscountCents
		}
	case PromoAmount:
		d = p.AmountCents
	}
	if d > subtotalCents {
		d = subtotalCents
	}
	if d < 0 {
		d = 0
	}
	return d
}

// PromotionRedemption records one application of a promotion, for enforcing
// total and per-guest usage caps.
type PromotionRedemption struct {
	ID          uuid.UUID  `json:"id"`
	VenueID     uuid.UUID  `json:"venue_id"`
	PromotionID uuid.UUID  `json:"promotion_id"`
	GuestID     *uuid.UUID `json:"guest_id,omitempty"`
	InvoiceID   *uuid.UUID `json:"invoice_id,omitempty"`
	AmountCents int64      `json:"amount_cents"`
	CreatedAt   time.Time  `json:"created_at"`
}

// --- rewards ledger ---

// RewardKind labels an entry in the guest rewards ledger.
type RewardKind string

const (
	RewardPointsEarned   RewardKind = "points_earned"
	RewardPointsRedeemed RewardKind = "points_redeemed"
	RewardStamp          RewardKind = "stamp"
	RewardGranted        RewardKind = "reward_granted"
	RewardTierChanged    RewardKind = "tier_changed"
	RewardPromotion      RewardKind = "promotion"
)

// GuestReward is one append-only entry in the loyalty ledger. The guest's
// points_balance is the running sum of PointsDelta.
type GuestReward struct {
	ID          uuid.UUID      `json:"id"`
	VenueID     uuid.UUID      `json:"venue_id"`
	GuestID     uuid.UUID      `json:"guest_id"`
	ProgramID   *uuid.UUID     `json:"program_id,omitempty"`
	Kind        RewardKind     `json:"kind"`
	PointsDelta int            `json:"points_delta"`
	Description string         `json:"description,omitempty"`
	InvoiceID   *uuid.UUID     `json:"invoice_id,omitempty"`
	Metadata    map[string]any `json:"metadata,omitempty"`
	CreatedAt   time.Time      `json:"created_at"`
}
