package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ramilS/faultline/internal/apitoken"
	"github.com/ramilS/faultline/internal/auth"
)

type apiTokenRepository struct {
	pool *pgxpool.Pool
}

var _ apitoken.Repository = (*apiTokenRepository)(nil)

func NewAPITokenRepository(pool *pgxpool.Pool) apitoken.Repository {
	return &apiTokenRepository{pool: pool}
}

const personalAccessColumns = `t.id, t.user_id, t.name, t.token_prefix, t.token_hash, t.scope, t.created_at, t.last_used_at, t.expires_at, t.revoked_at`

func (repository *apiTokenRepository) Create(ctx context.Context, input apitoken.Token) (apitoken.Token, error) {
	created, err := scanAPIToken(repository.pool.QueryRow(ctx, `
		INSERT INTO api_tokens AS t (user_id, name, token_prefix, token_hash, scope, expires_at)
		SELECT id, $2, $3, $4, $5, $6 FROM users
		WHERE id = $1 AND deactivated_at IS NULL
		FOR SHARE
		RETURNING `+personalAccessColumns,
		input.UserID, input.Name, input.TokenPrefix, input.TokenHash[:], input.Scope, input.ExpiresAt))
	if err != nil {
		return apitoken.Token{}, translateAPITokenError("create api token", err)
	}
	return created, nil
}

func (repository *apiTokenRepository) ListByUserID(ctx context.Context, userID int64) ([]apitoken.Token, error) {
	rows, err := repository.pool.Query(ctx, `
		SELECT `+personalAccessColumns+`
		FROM api_tokens AS t
		WHERE t.user_id = $1
		ORDER BY t.id
	`, userID)
	if err != nil {
		return nil, translateAPITokenError("list api tokens", err)
	}
	defer rows.Close()

	tokens := make([]apitoken.Token, 0)
	for rows.Next() {
		listed, err := scanAPIToken(rows)
		if err != nil {
			return nil, translateAPITokenError("scan api token", err)
		}
		tokens = append(tokens, listed)
	}
	if err := rows.Err(); err != nil {
		return nil, translateAPITokenError("iterate api tokens", err)
	}
	return tokens, nil
}

func (repository *apiTokenRepository) Revoke(ctx context.Context, userID, tokenID int64) error {
	var revokedID int64
	err := repository.pool.QueryRow(ctx, `
		UPDATE api_tokens
		SET revoked_at = COALESCE(revoked_at, now())
		WHERE id = $1 AND user_id = $2
		RETURNING id
	`, tokenID, userID).Scan(&revokedID)
	if err != nil {
		return translateAPITokenError("revoke api token", err)
	}
	return nil
}

func (repository *apiTokenRepository) FindByPrefix(ctx context.Context, prefix string) (apitoken.Token, auth.User, error) {
	var (
		token      apitoken.Token
		user       auth.User
		storedHash []byte
	)
	err := repository.pool.QueryRow(ctx, `
		SELECT `+personalAccessColumns+`,
			u.id, u.email, u.name, u.role, u.kind, u.deactivated_at, u.created_at
		FROM api_tokens AS t
		JOIN users AS u ON u.id = t.user_id
		WHERE t.token_prefix = $1
	`, prefix).Scan(
		&token.ID, &token.UserID, &token.Name, &token.TokenPrefix, &storedHash, &token.Scope,
		&token.CreatedAt, &token.LastUsedAt, &token.ExpiresAt, &token.RevokedAt,
		&user.ID, &user.Email, &user.Name, &user.Role, &user.Kind, &user.DeactivatedAt, &user.CreatedAt,
	)
	if err != nil {
		return apitoken.Token{}, auth.User{}, translateAPITokenError("find api token", err)
	}
	if err := populateAPITokenHash(&token, storedHash); err != nil {
		return apitoken.Token{}, auth.User{}, err
	}
	normalizeAPITokenTimes(&token)
	user.CreatedAt = user.CreatedAt.UTC()
	return token, user, nil
}

func (repository *apiTokenRepository) Touch(ctx context.Context, tokenID int64) error {
	result, err := repository.pool.Exec(ctx, `
		UPDATE api_tokens
		SET last_used_at = now()
		WHERE id = $1
	`, tokenID)
	if err != nil {
		return translateAPITokenError("touch api token", err)
	}
	if result.RowsAffected() == 0 {
		return fmt.Errorf("touch api token: %w", apitoken.ErrNotFound)
	}
	return nil
}

func scanAPIToken(row pgx.Row) (apitoken.Token, error) {
	var (
		token      apitoken.Token
		storedHash []byte
	)
	if err := row.Scan(
		&token.ID, &token.UserID, &token.Name, &token.TokenPrefix, &storedHash, &token.Scope,
		&token.CreatedAt, &token.LastUsedAt, &token.ExpiresAt, &token.RevokedAt,
	); err != nil {
		return apitoken.Token{}, err
	}
	if err := populateAPITokenHash(&token, storedHash); err != nil {
		return apitoken.Token{}, err
	}
	normalizeAPITokenTimes(&token)
	return token, nil
}

func populateAPITokenHash(token *apitoken.Token, storedHash []byte) error {
	if len(storedHash) != len(token.TokenHash) {
		return fmt.Errorf("scan api token: stored token hash length is %d", len(storedHash))
	}
	copy(token.TokenHash[:], storedHash)
	return nil
}

func normalizeAPITokenTimes(token *apitoken.Token) {
	token.CreatedAt = token.CreatedAt.UTC()
	if token.LastUsedAt != nil {
		lastUsedAt := token.LastUsedAt.UTC()
		token.LastUsedAt = &lastUsedAt
	}
	if token.ExpiresAt != nil {
		expiresAt := token.ExpiresAt.UTC()
		token.ExpiresAt = &expiresAt
	}
	if token.RevokedAt != nil {
		revokedAt := token.RevokedAt.UTC()
		token.RevokedAt = &revokedAt
	}
}

func translateAPITokenError(operation string, err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("%s: %w", operation, apitoken.ErrNotFound)
	}
	if postgresError, ok := errors.AsType[*pgconn.PgError](err); ok && postgresError.Code == "23505" {
		return fmt.Errorf("%s: %w", operation, auth.ErrConflict)
	}
	return fmt.Errorf("%s: %w", operation, err)
}
