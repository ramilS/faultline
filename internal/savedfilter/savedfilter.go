// Package savedfilter keeps the issue-list queries a user named, for one
// project or for the every-project list. A project filter may be shared with
// everyone who can read the project; only its author can delete it.
package savedfilter

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/ramilS/faultline/internal/access"
)

const (
	MaxNameLength  = 100
	MaxQueryLength = 2048
)

var (
	ErrNotFound      = errors.New("saved filter not found")
	ErrInvalidName   = errors.New("invalid saved filter name")
	ErrInvalidQuery  = errors.New("invalid saved filter query")
	ErrDuplicateName = errors.New("saved filter name already used")
	// ErrSharedWithoutProject refuses sharing a filter of the every-project
	// list: its readers would each see a different set of projects.
	ErrSharedWithoutProject = errors.New("only a project filter can be shared")
)

type Filter struct {
	ID int64
	// ProjectSlug is "" for a filter of the every-project list.
	ProjectSlug string
	Name        string
	// Query is the issue list's URL query string, without paging.
	Query      string
	Shared     bool
	AuthorID   int64
	AuthorName string
	CreatedAt  time.Time
}

type Input struct {
	ProjectSlug string
	Name        string
	Query       string
	Shared      bool
}

type Repository interface {
	// List returns the user's own filters for the project, or for the
	// every-project list when slug is "", and the filters others shared to the
	// project. It reports ErrNotFound for a project outside scope.
	List(ctx context.Context, scope access.Scope, userID int64, slug string) ([]Filter, error)
	// Create reports ErrNotFound for a project outside scope and
	// ErrDuplicateName when the user already has a filter of that name there.
	Create(ctx context.Context, scope access.Scope, userID int64, input Input) (Filter, error)
	// Delete removes a filter the user wrote, reporting ErrNotFound otherwise.
	Delete(ctx context.Context, userID, id int64) error
}

type Service struct {
	repository Repository
}

func NewService(repository Repository) *Service {
	return &Service{repository: repository}
}

func (s *Service) List(ctx context.Context, scope access.Scope, userID int64, slug string) ([]Filter, error) {
	filters, err := s.repository.List(ctx, scope, userID, slug)
	if err != nil {
		return nil, fmt.Errorf("list saved filters: %w", err)
	}
	return filters, nil
}

// Create stores a filter. The query must already be the canonical list query
// the caller validated; this checks only its size.
func (s *Service) Create(ctx context.Context, scope access.Scope, userID int64, input Input) (Filter, error) {
	name, err := normalizeName(input.Name)
	if err != nil {
		return Filter{}, err
	}
	if len(input.Query) > MaxQueryLength {
		return Filter{}, ErrInvalidQuery
	}
	if input.Shared && input.ProjectSlug == "" {
		return Filter{}, ErrSharedWithoutProject
	}
	input.Name = name
	filter, err := s.repository.Create(ctx, scope, userID, input)
	if err != nil {
		return Filter{}, fmt.Errorf("create saved filter: %w", err)
	}
	return filter, nil
}

func (s *Service) Delete(ctx context.Context, userID, id int64) error {
	if err := s.repository.Delete(ctx, userID, id); err != nil {
		return fmt.Errorf("delete saved filter: %w", err)
	}
	return nil
}

func normalizeName(name string) (string, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" || !utf8.ValidString(trimmed) || utf8.RuneCountInString(trimmed) > MaxNameLength ||
		strings.IndexFunc(trimmed, unicode.IsControl) >= 0 {
		return "", ErrInvalidName
	}
	return trimmed, nil
}
