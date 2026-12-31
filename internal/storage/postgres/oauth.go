package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ramilS/faultline/internal/auth"
	"github.com/ramilS/faultline/internal/oauth"
)

type oauthRepository struct {
	pool *pgxpool.Pool
}

var _ oauth.Repository = (*oauthRepository)(nil)

func NewOAuthRepository(pool *pgxpool.Pool) oauth.Repository {
	return &oauthRepository{pool: pool}
}

const (
	oauthClientColumns = `c.id, c.client_id, c.kind, c.name, c.redirect_uris, c.fetched_at, c.created_at`
	oauthUserColumns   = `u.id, u.email, u.name, u.role, u.kind, u.deactivated_at, u.created_at`
	oauthGrantColumns  = `g.id, g.user_id, g.client_id, g.scope, g.resource, g.created_at, g.last_used_at, g.revoked_at`
)

func oauthClientTargets(client *oauth.Client) []any {
	return []any{&client.ID, &client.ClientID, &client.Kind, &client.Name, &client.RedirectURIs, &client.FetchedAt, &client.CreatedAt}
}

func oauthUserTargets(user *auth.User) []any {
	return []any{&user.ID, &user.Email, &user.Name, &user.Role, &user.Kind, &user.DeactivatedAt, &user.CreatedAt}
}

func oauthGrantTargets(grant *oauth.Grant) []any {
	return []any{&grant.ID, &grant.UserID, &grant.ClientRowID, &grant.Scope, &grant.Resource, &grant.CreatedAt, &grant.LastUsedAt, &grant.RevokedAt}
}

func (r *oauthRepository) FindClient(ctx context.Context, clientID string) (oauth.Client, error) {
	var client oauth.Client
	err := r.pool.QueryRow(ctx, `SELECT `+oauthClientColumns+` FROM oauth_clients AS c WHERE c.client_id = $1`, clientID).
		Scan(oauthClientTargets(&client)...)
	if err != nil {
		return oauth.Client{}, translateOAuthError("find oauth client", err)
	}
	return client, nil
}

func (r *oauthRepository) SaveMetadataClient(ctx context.Context, input oauth.Client) (oauth.Client, error) {
	var client oauth.Client
	err := r.pool.QueryRow(ctx, `
		INSERT INTO oauth_clients AS c (client_id, kind, name, redirect_uris, fetched_at)
		VALUES ($1, 'cimd', $2, $3, $4)
		ON CONFLICT (client_id) DO UPDATE
		SET name = EXCLUDED.name, redirect_uris = EXCLUDED.redirect_uris, fetched_at = EXCLUDED.fetched_at
		WHERE c.kind = 'cimd'
		RETURNING `+oauthClientColumns,
		input.ClientID, input.Name, input.RedirectURIs, input.FetchedAt).Scan(oauthClientTargets(&client)...)
	if err != nil {
		return oauth.Client{}, translateOAuthError("save oauth metadata client", err)
	}
	return client, nil
}

func (r *oauthRepository) CreateDynamicClient(ctx context.Context, input oauth.Client) (oauth.Client, error) {
	var client oauth.Client
	err := r.pool.QueryRow(ctx, `
		INSERT INTO oauth_clients AS c (client_id, kind, name, redirect_uris)
		VALUES ($1, 'dcr', $2, $3)
		RETURNING `+oauthClientColumns,
		input.ClientID, input.Name, input.RedirectURIs).Scan(oauthClientTargets(&client)...)
	if err != nil {
		return oauth.Client{}, translateOAuthError("create oauth dynamic client", err)
	}
	return client, nil
}

const pendingDynamicClient = `c.kind = 'dcr' AND NOT EXISTS (SELECT 1 FROM oauth_grants AS g WHERE g.client_id = c.id)`

func (r *oauthRepository) DeletePendingDynamicClients(ctx context.Context, createdBefore time.Time) error {
	if _, err := r.pool.Exec(ctx, `DELETE FROM oauth_clients AS c WHERE `+pendingDynamicClient+` AND c.created_at < $1`, createdBefore); err != nil {
		return translateOAuthError("delete pending oauth clients", err)
	}
	return nil
}

func (r *oauthRepository) EvictPendingDynamicClients(ctx context.Context, keep int) error {
	if _, err := r.pool.Exec(ctx, `
		DELETE FROM oauth_clients WHERE id IN (
			SELECT c.id FROM oauth_clients AS c
			WHERE `+pendingDynamicClient+`
			ORDER BY c.created_at DESC, c.id DESC
			OFFSET $1
		)`, keep); err != nil {
		return translateOAuthError("evict pending oauth clients", err)
	}
	return nil
}

func (r *oauthRepository) CreateRequest(ctx context.Context, request oauth.Request) error {
	if _, err := r.pool.Exec(ctx, `
		INSERT INTO oauth_requests (request_hash, user_id, query, expires_at) VALUES ($1, $2, $3, $4)
	`, request.Hash[:], request.UserID, request.Query, request.ExpiresAt); err != nil {
		return translateOAuthError("create oauth request", err)
	}
	return nil
}

func (r *oauthRepository) EvictUnclaimedRequests(ctx context.Context, keep int) error {
	if _, err := r.pool.Exec(ctx, `
		DELETE FROM oauth_requests WHERE id IN (
			SELECT id FROM oauth_requests
			WHERE user_id IS NULL
			ORDER BY created_at DESC, id DESC
			OFFSET $1
		)`, keep); err != nil {
		return translateOAuthError("evict unclaimed oauth requests", err)
	}
	return nil
}

func (r *oauthRepository) ClaimRequest(ctx context.Context, hash [32]byte, userID int64, now time.Time) (oauth.Request, error) {
	return r.requestRow(ctx, "claim oauth request", `
		UPDATE oauth_requests SET user_id = $2
		WHERE request_hash = $1 AND (user_id IS NULL OR user_id = $2) AND expires_at > $3
		RETURNING id, user_id, query, expires_at
	`, hash, userID, now)
}

func (r *oauthRepository) ConsumeRequest(ctx context.Context, hash [32]byte, userID int64, now time.Time) (oauth.Request, error) {
	return r.requestRow(ctx, "consume oauth request", `
		DELETE FROM oauth_requests
		WHERE request_hash = $1 AND (user_id IS NULL OR user_id = $2) AND expires_at > $3
		RETURNING id, user_id, query, expires_at
	`, hash, userID, now)
}

func (r *oauthRepository) requestRow(ctx context.Context, operation, query string, hash [32]byte, userID int64, now time.Time) (oauth.Request, error) {
	request := oauth.Request{Hash: hash}
	err := r.pool.QueryRow(ctx, query, hash[:], userID, now).Scan(&request.ID, &request.UserID, &request.Query, &request.ExpiresAt)
	if err != nil {
		return oauth.Request{}, translateOAuthError(operation, err)
	}
	return request, nil
}

func (r *oauthRepository) CreateCode(ctx context.Context, code oauth.Code) error {
	if _, err := r.pool.Exec(ctx, `
		INSERT INTO oauth_codes (code_hash, client_id, user_id, redirect_uri, code_challenge, resource, scope, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
	`, code.Hash[:], code.ClientRowID, code.UserID, code.RedirectURI, code.CodeChallenge, code.Resource, code.Scope, code.ExpiresAt); err != nil {
		return translateOAuthError("create oauth code", err)
	}
	return nil
}

func (r *oauthRepository) FindCode(ctx context.Context, hash [32]byte) (oauth.CodeRecord, error) {
	record := oauth.CodeRecord{Code: oauth.Code{Hash: hash}}
	code := &record.Code
	targets := []any{&code.ID, &code.ClientRowID, &code.UserID, &code.RedirectURI, &code.CodeChallenge, &code.Resource, &code.Scope, &code.ExpiresAt, &code.RedeemedAt, &code.GrantID}
	targets = append(targets, oauthClientTargets(&record.Client)...)
	targets = append(targets, oauthUserTargets(&record.User)...)
	err := r.pool.QueryRow(ctx, `
		SELECT o.id, o.client_id, o.user_id, o.redirect_uri, o.code_challenge, o.resource, o.scope, o.expires_at, o.redeemed_at, o.grant_id,
			`+oauthClientColumns+`, `+oauthUserColumns+`
		FROM oauth_codes AS o
		JOIN oauth_clients AS c ON c.id = o.client_id
		JOIN users AS u ON u.id = o.user_id
		WHERE o.code_hash = $1
	`, hash[:]).Scan(targets...)
	if err != nil {
		return oauth.CodeRecord{}, translateOAuthError("find oauth code", err)
	}
	return record, nil
}

func (r *oauthRepository) RedeemCode(ctx context.Context, codeID int64, input oauth.Grant, tokens []oauth.Token) (bool, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("begin redeem oauth code: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	result, err := tx.Exec(ctx, `UPDATE oauth_codes SET redeemed_at = now() WHERE id = $1 AND redeemed_at IS NULL`, codeID)
	if err != nil {
		return false, translateOAuthError("redeem oauth code", err)
	}
	if result.RowsAffected() != 1 {
		return false, nil
	}
	var grantID int64
	err = tx.QueryRow(ctx, `
		INSERT INTO oauth_grants (user_id, client_id, scope, resource) VALUES ($1, $2, $3, $4)
		RETURNING id`,
		input.UserID, input.ClientRowID, input.Scope, input.Resource).Scan(&grantID)
	if err != nil {
		return false, translateOAuthError("create oauth grant", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE oauth_codes SET grant_id = $2 WHERE id = $1`, codeID, grantID); err != nil {
		return false, translateOAuthError("link oauth code to grant", err)
	}
	if err := insertOAuthTokens(ctx, tx, grantID, tokens); err != nil {
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("commit oauth code redemption: %w", err)
	}
	return true, nil
}

func insertOAuthTokens(ctx context.Context, tx pgx.Tx, grantID int64, tokens []oauth.Token) error {
	for _, token := range tokens {
		if _, err := tx.Exec(ctx, `
			INSERT INTO oauth_tokens (grant_id, kind, token_prefix, token_hash, expires_at) VALUES ($1, $2, $3, $4, $5)
		`, grantID, token.Kind, token.Prefix, token.Hash[:], token.ExpiresAt); err != nil {
			return translateOAuthError("create oauth token", err)
		}
	}
	return nil
}

func (r *oauthRepository) CreateTokens(ctx context.Context, tokens []oauth.Token) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin create oauth tokens: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for _, token := range tokens {
		if err := insertOAuthTokens(ctx, tx, token.GrantID, []oauth.Token{token}); err != nil {
			return err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit oauth tokens: %w", err)
	}
	return nil
}

func (r *oauthRepository) FindToken(ctx context.Context, prefix string) (oauth.TokenRecord, error) {
	var (
		record     oauth.TokenRecord
		storedHash []byte
	)
	token := &record.Token
	targets := []any{&token.ID, &token.GrantID, &token.Kind, &token.Prefix, &storedHash, &token.ExpiresAt, &token.SpentAt}
	targets = append(targets, oauthGrantTargets(&record.Grant)...)
	targets = append(targets, oauthClientTargets(&record.Client)...)
	targets = append(targets, oauthUserTargets(&record.User)...)
	err := r.pool.QueryRow(ctx, `
		SELECT t.id, t.grant_id, t.kind, t.token_prefix, t.token_hash, t.expires_at, t.spent_at,
			`+oauthGrantColumns+`, `+oauthClientColumns+`, `+oauthUserColumns+`
		FROM oauth_tokens AS t
		JOIN oauth_grants AS g ON g.id = t.grant_id
		JOIN oauth_clients AS c ON c.id = g.client_id
		JOIN users AS u ON u.id = g.user_id
		WHERE t.token_prefix = $1
	`, prefix).Scan(targets...)
	if err != nil {
		return oauth.TokenRecord{}, translateOAuthError("find oauth token", err)
	}
	if len(storedHash) != len(token.Hash) {
		return oauth.TokenRecord{}, fmt.Errorf("find oauth token: stored token hash length is %d", len(storedHash))
	}
	copy(token.Hash[:], storedHash)
	return record, nil
}

func (r *oauthRepository) SpendRefreshToken(ctx context.Context, tokenID int64) (bool, error) {
	result, err := r.pool.Exec(ctx, `
		UPDATE oauth_tokens SET spent_at = now() WHERE id = $1 AND kind = 'refresh' AND spent_at IS NULL
	`, tokenID)
	if err != nil {
		return false, translateOAuthError("spend oauth refresh token", err)
	}
	return result.RowsAffected() == 1, nil
}

func (r *oauthRepository) TouchGrant(ctx context.Context, grantID int64) error {
	if _, err := r.pool.Exec(ctx, `UPDATE oauth_grants SET last_used_at = now() WHERE id = $1`, grantID); err != nil {
		return translateOAuthError("touch oauth grant", err)
	}
	return nil
}

func (r *oauthRepository) RevokeGrant(ctx context.Context, grantID int64) error {
	if _, err := r.pool.Exec(ctx, `UPDATE oauth_grants SET revoked_at = COALESCE(revoked_at, now()) WHERE id = $1`, grantID); err != nil {
		return translateOAuthError("revoke oauth grant", err)
	}
	return nil
}

func (r *oauthRepository) RevokeUserGrant(ctx context.Context, userID, grantID int64) error {
	var revoked int64
	err := r.pool.QueryRow(ctx, `
		UPDATE oauth_grants SET revoked_at = COALESCE(revoked_at, now())
		WHERE id = $1 AND user_id = $2
		RETURNING id
	`, grantID, userID).Scan(&revoked)
	if err != nil {
		return translateOAuthError("revoke user oauth grant", err)
	}
	return nil
}

func (r *oauthRepository) ListConnectedApps(ctx context.Context, userID int64, now time.Time) ([]oauth.ConnectedApp, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT g.id, g.scope, g.created_at, g.last_used_at, `+oauthClientColumns+`
		FROM oauth_grants AS g
		JOIN oauth_clients AS c ON c.id = g.client_id
		WHERE g.user_id = $1 AND g.revoked_at IS NULL
			AND EXISTS (
				SELECT 1 FROM oauth_tokens AS t
				WHERE t.grant_id = g.id AND t.kind = 'refresh' AND t.spent_at IS NULL AND t.expires_at > $2
			)
		ORDER BY g.created_at DESC, g.id DESC
	`, userID, now)
	if err != nil {
		return nil, translateOAuthError("list connected apps", err)
	}
	defer rows.Close()
	apps := make([]oauth.ConnectedApp, 0)
	for rows.Next() {
		var app oauth.ConnectedApp
		targets := append([]any{&app.GrantID, &app.Scope, &app.CreatedAt, &app.LastUsedAt}, oauthClientTargets(&app.Client)...)
		if err := rows.Scan(targets...); err != nil {
			return nil, translateOAuthError("scan connected app", err)
		}
		apps = append(apps, app)
	}
	if err := rows.Err(); err != nil {
		return nil, translateOAuthError("iterate connected apps", err)
	}
	return apps, nil
}

func (r *oauthRepository) DeleteExpired(ctx context.Context, now time.Time) error {
	for _, statement := range []string{
		`DELETE FROM oauth_requests WHERE expires_at <= $1`,
		`DELETE FROM oauth_codes WHERE expires_at <= $1 AND grant_id IS NULL`,
		`DELETE FROM oauth_tokens WHERE expires_at <= $1`,
	} {
		if _, err := r.pool.Exec(ctx, statement, now); err != nil {
			return translateOAuthError("delete expired oauth rows", err)
		}
	}
	if _, err := r.pool.Exec(ctx, `
		DELETE FROM oauth_grants AS g WHERE NOT EXISTS (SELECT 1 FROM oauth_tokens AS t WHERE t.grant_id = g.id)
	`); err != nil {
		return translateOAuthError("delete grants without tokens", err)
	}
	return nil
}

func translateOAuthError(operation string, err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("%s: %w", operation, oauth.ErrNotFound)
	}
	return fmt.Errorf("%s: %w", operation, err)
}
