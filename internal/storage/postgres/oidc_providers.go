package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ramilS/faultline/internal/auth"
)

type oidcProviderRepository struct {
	pool *pgxpool.Pool
}

var _ auth.OIDCProviderRepository = (*oidcProviderRepository)(nil)

func NewOIDCProviderRepository(pool *pgxpool.Pool) auth.OIDCProviderRepository {
	return &oidcProviderRepository{pool: pool}
}

const oidcProviderColumns = `slug, display_name, issuer, client_id, client_secret, scopes, use_userinfo,
	email_claim, email_verified_claim, name_claim, domain_claim, groups_claim,
	allowed_domains, allowed_groups, link_by_email, created_at, updated_at`

func (repository *oidcProviderRepository) List(ctx context.Context) ([]auth.StoredProvider, error) {
	rows, err := repository.pool.Query(ctx, `SELECT `+oidcProviderColumns+` FROM oidc_providers ORDER BY slug`)
	if err != nil {
		return nil, translateError("list oidc providers", err)
	}
	providers, err := pgx.CollectRows(rows, scanOIDCProvider)
	if err != nil {
		return nil, translateError("list oidc providers", err)
	}
	return providers, nil
}

func (repository *oidcProviderRepository) Find(ctx context.Context, slug string) (auth.StoredProvider, error) {
	rows, err := repository.pool.Query(ctx, `SELECT `+oidcProviderColumns+` FROM oidc_providers WHERE slug = $1`, slug)
	if err != nil {
		return auth.StoredProvider{}, translateError("find oidc provider", err)
	}
	provider, err := pgx.CollectExactlyOneRow(rows, scanOIDCProvider)
	if err != nil {
		return auth.StoredProvider{}, translateError("find oidc provider", err)
	}
	return provider, nil
}

func (repository *oidcProviderRepository) Create(ctx context.Context, settings auth.ProviderSettings) (auth.StoredProvider, error) {
	rows, err := repository.pool.Query(ctx, `
		INSERT INTO oidc_providers (slug, display_name, issuer, client_id, client_secret, scopes, use_userinfo,
			email_claim, email_verified_claim, name_claim, domain_claim, groups_claim,
			allowed_domains, allowed_groups, link_by_email)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
		RETURNING `+oidcProviderColumns, oidcProviderArguments(settings)...)
	if err != nil {
		return auth.StoredProvider{}, translateError("create oidc provider", err)
	}
	provider, err := pgx.CollectExactlyOneRow(rows, scanOIDCProvider)
	if err != nil {
		return auth.StoredProvider{}, translateError("create oidc provider", err)
	}
	return provider, nil
}

func (repository *oidcProviderRepository) Update(ctx context.Context, settings auth.ProviderSettings) (auth.StoredProvider, error) {
	rows, err := repository.pool.Query(ctx, `
		UPDATE oidc_providers SET display_name = $2, client_id = $4, client_secret = $5, scopes = $6,
			use_userinfo = $7, email_claim = $8, email_verified_claim = $9, name_claim = $10,
			domain_claim = $11, groups_claim = $12, allowed_domains = $13, allowed_groups = $14,
			link_by_email = $15, updated_at = clock_timestamp()
		WHERE slug = $1 AND issuer = $3
		RETURNING `+oidcProviderColumns, oidcProviderArguments(settings)...)
	if err != nil {
		return auth.StoredProvider{}, translateError("update oidc provider", err)
	}
	provider, err := pgx.CollectExactlyOneRow(rows, scanOIDCProvider)
	if err != nil {
		return auth.StoredProvider{}, translateError("update oidc provider", err)
	}
	return provider, nil
}

func (repository *oidcProviderRepository) Delete(ctx context.Context, slug string) error {
	tx, err := repository.pool.Begin(ctx)
	if err != nil {
		return translateError("begin delete oidc provider", err)
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `DELETE FROM oidc_providers WHERE slug = $1`, slug)
	if err != nil {
		return translateError("delete oidc provider", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("delete oidc provider: %w", auth.ErrNotFound)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM user_identities WHERE provider = $1`, slug); err != nil {
		return translateError("delete oidc provider identities", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return translateError("commit delete oidc provider", err)
	}
	return nil
}

func oidcProviderArguments(settings auth.ProviderSettings) []any {
	return []any{
		settings.Slug, settings.DisplayName, settings.Issuer, settings.ClientID, settings.ClientSecret,
		nonNilList(settings.Scopes), settings.UseUserInfo,
		settings.Claims.Email, settings.Claims.EmailVerified, settings.Claims.Name, settings.Claims.Domain, settings.Claims.Groups,
		nonNilList(settings.AllowedDomains), nonNilList(settings.AllowedGroups), settings.LinkByEmail,
	}
}

func nonNilList(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func scanOIDCProvider(row pgx.CollectableRow) (auth.StoredProvider, error) {
	var provider auth.StoredProvider
	settings := &provider.Settings
	err := row.Scan(
		&settings.Slug, &settings.DisplayName, &settings.Issuer, &settings.ClientID, &settings.ClientSecret,
		&settings.Scopes, &settings.UseUserInfo,
		&settings.Claims.Email, &settings.Claims.EmailVerified, &settings.Claims.Name, &settings.Claims.Domain, &settings.Claims.Groups,
		&settings.AllowedDomains, &settings.AllowedGroups, &settings.LinkByEmail,
		&provider.CreatedAt, &provider.UpdatedAt,
	)
	provider.CreatedAt = provider.CreatedAt.UTC()
	provider.UpdatedAt = provider.UpdatedAt.UTC()
	return provider, err
}
