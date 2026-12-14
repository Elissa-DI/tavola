package postgres

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// LoyaltyRepo is the Postgres implementation of repository.LoyaltyRepository.
type LoyaltyRepo struct{ *Store }

// NewLoyaltyRepo constructs a LoyaltyRepo.
func NewLoyaltyRepo(s *Store) *LoyaltyRepo { return &LoyaltyRepo{s} }

var _ repository.LoyaltyRepository = (*LoyaltyRepo)(nil)

// --- programs ---

const programCols = `id, venue_id, type, name, description, active, config, starts_at, ends_at,
	created_at, updated_at, deleted_at`

func scanProgram(s scanner) (*domain.LoyaltyProgram, error) {
	var p domain.LoyaltyProgram
	var cfg []byte
	err := s.Scan(&p.ID, &p.VenueID, &p.Type, &p.Name, &p.Description, &p.Active, &cfg,
		&p.StartsAt, &p.EndsAt, &p.CreatedAt, &p.UpdatedAt, &p.DeletedAt)
	if err != nil {
		return nil, err
	}
	p.Config = json.RawMessage(cfg)
	return &p, nil
}

func (r *LoyaltyRepo) CreateProgram(ctx context.Context, p *domain.LoyaltyProgram) error {
	cfg := []byte(p.Config)
	if len(cfg) == 0 {
		cfg = []byte("{}")
	}
	_, err := r.q(ctx).Exec(ctx, `
		INSERT INTO loyalty_programs (id, venue_id, type, name, description, active, config, starts_at, ends_at,
			created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		p.ID, p.VenueID, p.Type, p.Name, p.Description, p.Active, cfg, p.StartsAt, p.EndsAt,
		p.CreatedAt, p.UpdatedAt)
	return err
}

func (r *LoyaltyRepo) GetProgram(ctx context.Context, venueID, id uuid.UUID) (*domain.LoyaltyProgram, error) {
	p, err := scanProgram(r.q(ctx).QueryRow(ctx,
		`SELECT `+programCols+` FROM loyalty_programs WHERE venue_id=$1 AND id=$2 AND deleted_at IS NULL`, venueID, id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return p, nil
}

func (r *LoyaltyRepo) ListPrograms(ctx context.Context, venueID uuid.UUID) ([]domain.LoyaltyProgram, error) {
	return r.programs(ctx, `WHERE venue_id=$1 AND deleted_at IS NULL ORDER BY created_at`, venueID)
}

func (r *LoyaltyRepo) ListActiveProgramsByType(ctx context.Context, venueID uuid.UUID, t domain.ProgramType) ([]domain.LoyaltyProgram, error) {
	return r.programs(ctx,
		`WHERE venue_id=$1 AND type=$2 AND active AND deleted_at IS NULL ORDER BY created_at`, venueID, string(t))
}

func (r *LoyaltyRepo) programs(ctx context.Context, where string, args ...any) ([]domain.LoyaltyProgram, error) {
	rows, err := r.q(ctx).Query(ctx, `SELECT `+programCols+` FROM loyalty_programs `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.LoyaltyProgram{}
	for rows.Next() {
		p, err := scanProgram(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

func (r *LoyaltyRepo) UpdateProgram(ctx context.Context, p *domain.LoyaltyProgram) error {
	cfg := []byte(p.Config)
	if len(cfg) == 0 {
		cfg = []byte("{}")
	}
	ct, err := r.q(ctx).Exec(ctx, `
		UPDATE loyalty_programs SET name=$3, description=$4, active=$5, config=$6, starts_at=$7, ends_at=$8,
			updated_at=now()
		WHERE venue_id=$1 AND id=$2 AND deleted_at IS NULL`,
		p.VenueID, p.ID, p.Name, p.Description, p.Active, cfg, p.StartsAt, p.EndsAt)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *LoyaltyRepo) SoftDeleteProgram(ctx context.Context, venueID, id uuid.UUID) error {
	ct, err := r.q(ctx).Exec(ctx,
		`UPDATE loyalty_programs SET deleted_at=now(), updated_at=now() WHERE venue_id=$1 AND id=$2 AND deleted_at IS NULL`,
		venueID, id)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// --- promotions ---

const promoCols = `id, venue_id, name, code, kind, percent_bps, amount_cents, min_spend_cents,
	max_discount_cents, active, auto_apply, usage_limit, per_guest_limit, used_count, starts_at, ends_at,
	created_at, updated_at, deleted_at`

func scanPromo(s scanner) (*domain.Promotion, error) {
	var p domain.Promotion
	err := s.Scan(&p.ID, &p.VenueID, &p.Name, &p.Code, &p.Kind, &p.PercentBps, &p.AmountCents,
		&p.MinSpendCents, &p.MaxDiscountCents, &p.Active, &p.AutoApply, &p.UsageLimit, &p.PerGuestLimit,
		&p.UsedCount, &p.StartsAt, &p.EndsAt, &p.CreatedAt, &p.UpdatedAt, &p.DeletedAt)
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func (r *LoyaltyRepo) CreatePromotion(ctx context.Context, p *domain.Promotion) error {
	_, err := r.q(ctx).Exec(ctx, `
		INSERT INTO promotions (id, venue_id, name, code, kind, percent_bps, amount_cents, min_spend_cents,
			max_discount_cents, active, auto_apply, usage_limit, per_guest_limit, starts_at, ends_at,
			created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)`,
		p.ID, p.VenueID, p.Name, p.Code, p.Kind, p.PercentBps, p.AmountCents, p.MinSpendCents,
		p.MaxDiscountCents, p.Active, p.AutoApply, p.UsageLimit, p.PerGuestLimit, p.StartsAt, p.EndsAt,
		p.CreatedAt, p.UpdatedAt)
	if err != nil && isUnique(err) {
		return domain.ErrConflict
	}
	return err
}

func (r *LoyaltyRepo) GetPromotion(ctx context.Context, venueID, id uuid.UUID) (*domain.Promotion, error) {
	return r.onePromo(ctx, `WHERE venue_id=$1 AND id=$2 AND deleted_at IS NULL`, venueID, id)
}

func (r *LoyaltyRepo) GetPromotionByCode(ctx context.Context, venueID uuid.UUID, code string) (*domain.Promotion, error) {
	return r.onePromo(ctx, `WHERE venue_id=$1 AND lower(code)=lower($2) AND code<>'' AND deleted_at IS NULL`, venueID, code)
}

func (r *LoyaltyRepo) onePromo(ctx context.Context, where string, args ...any) (*domain.Promotion, error) {
	p, err := scanPromo(r.q(ctx).QueryRow(ctx, `SELECT `+promoCols+` FROM promotions `+where, args...))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return p, nil
}

func (r *LoyaltyRepo) ListPromotions(ctx context.Context, venueID uuid.UUID) ([]domain.Promotion, error) {
	return r.promos(ctx, `WHERE venue_id=$1 AND deleted_at IS NULL ORDER BY created_at`, venueID)
}

func (r *LoyaltyRepo) ListAutoPromotions(ctx context.Context, venueID uuid.UUID) ([]domain.Promotion, error) {
	return r.promos(ctx, `WHERE venue_id=$1 AND auto_apply AND active AND deleted_at IS NULL ORDER BY created_at`, venueID)
}

func (r *LoyaltyRepo) promos(ctx context.Context, where string, args ...any) ([]domain.Promotion, error) {
	rows, err := r.q(ctx).Query(ctx, `SELECT `+promoCols+` FROM promotions `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Promotion{}
	for rows.Next() {
		p, err := scanPromo(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

func (r *LoyaltyRepo) UpdatePromotion(ctx context.Context, p *domain.Promotion) error {
	ct, err := r.q(ctx).Exec(ctx, `
		UPDATE promotions SET name=$3, code=$4, kind=$5, percent_bps=$6, amount_cents=$7, min_spend_cents=$8,
			max_discount_cents=$9, active=$10, auto_apply=$11, usage_limit=$12, per_guest_limit=$13,
			used_count=$14, starts_at=$15, ends_at=$16, updated_at=now()
		WHERE venue_id=$1 AND id=$2 AND deleted_at IS NULL`,
		p.VenueID, p.ID, p.Name, p.Code, p.Kind, p.PercentBps, p.AmountCents, p.MinSpendCents,
		p.MaxDiscountCents, p.Active, p.AutoApply, p.UsageLimit, p.PerGuestLimit, p.UsedCount,
		p.StartsAt, p.EndsAt)
	if err != nil {
		if isUnique(err) {
			return domain.ErrConflict
		}
		return err
	}
	if ct.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *LoyaltyRepo) SoftDeletePromotion(ctx context.Context, venueID, id uuid.UUID) error {
	ct, err := r.q(ctx).Exec(ctx,
		`UPDATE promotions SET deleted_at=now(), updated_at=now() WHERE venue_id=$1 AND id=$2 AND deleted_at IS NULL`,
		venueID, id)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *LoyaltyRepo) RecordRedemption(ctx context.Context, red *domain.PromotionRedemption) error {
	if _, err := r.q(ctx).Exec(ctx, `
		INSERT INTO promotion_redemptions (id, venue_id, promotion_id, guest_id, invoice_id, amount_cents, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		red.ID, red.VenueID, red.PromotionID, red.GuestID, red.InvoiceID, red.AmountCents, red.CreatedAt); err != nil {
		return err
	}
	_, err := r.q(ctx).Exec(ctx,
		`UPDATE promotions SET used_count = used_count + 1, updated_at=now() WHERE id=$1`, red.PromotionID)
	return err
}

func (r *LoyaltyRepo) CountRedemptionsForGuest(ctx context.Context, promotionID, guestID uuid.UUID) (int, error) {
	var n int
	err := r.q(ctx).QueryRow(ctx,
		`SELECT count(*) FROM promotion_redemptions WHERE promotion_id=$1 AND guest_id=$2`, promotionID, guestID).Scan(&n)
	return n, err
}

// --- rewards ledger ---

func (r *LoyaltyRepo) AppendReward(ctx context.Context, rw *domain.GuestReward) error {
	meta, err := json.Marshal(rw.Metadata)
	if err != nil {
		return err
	}
	if len(rw.Metadata) == 0 {
		meta = []byte("{}")
	}
	if _, err := r.q(ctx).Exec(ctx, `
		INSERT INTO guest_rewards (id, venue_id, guest_id, program_id, kind, points_delta, description,
			invoice_id, metadata, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		rw.ID, rw.VenueID, rw.GuestID, rw.ProgramID, rw.Kind, rw.PointsDelta, rw.Description,
		rw.InvoiceID, meta, rw.CreatedAt); err != nil {
		return err
	}
	if rw.PointsDelta != 0 {
		if _, err := r.q(ctx).Exec(ctx,
			`UPDATE guests SET points_balance = points_balance + $2, updated_at=now() WHERE id=$1`,
			rw.GuestID, rw.PointsDelta); err != nil {
			return err
		}
	}
	return nil
}

func (r *LoyaltyRepo) ListRewards(ctx context.Context, venueID, guestID uuid.UUID, limit int) ([]domain.GuestReward, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := r.q(ctx).Query(ctx, `
		SELECT id, venue_id, guest_id, program_id, kind, points_delta, description, invoice_id, metadata, created_at
		FROM guest_rewards WHERE venue_id=$1 AND guest_id=$2 ORDER BY created_at DESC LIMIT $3`,
		venueID, guestID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.GuestReward{}
	for rows.Next() {
		var rw domain.GuestReward
		var meta []byte
		if err := rows.Scan(&rw.ID, &rw.VenueID, &rw.GuestID, &rw.ProgramID, &rw.Kind, &rw.PointsDelta,
			&rw.Description, &rw.InvoiceID, &meta, &rw.CreatedAt); err != nil {
			return nil, err
		}
		if len(meta) > 0 {
			_ = json.Unmarshal(meta, &rw.Metadata)
		}
		out = append(out, rw)
	}
	return out, rows.Err()
}

// --- progress ---

func (r *LoyaltyRepo) GetProgress(ctx context.Context, guestID, programID uuid.UUID) (int, error) {
	var n int
	err := r.q(ctx).QueryRow(ctx,
		`SELECT counter FROM guest_program_progress WHERE guest_id=$1 AND program_id=$2`, guestID, programID).Scan(&n)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, nil
		}
		return 0, err
	}
	return n, nil
}

func (r *LoyaltyRepo) SetProgress(ctx context.Context, venueID, guestID, programID uuid.UUID, counter int) error {
	_, err := r.q(ctx).Exec(ctx, `
		INSERT INTO guest_program_progress (venue_id, guest_id, program_id, counter, updated_at)
		VALUES ($1,$2,$3,$4,now())
		ON CONFLICT (guest_id, program_id) DO UPDATE SET counter=$4, updated_at=now()`,
		venueID, guestID, programID, counter)
	return err
}

// --- settings ---

func (r *LoyaltyRepo) GetSettings(ctx context.Context, venueID uuid.UUID) (*domain.LifecycleConfig, error) {
	var cfg []byte
	err := r.q(ctx).QueryRow(ctx,
		`SELECT config FROM venue_loyalty_settings WHERE venue_id=$1`, venueID).Scan(&cfg)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	var c domain.LifecycleConfig
	if len(cfg) > 0 {
		if err := json.Unmarshal(cfg, &c); err != nil {
			return nil, err
		}
	}
	return &c, nil
}

func (r *LoyaltyRepo) SaveSettings(ctx context.Context, venueID uuid.UUID, cfg domain.LifecycleConfig) error {
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	_, err = r.q(ctx).Exec(ctx, `
		INSERT INTO venue_loyalty_settings (venue_id, config, updated_at) VALUES ($1,$2,now())
		ON CONFLICT (venue_id) DO UPDATE SET config=$2, updated_at=now()`, venueID, raw)
	return err
}
