package agent_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ramilS/faultline/internal/agent"
	"github.com/ramilS/faultline/internal/apitoken"
	"github.com/ramilS/faultline/internal/auth"
)

type agentWorld struct {
	agents  map[int64]agent.Agent
	created []agent.NewAgent
	issued  []apitoken.NewToken
	audit   []string
}

func (w *agentWorld) List(context.Context) ([]agent.Agent, error) { return nil, nil }

func (w *agentWorld) Find(_ context.Context, id int64) (agent.Agent, error) {
	found, ok := w.agents[id]
	if !ok {
		return agent.Agent{}, agent.ErrNotFound
	}
	return found, nil
}

func (w *agentWorld) Create(_ context.Context, input agent.NewAgent) (agent.Agent, error) {
	w.created = append(w.created, input)
	return agent.Agent{User: auth.User{ID: 7, Name: input.Name, Kind: auth.KindAgent}, Projects: make([]agent.Project, len(input.ProjectIDs))}, nil
}

type tokenStore struct{ *agentWorld }

func (s tokenStore) Create(_ context.Context, _ int64, input apitoken.NewToken) (apitoken.Token, string, error) {
	s.issued = append(s.issued, input)
	return apitoken.Token{ID: 41, Scope: input.Scope}, "fl_pat_secret", nil
}

func (s tokenStore) Revoke(context.Context, int64, int64) error { return nil }

func newAgentWorld() (*agentWorld, *agent.Service) {
	disabledAt := time.Now()
	world := &agentWorld{agents: map[int64]agent.Agent{
		7: {User: auth.User{ID: 7, Kind: auth.KindAgent}},
		8: {User: auth.User{ID: 8, Kind: auth.KindAgent, DeactivatedAt: &disabledAt}},
	}}
	return world, agent.NewService(world, tokenStore{world}, func(line string) { world.audit = append(world.audit, line) })
}

func TestCreateGivesTheAgentAReservedAddressAndItsProjects(t *testing.T) {
	world, service := newAgentWorld()

	if _, err := service.Create(t.Context(), 1, "  Triage bot ", []int64{5, 3, 5}); err != nil {
		t.Fatal(err)
	}

	got := world.created[0]
	if got.Name != "Triage bot" || !auth.IsAgentEmail(got.Email) || strings.Contains(got.Email, " ") || !slices.Equal(got.ProjectIDs, []int64{3, 5}) {
		t.Fatalf("created = %+v", got)
	}
	if want := []string{"agent 7 created by user 1 with 2 projects"}; !slices.Equal(world.audit, want) {
		t.Fatalf("audit = %q, want %q", world.audit, want)
	}
}

func TestCreateRefusesAnAgentWithoutANameOrProjects(t *testing.T) {
	world, service := newAgentWorld()
	for name, tc := range map[string]struct {
		name     string
		projects []int64
		want     error
	}{
		"blank name":  {"  ", []int64{1}, agent.ErrInvalidName},
		"long name":   {strings.Repeat("я", 61), []int64{1}, agent.ErrInvalidName},
		"escape code": {"bot\x1b[2J", []int64{1}, agent.ErrInvalidName},
		"no projects": {"bot", nil, agent.ErrNoProjects},
	} {
		if _, err := service.Create(t.Context(), 1, tc.name, tc.projects); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", name, err, tc.want)
		}
	}
	if len(world.created)+len(world.audit) != 0 {
		t.Errorf("a refused agent was stored or audited: %+v %q", world.created, world.audit)
	}
}

func TestIssueToken(t *testing.T) {
	month := 30 * 24 * time.Hour
	for name, tc := range map[string]struct {
		agentID int64
		input   apitoken.NewToken
		want    error
	}{
		"expiring read token": {7, apitoken.NewToken{Name: "ci", Lifetime: &month, Scope: apitoken.ScopeRead}, nil},
		"no expiry":           {7, apitoken.NewToken{Name: "ci", Scope: apitoken.ScopeRead}, apitoken.ErrInvalidLifetime},
		"write access":        {7, apitoken.NewToken{Name: "ci", Lifetime: &month, Scope: apitoken.ScopeReadWrite}, nil},
		"admin access":        {7, apitoken.NewToken{Name: "ci", Lifetime: &month, Scope: apitoken.ScopeAdmin}, apitoken.ErrInvalidScope},
		"disabled agent":      {8, apitoken.NewToken{Name: "ci", Lifetime: &month, Scope: apitoken.ScopeRead}, agent.ErrDisabled},
		"a person":            {1, apitoken.NewToken{Name: "ci", Lifetime: &month, Scope: apitoken.ScopeRead}, agent.ErrNotFound},
	} {
		t.Run(name, func(t *testing.T) {
			world, service := newAgentWorld()

			_, raw, err := service.IssueToken(t.Context(), 1, tc.agentID, tc.input)

			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if tc.want != nil {
				if raw != "" || len(world.issued)+len(world.audit) != 0 {
					t.Fatalf("a refused token was issued or audited: %q %+v %q", raw, world.issued, world.audit)
				}
				return
			}
			if want := []string{"api token 41 (" + string(tc.input.Scope) + ") issued for agent 7 by user 1"}; raw != "fl_pat_secret" || !slices.Equal(world.audit, want) {
				t.Fatalf("raw = %q, audit = %q, want %q", raw, world.audit, want)
			}
		})
	}
}

func TestRevokeTokenOnlyForAnAgent(t *testing.T) {
	world, service := newAgentWorld()

	if err := service.RevokeToken(t.Context(), 1, 1, 41); !errors.Is(err, agent.ErrNotFound) {
		t.Fatalf("revoke a person's token err = %v, want ErrNotFound", err)
	}
	if err := service.RevokeToken(t.Context(), 1, 7, 41); err != nil {
		t.Fatal(err)
	}
	if want := []string{"api token 41 of agent 7 revoked by user 1"}; !slices.Equal(world.audit, want) {
		t.Fatalf("audit = %q, want %q", world.audit, want)
	}
}
