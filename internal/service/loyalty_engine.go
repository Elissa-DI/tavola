package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/Elissa-DI/tavola/internal/domain"
)

var _ InvoicePaidObserver = (*LoyaltyService)(nil)

// InvoicePaid is the accrual hook: when an invoice is fully paid, it finds the
// matching guest (by email, then phone) and, in one transaction, updates their
// stats, earns points and stamps on every active program, recomputes their tier,
// and reclassifies their lifecycle stage. No matching guest = nothing to do.
func (s *LoyaltyService) InvoicePaid(ctx context.Context, venueID uuid.UUID, inv *domain.Invoice) {
	g := s.resolveGuest(ctx, venueID, inv.GuestEmail, inv.GuestPhone)
	if g == nil {
		return
	}
	cfg, _ := s.Settings(ctx, venueID)
	now := time.Now().UTC()

	// Post-commit notifications are collected here so they fire after the Tx.
	type note struct{ subject, body, tmpl string }
	var notes []note

	err := s.tx.WithTx(ctx, func(ctx context.Context) error {
		// 1. Stats: count the visit and the spend.
		g.VisitCount++
		g.TotalSpentCents += inv.TotalCents
		if g.FirstVisitAt == nil {
			g.FirstVisitAt = &now
		}
		g.LastVisitAt = &now

		// 2. Points: earn on every active points program.
		points, err := s.loyalty.ListActiveProgramsByType(ctx, venueID, domain.ProgramPoints)
		if err != nil {
			return err
		}
		for _, p := range points {
			if !p.Live(now) {
				continue
			}
			pc, err := p.PointsConfig()
			if err != nil {
				continue
			}
			earned := pc.EarnedPoints(inv.TotalCents)
			if earned <= 0 {
				continue
			}
			pid := p.ID
			if err := s.loyalty.AppendReward(ctx, &domain.GuestReward{
				ID: uuid.New(), VenueID: venueID, GuestID: g.ID, ProgramID: &pid,
				Kind: domain.RewardPointsEarned, PointsDelta: earned,
				Description: fmt.Sprintf("Earned %d points on %s", earned, inv.Number),
				InvoiceID:   &inv.ID, CreatedAt: now,
			}); err != nil {
				return err
			}
			g.PointsBalance += earned // keep the in-memory copy in step
		}

		// 3. Stamps: advance each active stamp card; grant + reset on completion.
		stamps, err := s.loyalty.ListActiveProgramsByType(ctx, venueID, domain.ProgramStamp)
		if err != nil {
			return err
		}
		for _, p := range stamps {
			if !p.Live(now) {
				continue
			}
			sc, err := p.StampConfig()
			if err != nil || sc.Threshold <= 0 {
				continue
			}
			pid := p.ID
			counter, err := s.loyalty.GetProgress(ctx, g.ID, p.ID)
			if err != nil {
				return err
			}
			counter++
			if err := s.loyalty.AppendReward(ctx, &domain.GuestReward{
				ID: uuid.New(), VenueID: venueID, GuestID: g.ID, ProgramID: &pid,
				Kind: domain.RewardStamp, Description: fmt.Sprintf("Stamp %d/%d on %s", min(counter, sc.Threshold), sc.Threshold, p.Name),
				InvoiceID: &inv.ID, CreatedAt: now,
			}); err != nil {
				return err
			}
			if counter >= sc.Threshold {
				counter -= sc.Threshold // carry the remainder
				if err := s.loyalty.AppendReward(ctx, &domain.GuestReward{
					ID: uuid.New(), VenueID: venueID, GuestID: g.ID, ProgramID: &pid,
					Kind: domain.RewardGranted, Description: firstNonEmpty(sc.RewardDescription, "Stamp card reward"),
					InvoiceID: &inv.ID, CreatedAt: now,
				}); err != nil {
					return err
				}
				notes = append(notes, note{
					subject: "You've earned a reward!",
					body:    fmt.Sprintf("Your %s is complete — %s is yours. Enjoy!", p.Name, firstNonEmpty(sc.RewardDescription, "your reward")),
					tmpl:    "loyalty_stamp_reward",
				})
			}
			if err := s.loyalty.SetProgress(ctx, venueID, g.ID, p.ID, counter); err != nil {
				return err
			}
		}

		// 4. Tier: recompute from lifetime spend/visits against the tier ladder.
		tiers, err := s.loyalty.ListActiveProgramsByType(ctx, venueID, domain.ProgramTier)
		if err != nil {
			return err
		}
		for _, p := range tiers {
			if !p.Live(now) {
				continue
			}
			tc, err := p.TierConfig()
			if err != nil {
				continue
			}
			best, ok := tc.BestTier(g.TotalSpentCents, g.VisitCount)
			newTier := ""
			if ok {
				newTier = best.Name
			}
			if newTier != g.Tier {
				prev := g.Tier
				g.Tier = newTier
				pid := p.ID
				if err := s.loyalty.AppendReward(ctx, &domain.GuestReward{
					ID: uuid.New(), VenueID: venueID, GuestID: g.ID, ProgramID: &pid,
					Kind: domain.RewardTierChanged, Description: fmt.Sprintf("Tier %q → %q", prev, newTier),
					CreatedAt: now,
				}); err != nil {
					return err
				}
				if newTier != "" && isUpgrade(tc, prev, newTier) {
					notes = append(notes, note{
						subject: fmt.Sprintf("You're now %s!", newTier),
						body:    fmt.Sprintf("Congratulations — you've reached our %s tier. Thank you for your loyalty!", newTier),
						tmpl:    "loyalty_tier_up",
					})
				}
			}
			break // one tier program governs the tier
		}

		// 5. Stage: reclassify from the fresh stats.
		g.Stage = domain.ClassifyStage(g.VisitCount, g.TotalSpentCents, 0, cfg)
		return s.guests.Update(ctx, g)
	})
	if err != nil {
		log.Warn().Err(err).Str("guest", g.ID.String()).Msg("loyalty: accrual failed")
		return
	}
	for _, n := range notes {
		s.notifyGuest(ctx, venueID, g, n.subject, n.body, s.mail.Heading(n.subject)+s.mail.Paragraph(n.body), n.tmpl, nil)
	}
}

// isUpgrade reports whether moving from prev to next raises the guest's tier
// (so only promotions, not demotions, are celebrated).
func isUpgrade(tc domain.TierConfig, prev, next string) bool {
	rank := func(name string) int64 {
		for _, t := range tc.Tiers {
			if t.Name == name {
				if tc.Basis == "visits" {
					return int64(t.MinVisits)
				}
				return t.MinCents
			}
		}
		return -1
	}
	return rank(next) > rank(prev)
}

// resolveGuest finds a guest by email, then phone, within the venue.
func (s *LoyaltyService) resolveGuest(ctx context.Context, venueID uuid.UUID, email, phone string) *domain.Guest {
	if e := strings.TrimSpace(email); e != "" {
		if g, err := s.guests.GetByEmail(ctx, venueID, e); err == nil {
			return g
		}
	}
	if p := strings.TrimSpace(phone); p != "" {
		if g, err := s.guests.GetByPhone(ctx, venueID, p); err == nil {
			return g
		}
	}
	return nil
}

// --- promotions applied to invoices ---

// ApplyResult reports the outcome of applying a discount to an invoice.
type ApplyResult struct {
	Invoice       *domain.Invoice `json:"invoice"`
	DiscountName  string          `json:"discount_name"`
	DiscountCents int64           `json:"discount_cents"`
}

// ApplyPromotion validates a coupon code and applies its discount to an unpaid
// invoice, recording the redemption and enforcing usage and per-guest caps.
func (s *LoyaltyService) ApplyPromotion(ctx context.Context, venueID, invoiceID uuid.UUID, code string, guestID *uuid.UUID) (*ApplyResult, error) {
	promo, err := s.loyalty.GetPromotionByCode(ctx, venueID, code)
	if err != nil {
		return nil, fmt.Errorf("%w: unknown or inactive code", domain.ErrInvalidInput)
	}
	return s.discountInTx(ctx, func(ctx context.Context) (*ApplyResult, error) {
		return s.applyPromotionRow(ctx, venueID, invoiceID, promo, guestID)
	})
}

// discountInTx keeps the invoice locked from reading it to writing the discount,
// so a payment taken at the same moment cannot be overwritten.
func (s *LoyaltyService) discountInTx(ctx context.Context, apply func(context.Context) (*ApplyResult, error)) (*ApplyResult, error) {
	var out *ApplyResult
	err := s.tx.WithTx(ctx, func(ctx context.Context) error {
		var err error
		out, err = apply(ctx)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ApplyBestDiscount applies the single best eligible automatic promotion (and
// the guest's tier discount, if any) to an unpaid invoice — never stacking, so
// the guest always gets the largest applicable discount, once.
func (s *LoyaltyService) ApplyBestDiscount(ctx context.Context, venueID, invoiceID uuid.UUID, guestID *uuid.UUID) (*ApplyResult, error) {
	return s.discountInTx(ctx, func(ctx context.Context) (*ApplyResult, error) {
		return s.applyBestDiscount(ctx, venueID, invoiceID, guestID)
	})
}

func (s *LoyaltyService) applyBestDiscount(ctx context.Context, venueID, invoiceID uuid.UUID, guestID *uuid.UUID) (*ApplyResult, error) {
	inv, err := s.invoices.LockInvoice(ctx, venueID, invoiceID)
	if err != nil {
		return nil, err
	}
	if !inv.Status.Payable() || inv.AmountPaidCents > 0 {
		return nil, fmt.Errorf("%w: discounts must be applied before payment", domain.ErrInvalidInput)
	}
	now := time.Now().UTC()
	autos, err := s.loyalty.ListAutoPromotions(ctx, venueID)
	if err != nil {
		return nil, err
	}
	var bestPromo *domain.Promotion
	var bestDiscount int64
	for i := range autos {
		p := autos[i]
		if !p.Live(now) {
			continue
		}
		if d := p.DiscountFor(inv.SubtotalCents); d > bestDiscount {
			bestDiscount, bestPromo = d, &autos[i]
		}
	}
	// A guest's tier may grant a larger discount than any promo.
	tierName, tierDiscount := s.tierDiscount(ctx, venueID, guestID, inv.SubtotalCents, now)
	if tierDiscount > bestDiscount {
		return s.setDiscount(ctx, inv, tierDiscount, "Tier: "+tierName, nil, guestID)
	}
	if bestPromo == nil || bestDiscount <= 0 {
		return &ApplyResult{Invoice: inv, DiscountCents: 0}, nil
	}
	return s.applyPromotionRow(ctx, venueID, invoiceID, bestPromo, guestID)
}

// tierDiscount returns the guest's current tier name and the discount it yields
// on the subtotal, or ("",0) if the guest has no discounting tier.
func (s *LoyaltyService) tierDiscount(ctx context.Context, venueID uuid.UUID, guestID *uuid.UUID, subtotal int64, now time.Time) (string, int64) {
	if guestID == nil {
		return "", 0
	}
	g, err := s.guests.GetByID(ctx, venueID, *guestID)
	if err != nil || g.Tier == "" {
		return "", 0
	}
	tiers, err := s.loyalty.ListActiveProgramsByType(ctx, venueID, domain.ProgramTier)
	if err != nil {
		return "", 0
	}
	for _, p := range tiers {
		if !p.Live(now) {
			continue
		}
		tc, err := p.TierConfig()
		if err != nil {
			continue
		}
		for _, t := range tc.Tiers {
			if t.Name == g.Tier && t.DiscountBps > 0 {
				d := subtotal * int64(t.DiscountBps) / 10000
				if d > subtotal {
					d = subtotal
				}
				return t.Name, d
			}
		}
	}
	return "", 0
}

// applyPromotionRow validates and applies a specific promotion to an invoice.
func (s *LoyaltyService) applyPromotionRow(ctx context.Context, venueID, invoiceID uuid.UUID, promo *domain.Promotion, guestID *uuid.UUID) (*ApplyResult, error) {
	inv, err := s.invoices.LockInvoice(ctx, venueID, invoiceID)
	if err != nil {
		return nil, err
	}
	if !inv.Status.Payable() || inv.AmountPaidCents > 0 {
		return nil, fmt.Errorf("%w: discounts must be applied before payment", domain.ErrInvalidInput)
	}
	now := time.Now().UTC()
	if !promo.Live(now) {
		return nil, fmt.Errorf("%w: promotion is not currently active", domain.ErrInvalidInput)
	}
	if guestID != nil && promo.PerGuestLimit > 0 {
		used, err := s.loyalty.CountRedemptionsForGuest(ctx, promo.ID, *guestID)
		if err != nil {
			return nil, err
		}
		if used >= promo.PerGuestLimit {
			return nil, fmt.Errorf("%w: this guest has already used this promotion", domain.ErrInvalidInput)
		}
	}
	discount := promo.DiscountFor(inv.SubtotalCents)
	if discount <= 0 {
		return nil, fmt.Errorf("%w: the minimum spend for this promotion is not met", domain.ErrInvalidInput)
	}
	return s.setDiscount(ctx, inv, discount, promo.Name, promo, guestID)
}

// setDiscount writes the discount onto the invoice (and records a redemption for
// a real promotion) in one transaction, then returns the refreshed invoice.
func (s *LoyaltyService) setDiscount(ctx context.Context, inv *domain.Invoice, discount int64, name string, promo *domain.Promotion, guestID *uuid.UUID) (*ApplyResult, error) {
	cap := inv.SubtotalCents + inv.TaxCents + inv.TipCents
	inv.DiscountCents += discount
	if inv.DiscountCents > cap {
		inv.DiscountCents = cap
	}
	inv.ComputeTotal()
	now := time.Now().UTC()
	err := s.tx.WithTx(ctx, func(ctx context.Context) error {
		if err := s.invoices.UpdateInvoice(ctx, inv); err != nil {
			return err
		}
		if promo != nil {
			if err := s.loyalty.RecordRedemption(ctx, &domain.PromotionRedemption{
				ID: uuid.New(), VenueID: inv.VenueID, PromotionID: promo.ID, GuestID: guestID,
				InvoiceID: &inv.ID, AmountCents: discount, CreatedAt: now,
			}); err != nil {
				return err
			}
			if guestID != nil {
				// program_id references loyalty_programs, not promotions, so the
				// promotion id goes in metadata instead of program_id.
				if err := s.loyalty.AppendReward(ctx, &domain.GuestReward{
					ID: uuid.New(), VenueID: inv.VenueID, GuestID: *guestID, Kind: domain.RewardPromotion,
					Description: "Applied promotion " + promo.Name, InvoiceID: &inv.ID,
					Metadata:  map[string]any{"promotion_id": promo.ID.String(), "discount_cents": discount},
					CreatedAt: now,
				}); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	fresh, err := s.invoices.GetInvoice(ctx, inv.VenueID, inv.ID)
	if err != nil {
		return nil, err
	}
	return &ApplyResult{Invoice: fresh, DiscountName: name, DiscountCents: discount}, nil
}

// --- points redemption ---

// RedeemResult is the outcome of redeeming points for a reward.
type RedeemResult struct {
	Guest     *domain.Guest     `json:"guest"`
	Promotion *domain.Promotion `json:"promotion"` // a single-use code worth the reward
	Redeemed  int               `json:"redeemed_points"`
}

// RedeemPoints converts a guest's points into a single-use discount code worth
// the program's redemption value. It deducts the points atomically and will not
// let a balance go negative.
func (s *LoyaltyService) RedeemPoints(ctx context.Context, venueID, guestID, programID uuid.UUID) (*RedeemResult, error) {
	g, err := s.guests.GetByID(ctx, venueID, guestID)
	if err != nil {
		return nil, err
	}
	p, err := s.loyalty.GetProgram(ctx, venueID, programID)
	if err != nil {
		return nil, err
	}
	if p.Type != domain.ProgramPoints {
		return nil, fmt.Errorf("%w: program is not a points program", domain.ErrInvalidInput)
	}
	pc, err := p.PointsConfig()
	if err != nil {
		return nil, err
	}
	if pc.RedeemPoints <= 0 || pc.RedeemValueCents <= 0 {
		return nil, fmt.Errorf("%w: this program has no redemption configured", domain.ErrInvalidInput)
	}
	if g.PointsBalance < pc.RedeemPoints {
		return nil, fmt.Errorf("%w: not enough points (have %d, need %d)", domain.ErrInvalidInput, g.PointsBalance, pc.RedeemPoints)
	}
	now := time.Now().UTC()
	code := "PTS-" + strings.ToUpper(uuid.NewString()[:8])
	promo := &domain.Promotion{
		BaseEntity: domain.BaseEntity{ID: uuid.New(), CreatedAt: now, UpdatedAt: now},
		VenueID:    venueID, Name: fmt.Sprintf("Points reward (%d pts)", pc.RedeemPoints), Code: code,
		Kind: domain.PromoAmount, AmountCents: pc.RedeemValueCents, Active: true, AutoApply: false,
		UsageLimit: 1, PerGuestLimit: 1,
	}
	pid := p.ID
	err = s.tx.WithTx(ctx, func(ctx context.Context) error {
		if err := s.loyalty.CreatePromotion(ctx, promo); err != nil {
			return err
		}
		return s.loyalty.AppendReward(ctx, &domain.GuestReward{
			ID: uuid.New(), VenueID: venueID, GuestID: g.ID, ProgramID: &pid,
			Kind: domain.RewardPointsRedeemed, PointsDelta: -pc.RedeemPoints,
			Description: fmt.Sprintf("Redeemed %d points for code %s", pc.RedeemPoints, code),
			CreatedAt:   now,
		})
	})
	if err != nil {
		return nil, err
	}
	fresh, _ := s.guests.GetByID(ctx, venueID, guestID)
	return &RedeemResult{Guest: fresh, Promotion: promo, Redeemed: pc.RedeemPoints}, nil
}

// --- lifecycle jobs (scheduler-driven, across all venues) ---

// RefreshStages recomputes every guest's lifecycle stage against their venue's
// settings. Run nightly: recency changes stages even when nothing else happens.
func (s *LoyaltyService) RefreshStages(ctx context.Context) (int, error) {
	guests, err := s.guests.ListForStageRefresh(ctx)
	if err != nil {
		return 0, err
	}
	cache := map[uuid.UUID]domain.LifecycleConfig{}
	now := time.Now().UTC()
	changed := 0
	for i := range guests {
		g := guests[i]
		cfg := s.cachedSettings(ctx, cache, g.VenueID)
		stage := domain.ClassifyStage(g.VisitCount, g.TotalSpentCents, daysSince(g.LastVisitAt, now), cfg)
		if stage == g.Stage {
			continue
		}
		g.Stage = stage
		if err := s.guests.Update(ctx, &g); err != nil {
			log.Warn().Err(err).Str("guest", g.ID.String()).Msg("loyalty: stage update failed")
			continue
		}
		changed++
	}
	return changed, nil
}

// RunWinback nudges guests who have gone quiet past their venue's win-back
// threshold and haven't been nudged since their last visit. Returns the count sent.
func (s *LoyaltyService) RunWinback(ctx context.Context) (int, error) {
	guests, err := s.guests.ListForStageRefresh(ctx)
	if err != nil {
		return 0, err
	}
	cache := map[uuid.UUID]domain.LifecycleConfig{}
	now := time.Now().UTC()
	sent := 0
	for i := range guests {
		g := guests[i]
		if (!g.EmailOptIn && !g.SMSOptIn) || g.LastVisitAt == nil {
			continue
		}
		cfg := s.cachedSettings(ctx, cache, g.VenueID)
		if daysSince(g.LastVisitAt, now) < cfg.WinbackDays {
			continue
		}
		// Don't re-nudge unless they've visited since the last nudge.
		if g.WinbackSentAt != nil && g.WinbackSentAt.After(*g.LastVisitAt) {
			continue
		}
		name := s.venueName(ctx, g.VenueID)
		body := fmt.Sprintf("We miss you at %s! It's been a while — come back for something special.", name)
		s.notifyGuest(ctx, g.VenueID, &g, "We miss you", body,
			s.mail.Heading("We miss you!")+s.mail.Paragraph(body), "loyalty_winback", nil)
		g.WinbackSentAt = &now
		if err := s.guests.Update(ctx, &g); err == nil {
			sent++
		}
	}
	return sent, nil
}

// RunBirthdayRewards grants and announces the birthday reward to guests whose
// birthday is today, once per year, when their venue has an active birthday
// program. Returns the count rewarded.
func (s *LoyaltyService) RunBirthdayRewards(ctx context.Context) (int, error) {
	now := time.Now().UTC()
	guests, err := s.guests.ListWithBirthday(ctx, int(now.Month()), now.Day())
	if err != nil {
		return 0, err
	}
	rewarded := 0
	for i := range guests {
		g := guests[i]
		if g.LastBirthdayYear >= now.Year() {
			continue
		}
		programs, err := s.loyalty.ListActiveProgramsByType(ctx, g.VenueID, domain.ProgramBirthday)
		if err != nil || len(programs) == 0 {
			continue
		}
		prog := programs[0]
		if !prog.Live(now) {
			continue
		}
		bc, _ := prog.BirthdayConfig()
		reward := firstNonEmpty(bc.RewardDescription, "a birthday treat")
		pid := prog.ID
		err = s.tx.WithTx(ctx, func(ctx context.Context) error {
			if err := s.loyalty.AppendReward(ctx, &domain.GuestReward{
				ID: uuid.New(), VenueID: g.VenueID, GuestID: g.ID, ProgramID: &pid,
				Kind: domain.RewardGranted, Description: "Birthday reward: " + reward, CreatedAt: now,
			}); err != nil {
				return err
			}
			g.LastBirthdayYear = now.Year()
			return s.guests.Update(ctx, &g)
		})
		if err != nil {
			log.Warn().Err(err).Str("guest", g.ID.String()).Msg("loyalty: birthday grant failed")
			continue
		}
		name := s.venueName(ctx, g.VenueID)
		body := fmt.Sprintf("Happy birthday from %s! Enjoy %s on us.", name, reward)
		s.notifyGuest(ctx, g.VenueID, &g, "Happy birthday!", body,
			s.mail.Heading("Happy birthday!")+s.mail.Paragraph(body), "loyalty_birthday", nil)
		rewarded++
	}
	return rewarded, nil
}

func (s *LoyaltyService) cachedSettings(ctx context.Context, cache map[uuid.UUID]domain.LifecycleConfig, venueID uuid.UUID) domain.LifecycleConfig {
	if c, ok := cache[venueID]; ok {
		return c
	}
	c, _ := s.Settings(ctx, venueID)
	cache[venueID] = c
	return c
}

// daysSince returns whole days between t and now (0 when t is nil).
func daysSince(t *time.Time, now time.Time) int {
	if t == nil {
		return 0
	}
	return int(now.Sub(*t).Hours() / 24)
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
