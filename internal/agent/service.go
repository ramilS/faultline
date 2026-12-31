package agent

import (
	"context"
	"crypto/rand"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/ramilS/faultline/internal/apitoken"
	"github.com/ramilS/faultline/internal/auth"
)

type Service struct {
	repository Repository
	tokens     Tokens
	audit      func(string)
}

func NewService(repository Repository, tokens Tokens, audit func(string)) *Service {
	if audit == nil {
		audit = func(string) {}
	}
	return &Service{repository: repository, tokens: tokens, audit: audit}
}

func (s *Service) List(ctx context.Context) ([]Agent, error) {
	agents, err := s.repository.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list agents: %w", err)
	}
	return agents, nil
}

func (s *Service) Create(ctx context.Context, actorID int64, name string, projectIDs []int64) (Agent, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxNameRunes || auth.PrintableName(name) != name {
		return Agent{}, ErrInvalidName
	}
	if len(projectIDs) == 0 {
		return Agent{}, ErrNoProjects
	}
	created, err := s.repository.Create(ctx, NewAgent{
		Email:      auth.AgentEmail(strings.ToLower(rand.Text())),
		Name:       name,
		ProjectIDs: slices.Compact(slices.Sorted(slices.Values(projectIDs))),
	})
	if err != nil {
		return Agent{}, fmt.Errorf("create agent: %w", err)
	}
	s.audit(fmt.Sprintf("agent %d created by user %d with %d projects", created.User.ID, actorID, len(created.Projects)))
	return created, nil
}

func (s *Service) IssueToken(ctx context.Context, actorID, agentID int64, input apitoken.NewToken) (apitoken.Token, string, error) {
	owner, err := s.repository.Find(ctx, agentID)
	if err != nil {
		return apitoken.Token{}, "", fmt.Errorf("issue agent token: %w", err)
	}
	if !owner.User.IsActive() {
		return apitoken.Token{}, "", ErrDisabled
	}
	if input.Lifetime == nil {
		return apitoken.Token{}, "", fmt.Errorf("%w: an agent's token must expire", apitoken.ErrInvalidLifetime)
	}
	if input.Scope == apitoken.ScopeAdmin {
		return apitoken.Token{}, "", fmt.Errorf("%w: an agent is never an admin", apitoken.ErrInvalidScope)
	}
	token, raw, err := s.tokens.Create(ctx, agentID, input)
	if err != nil {
		return apitoken.Token{}, "", fmt.Errorf("issue agent token: %w", err)
	}
	s.audit(fmt.Sprintf("api token %d (%s) issued for agent %d by user %d", token.ID, token.Scope, agentID, actorID))
	return token, raw, nil
}

func (s *Service) RevokeToken(ctx context.Context, actorID, agentID, tokenID int64) error {
	if _, err := s.repository.Find(ctx, agentID); err != nil {
		return fmt.Errorf("revoke agent token: %w", err)
	}
	if err := s.tokens.Revoke(ctx, agentID, tokenID); err != nil {
		return fmt.Errorf("revoke agent token: %w", err)
	}
	s.audit(fmt.Sprintf("api token %d of agent %d revoked by user %d", tokenID, agentID, actorID))
	return nil
}
