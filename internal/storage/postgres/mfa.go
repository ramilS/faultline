package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ramilS/faultline/internal/auth"
)

type mfaRepository struct {
	pool *pgxpool.Pool
}

var _ auth.MFARepository = (*mfaRepository)(nil)

func NewMFARepository(pool *pgxpool.Pool) auth.MFARepository {
	return &mfaRepository{pool: pool}
}

func (repository *mfaRepository) Find(ctx context.Context, userID int64) (auth.MFAState, error) {
	var (
		state     auth.MFAState
		enabledAt *time.Time
	)
	err := repository.pool.QueryRow(ctx, `
		SELECT secret, enabled_at, last_used_step FROM user_mfa WHERE user_id = $1
	`, userID).Scan(&state.Secret, &enabledAt, &state.LastUsedStep)
	if err != nil {
		return auth.MFAState{}, translateError("find two-factor state", err)
	}
	state.Enabled = enabledAt != nil
	return state, nil
}

func (repository *mfaRepository) SavePending(ctx context.Context, userID int64, secret []byte) error {
	result, err := repository.pool.Exec(ctx, `
		INSERT INTO user_mfa (user_id, secret)
		VALUES ($1, $2)
		ON CONFLICT (user_id) DO UPDATE
		SET secret = EXCLUDED.secret, last_used_step = 0, created_at = now()
		WHERE user_mfa.enabled_at IS NULL
	`, userID, secret)
	if err != nil {
		return translateError("save pending two-factor secret", err)
	}
	if result.RowsAffected() == 0 {
		return fmt.Errorf("save pending two-factor secret: %w", auth.ErrConflict)
	}
	return nil
}

func (repository *mfaRepository) Enable(ctx context.Context, userID, step int64, recoveryCodeHashes [][32]byte, now time.Time) error {
	return pgx.BeginFunc(ctx, repository.pool, func(tx pgx.Tx) error {
		result, err := tx.Exec(ctx, `
			UPDATE user_mfa
			SET enabled_at = $2, last_used_step = $3
			WHERE user_id = $1 AND enabled_at IS NULL AND last_used_step < $3
		`, userID, now, step)
		if err != nil {
			return translateError("enable two-factor", err)
		}
		if result.RowsAffected() == 0 {
			return fmt.Errorf("enable two-factor: %w", auth.ErrConflict)
		}
		return replaceRecoveryCodes(ctx, tx, userID, recoveryCodeHashes)
	})
}

func (repository *mfaRepository) ClaimStep(ctx context.Context, userID, step int64) (bool, error) {
	result, err := repository.pool.Exec(ctx, `
		UPDATE user_mfa
		SET last_used_step = $2
		WHERE user_id = $1 AND enabled_at IS NOT NULL AND last_used_step < $2
	`, userID, step)
	if err != nil {
		return false, translateError("claim two-factor step", err)
	}
	return result.RowsAffected() == 1, nil
}

func (repository *mfaRepository) ConsumeRecoveryCode(ctx context.Context, userID int64, hash [32]byte, now time.Time) (bool, error) {
	result, err := repository.pool.Exec(ctx, `
		UPDATE user_mfa_recovery_codes
		SET used_at = $3
		WHERE user_id = $1 AND code_hash = $2 AND used_at IS NULL
		  AND EXISTS (SELECT 1 FROM user_mfa WHERE user_id = $1 AND enabled_at IS NOT NULL)
	`, userID, hash[:], now)
	if err != nil {
		return false, translateError("consume recovery code", err)
	}
	return result.RowsAffected() == 1, nil
}

func (repository *mfaRepository) ReplaceRecoveryCodes(ctx context.Context, userID int64, hashes [][32]byte) error {
	return pgx.BeginFunc(ctx, repository.pool, func(tx pgx.Tx) error {
		return replaceRecoveryCodes(ctx, tx, userID, hashes)
	})
}

func replaceRecoveryCodes(ctx context.Context, tx pgx.Tx, userID int64, hashes [][32]byte) error {
	if _, err := tx.Exec(ctx, `DELETE FROM user_mfa_recovery_codes WHERE user_id = $1`, userID); err != nil {
		return translateError("delete recovery codes", err)
	}
	rows := make([][]any, 0, len(hashes))
	for _, hash := range hashes {
		rows = append(rows, []any{userID, hash[:]})
	}
	if _, err := tx.CopyFrom(ctx, pgx.Identifier{"user_mfa_recovery_codes"}, []string{"user_id", "code_hash"}, pgx.CopyFromRows(rows)); err != nil {
		return translateError("insert recovery codes", err)
	}
	return nil
}

func (repository *mfaRepository) CountUnusedRecoveryCodes(ctx context.Context, userID int64) (int, error) {
	var count int
	err := repository.pool.QueryRow(ctx, `
		SELECT count(*) FROM user_mfa_recovery_codes WHERE user_id = $1 AND used_at IS NULL
	`, userID).Scan(&count)
	if err != nil {
		return 0, translateError("count recovery codes", err)
	}
	return count, nil
}

func (repository *mfaRepository) Delete(ctx context.Context, userID int64) (bool, error) {
	existed := false
	err := pgx.BeginFunc(ctx, repository.pool, func(tx pgx.Tx) error {
		result, err := tx.Exec(ctx, `DELETE FROM user_mfa WHERE user_id = $1`, userID)
		if err != nil {
			return translateError("delete two-factor state", err)
		}
		existed = result.RowsAffected() == 1
		if _, err := tx.Exec(ctx, `DELETE FROM user_mfa_recovery_codes WHERE user_id = $1`, userID); err != nil {
			return translateError("delete recovery codes", err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM mfa_challenges WHERE user_id = $1`, userID); err != nil {
			return translateError("delete two-factor challenges", err)
		}
		return nil
	})
	return existed, err
}

func (repository *mfaRepository) CreateChallenge(ctx context.Context, challenge auth.NewMFAChallenge) error {
	_, err := repository.pool.Exec(ctx, `
		INSERT INTO mfa_challenges (token_hash, user_id, expires_at) VALUES ($1, $2, $3)
	`, challenge.TokenHash[:], challenge.UserID, challenge.ExpiresAt)
	if err != nil {
		return translateError("create two-factor challenge", err)
	}
	return nil
}

func (repository *mfaRepository) FindChallenge(ctx context.Context, tokenHash [32]byte) (auth.MFAChallenge, error) {
	var challenge auth.MFAChallenge
	err := repository.pool.QueryRow(ctx, `
		SELECT user_id, failed_attempts, expires_at FROM mfa_challenges WHERE token_hash = $1
	`, tokenHash[:]).Scan(&challenge.UserID, &challenge.FailedAttempts, &challenge.ExpiresAt)
	if err != nil {
		return auth.MFAChallenge{}, translateError("find two-factor challenge", err)
	}
	return challenge, nil
}

func (repository *mfaRepository) RecordChallengeFailure(ctx context.Context, tokenHash [32]byte) (int, error) {
	var failures int
	err := repository.pool.QueryRow(ctx, `
		UPDATE mfa_challenges SET failed_attempts = failed_attempts + 1
		WHERE token_hash = $1
		RETURNING failed_attempts
	`, tokenHash[:]).Scan(&failures)
	if err != nil {
		return 0, translateError("record two-factor failure", err)
	}
	return failures, nil
}

func (repository *mfaRepository) ConsumeChallenge(ctx context.Context, tokenHash [32]byte) (bool, error) {
	result, err := repository.pool.Exec(ctx, `DELETE FROM mfa_challenges WHERE token_hash = $1`, tokenHash[:])
	if err != nil {
		return false, translateError("consume two-factor challenge", err)
	}
	return result.RowsAffected() == 1, nil
}

func (repository *mfaRepository) DeleteExpiredChallenges(ctx context.Context, now time.Time) error {
	if _, err := repository.pool.Exec(ctx, `DELETE FROM mfa_challenges WHERE expires_at <= $1`, now); err != nil {
		return translateError("delete expired two-factor challenges", err)
	}
	return nil
}
