package postgres

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/repository"
)

// MFARecoveryRepo is the Postgres implementation of
// repository.MFARecoveryRepository.
type MFARecoveryRepo struct{ *Store }

// NewMFARecoveryRepo constructs an MFARecoveryRepo.
func NewMFARecoveryRepo(s *Store) *MFARecoveryRepo { return &MFARecoveryRepo{s} }

var _ repository.MFARecoveryRepository = (*MFARecoveryRepo)(nil)

// ReplaceForUser deletes any existing codes and inserts a fresh set.
func (r *MFARecoveryRepo) ReplaceForUser(ctx context.Context, userID uuid.UUID, codeHashes []string) error {
	return r.WithTx(ctx, func(ctx context.Context) error {
		if _, err := r.q(ctx).Exec(ctx, `DELETE FROM mfa_recovery_codes WHERE user_id=$1`, userID); err != nil {
			return err
		}
		now := time.Now().UTC()
		for _, h := range codeHashes {
			if _, err := r.q(ctx).Exec(ctx,
				`INSERT INTO mfa_recovery_codes (id, user_id, code_hash, created_at) VALUES ($1,$2,$3,$4)`,
				uuid.New(), userID, h, now); err != nil {
				return err
			}
		}
		return nil
	})
}

// ConsumeByHash marks a matching unused code used; returns whether one matched.
func (r *MFARecoveryRepo) ConsumeByHash(ctx context.Context, userID uuid.UUID, codeHash string) (bool, error) {
	ct, err := r.q(ctx).Exec(ctx, `
		UPDATE mfa_recovery_codes SET used_at=now()
		WHERE user_id=$1 AND code_hash=$2 AND used_at IS NULL`, userID, codeHash)
	if err != nil {
		return false, err
	}
	return ct.RowsAffected() > 0, nil
}

// CountActive returns the number of unused codes.
func (r *MFARecoveryRepo) CountActive(ctx context.Context, userID uuid.UUID) (int, error) {
	var n int
	err := r.q(ctx).QueryRow(ctx,
		`SELECT count(*) FROM mfa_recovery_codes WHERE user_id=$1 AND used_at IS NULL`, userID).Scan(&n)
	return n, err
}

// DeleteForUser removes all recovery codes for a user.
func (r *MFARecoveryRepo) DeleteForUser(ctx context.Context, userID uuid.UUID) error {
	_, err := r.q(ctx).Exec(ctx, `DELETE FROM mfa_recovery_codes WHERE user_id=$1`, userID)
	return err
}
