package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/project"
)

// ProjectRepository groups the project and ingest-key adapters that share a
// PostgreSQL connection pool. Separate adapters are required because both
// domain interfaces define Create methods with different signatures.
type ProjectRepository struct {
	Projects project.ProjectRepository
	Keys     project.KeyRepository
}

type projectRepository struct {
	pool *pgxpool.Pool
}

type keyRepository struct {
	pool *pgxpool.Pool
}

var (
	_ project.ProjectRepository = (*projectRepository)(nil)
	_ project.KeyRepository     = (*keyRepository)(nil)
)

// NewProjectRepository returns project and ingest-key adapters backed by pool.
func NewProjectRepository(pool *pgxpool.Pool) *ProjectRepository {
	return &ProjectRepository{
		Projects: &projectRepository{pool: pool},
		Keys:     &keyRepository{pool: pool},
	}
}

const projectColumns = `id, slug, name, platform, created_at, icon_emoji, icon_image, source_link_template, source_stack_root, source_root, allowed_domains, event_rate_limit_per_minute`

func scanProject(row pgx.Row) (project.Project, error) {
	var scanned project.Project
	var storedImage []byte
	err := row.Scan(
		&scanned.ID,
		&scanned.Slug,
		&scanned.Name,
		&scanned.Platform,
		&scanned.CreatedAt,
		&scanned.IconEmoji,
		&storedImage,
		&scanned.SourceLinks.Template,
		&scanned.SourceLinks.StackRoot,
		&scanned.SourceLinks.SourceRoot,
		&scanned.AllowedDomains,
		&scanned.EventRateLimitPerMinute,
	)
	if err != nil {
		return project.Project{}, err
	}
	scanned.IconImage = project.IconDataURL(storedImage)
	scanned.CreatedAt = scanned.CreatedAt.UTC()
	return scanned, nil
}

func (repository *projectRepository) Create(ctx context.Context, input project.CreateProject) (project.Project, error) {
	imageBytes, err := project.IconBytes(input.IconImage)
	if err != nil {
		return project.Project{}, err
	}
	created, err := scanProject(repository.pool.QueryRow(ctx, `
		INSERT INTO projects (slug, name, platform, icon_emoji, icon_image)
		VALUES ($1, $2, $3, $4, NULLIF($5::bytea, ''::bytea))
		RETURNING `+projectColumns,
		input.Slug, input.Name, input.Platform, input.IconEmoji, imageBytes))
	if err != nil {
		return project.Project{}, translateProjectError("create project", err)
	}
	return created, nil
}

func (repository *projectRepository) List(ctx context.Context, scope access.Scope) ([]project.Project, error) {
	predicate, args := scopePredicate(scope, "id", 1)
	rows, err := repository.pool.Query(ctx, `
		SELECT `+projectColumns+`
		FROM projects
		WHERE true`+predicate+`
		ORDER BY id
	`, args...)
	if err != nil {
		return nil, translateProjectError("list projects", err)
	}
	defer rows.Close()

	projects := make([]project.Project, 0)
	for rows.Next() {
		listed, err := scanProject(rows)
		if err != nil {
			return nil, translateProjectError("scan project", err)
		}
		projects = append(projects, listed)
	}
	if err := rows.Err(); err != nil {
		return nil, translateProjectError("iterate projects", err)
	}
	return projects, nil
}

func (repository *projectRepository) FindBySlug(ctx context.Context, scope access.Scope, slug string) (project.Project, error) {
	predicate, predicateArgs := scopePredicate(scope, "id", 2)
	args := append([]any{slug}, predicateArgs...)
	found, err := scanProject(repository.pool.QueryRow(ctx, `
		SELECT `+projectColumns+`
		FROM projects
		WHERE slug = $1`+predicate,
		args...))
	if err != nil {
		return project.Project{}, translateProjectError("find project by slug", err)
	}
	return found, nil
}

func (repository *projectRepository) Update(ctx context.Context, slug string, input project.UpdateProject) (project.Project, error) {
	var imageBytes []byte
	if input.IconImage != nil {
		var err error
		imageBytes, err = project.IconBytes(*input.IconImage)
		if err != nil {
			return project.Project{}, err
		}
	}
	updated, err := scanProject(repository.pool.QueryRow(ctx, `
		UPDATE projects
		SET name = $2, platform = $3, icon_emoji = COALESCE($4, icon_emoji), icon_image = NULLIF(COALESCE($5::bytea, icon_image), ''::bytea)
		WHERE slug = $1
		RETURNING `+projectColumns,
		slug, input.Name, input.Platform, input.IconEmoji, imageBytes))
	if err != nil {
		return project.Project{}, translateProjectError("update project", err)
	}
	return updated, nil
}

func (repository *projectRepository) UpdateSourceLinks(ctx context.Context, slug string, links project.SourceLinks) (project.Project, error) {
	updated, err := scanProject(repository.pool.QueryRow(ctx, `
		UPDATE projects
		SET source_link_template = $2, source_stack_root = $3, source_root = $4
		WHERE slug = $1
		RETURNING `+projectColumns,
		slug, links.Template, links.StackRoot, links.SourceRoot))
	if err != nil {
		return project.Project{}, translateProjectError("update project source links", err)
	}
	return updated, nil
}

func (repository *projectRepository) UpdateAllowedDomains(ctx context.Context, slug string, domains []string) (project.Project, error) {
	updated, err := scanProject(repository.pool.QueryRow(ctx, `
		UPDATE projects SET allowed_domains = $2 WHERE slug = $1
		RETURNING `+projectColumns,
		slug, domains))
	if err != nil {
		return project.Project{}, translateProjectError("update project allowed domains", err)
	}
	return updated, nil
}

func (repository *projectRepository) UpdateEventRateLimit(ctx context.Context, slug string, perMinute *int) (project.Project, error) {
	updated, err := scanProject(repository.pool.QueryRow(ctx, `
		UPDATE projects SET event_rate_limit_per_minute = $2 WHERE slug = $1
		RETURNING `+projectColumns,
		slug, perMinute))
	if err != nil {
		return project.Project{}, translateProjectError("update project event rate limit", err)
	}
	return updated, nil
}

func (repository *projectRepository) Edit(ctx context.Context, slug string, edit func(project.Project) (project.Project, error)) (before, after project.Project, err error) {
	err = pgx.BeginFunc(ctx, repository.pool, func(tx pgx.Tx) error {
		before, err = scanProject(tx.QueryRow(ctx, `SELECT `+projectColumns+` FROM projects WHERE slug = $1 FOR NO KEY UPDATE`, slug))
		if err != nil {
			return translateProjectError("lock project", err)
		}
		edited, err := edit(before)
		if err != nil {
			return err
		}
		after, err = scanProject(tx.QueryRow(ctx, `
			UPDATE projects
			SET name = $2, platform = $3, allowed_domains = $4, event_rate_limit_per_minute = $5,
				source_link_template = $6, source_stack_root = $7, source_root = $8
			WHERE id = $1
			RETURNING `+projectColumns,
			before.ID, edited.Name, edited.Platform, edited.AllowedDomains, edited.EventRateLimitPerMinute,
			edited.SourceLinks.Template, edited.SourceLinks.StackRoot, edited.SourceLinks.SourceRoot))
		if err != nil {
			return translateProjectError("edit project", err)
		}
		return nil
	})
	if err != nil {
		return project.Project{}, project.Project{}, err
	}
	return before, after, nil
}

func (repository *keyRepository) Create(ctx context.Context, input project.CreateKey) (project.Key, error) {
	var created project.Key
	err := repository.pool.QueryRow(ctx, `
		INSERT INTO project_keys (project_id, public_key, rate_limit_rps, rate_limit_burst)
		VALUES ($1, $2, $3, $4)
		RETURNING id, project_id, public_key, rate_limit_rps, rate_limit_burst, revoked_at
	`, input.ProjectID, input.PublicKey, input.RateLimitRPS, input.RateLimitBurst).Scan(
		&created.ID,
		&created.ProjectID,
		&created.PublicKey,
		&created.RateLimitRPS,
		&created.RateLimitBurst,
		&created.RevokedAt,
	)
	if err != nil {
		return project.Key{}, translateProjectError("create ingest key", err)
	}
	normalizeRevokedAt(&created)
	return created, nil
}

func (repository *keyRepository) ListByProjectSlug(ctx context.Context, scope access.Scope, slug string) ([]project.Key, error) {
	predicate, predicateArgs := scopePredicate(scope, "p.id", 2)
	args := append([]any{slug}, predicateArgs...)
	rows, err := repository.pool.Query(ctx, `
		SELECT k.id, k.project_id, k.public_key, k.rate_limit_rps, k.rate_limit_burst, k.revoked_at
		FROM project_keys AS k
		JOIN projects AS p ON p.id = k.project_id
		WHERE p.slug = $1`+predicate+`
		ORDER BY k.id
	`, args...)
	if err != nil {
		return nil, translateProjectError("list ingest keys", err)
	}
	defer rows.Close()

	keys := make([]project.Key, 0)
	for rows.Next() {
		var listed project.Key
		if err := rows.Scan(
			&listed.ID,
			&listed.ProjectID,
			&listed.PublicKey,
			&listed.RateLimitRPS,
			&listed.RateLimitBurst,
			&listed.RevokedAt,
		); err != nil {
			return nil, translateProjectError("scan ingest key", err)
		}
		normalizeRevokedAt(&listed)
		keys = append(keys, listed)
	}
	if err := rows.Err(); err != nil {
		return nil, translateProjectError("iterate ingest keys", err)
	}
	return keys, nil
}

// Revoke marks a key revoked idempotently. COALESCE preserves the first
// revocation timestamp on repeat calls; a missing RETURNING row means the key
// does not exist under the given project slug.
func (repository *keyRepository) Revoke(ctx context.Context, scope access.Scope, slug string, keyID int64) error {
	predicate, predicateArgs := scopePredicate(scope, "p.id", 3)
	args := append([]any{slug, keyID}, predicateArgs...)
	var revokedID int64
	err := repository.pool.QueryRow(ctx, `
		UPDATE project_keys AS k
		SET revoked_at = COALESCE(k.revoked_at, now())
		FROM projects AS p
		WHERE k.project_id = p.id AND p.slug = $1 AND k.id = $2`+predicate+`
		RETURNING k.id
	`, args...).Scan(&revokedID)
	if err != nil {
		return translateProjectError("revoke ingest key", err)
	}
	return nil
}

func normalizeRevokedAt(key *project.Key) {
	if key.RevokedAt != nil {
		utc := key.RevokedAt.UTC()
		key.RevokedAt = &utc
	}
}

func translateProjectError(operation string, err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("%s: %w", operation, project.ErrNotFound)
	}
	if postgresError, ok := errors.AsType[*pgconn.PgError](err); ok && postgresError.Code == "23505" {
		return fmt.Errorf("%s: %w", operation, project.ErrConflict)
	}
	return fmt.Errorf("%s: %w", operation, err)
}
