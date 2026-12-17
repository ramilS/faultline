package project

import (
	"context"

	"github.com/ramilS/faultline/internal/access"
)

// ProjectRepository persists project metadata without exposing storage details.
type ProjectRepository interface {
	Create(context.Context, CreateProject) (Project, error)
	List(context.Context, access.Scope) ([]Project, error)
	FindBySlug(context.Context, access.Scope, string) (Project, error)
	Update(context.Context, string, UpdateProject) (Project, error)
	UpdateSourceLinks(context.Context, string, SourceLinks) (Project, error)
	UpdateAllowedDomains(context.Context, string, []string) (Project, error)
	UpdateEventRateLimit(context.Context, string, *int) (Project, error)
	// Edit stores what edit makes of the project's settings while holding its
	// row, so concurrent edits are applied one after another. An error from
	// edit stores nothing and is returned as is.
	Edit(ctx context.Context, slug string, edit func(Project) (Project, error)) (before, after Project, err error)
}

// KeyRepository persists public ingest-key credentials and their settings.
// retrieval or revocation operations.
type KeyRepository interface {
	Create(context.Context, CreateKey) (Key, error)
	ListByProjectSlug(context.Context, access.Scope, string) ([]Key, error)
	Revoke(context.Context, access.Scope, string, int64) error
}
