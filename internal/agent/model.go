// Package agent manages the accounts of autonomous AI agents: a restricted
// kind of user that reads issues over MCP with its own tokens and never signs in.
package agent

import (
	"context"
	"errors"
	"fmt"

	"github.com/ramilS/faultline/internal/apitoken"
	"github.com/ramilS/faultline/internal/auth"
)

const maxNameRunes = 60

var (
	ErrNotFound       = errors.New("agent not found")
	ErrInvalidName    = fmt.Errorf("an agent name has 1 to %d characters, none of them control or text direction characters", maxNameRunes)
	ErrNoProjects     = errors.New("an agent needs at least one project")
	ErrUnknownProject = errors.New("unknown project")
	ErrDisabled       = errors.New("agent is disabled")
)

type Project struct {
	ID   int64
	Slug string
	Name string
}

type Agent struct {
	User     auth.User
	Projects []Project
	Tokens   []apitoken.Token
}

type NewAgent struct {
	Email      string
	Name       string
	ProjectIDs []int64
}

type Repository interface {
	List(ctx context.Context) ([]Agent, error)
	// Find answers ErrNotFound for a user who is not an agent.
	Find(ctx context.Context, id int64) (Agent, error)
	// Create stores the agent and a group of its own that grants the projects,
	// all or nothing.
	Create(ctx context.Context, input NewAgent) (Agent, error)
}

type Tokens interface {
	Create(ctx context.Context, userID int64, input apitoken.NewToken) (apitoken.Token, string, error)
	Revoke(ctx context.Context, userID, tokenID int64) error
}
