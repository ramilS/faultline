package auth_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/ramilS/faultline/internal/auth"
)

func agentAccount() auth.User {
	return auth.User{ID: 7, Email: auth.AgentEmail("x1"), Name: "Bot", Role: auth.RoleMember, Kind: auth.KindAgent}
}

func TestAnAgentKeepsItsRoleAndHasNoPassword(t *testing.T) {
	users := &fakeUserRepository{byID: map[int64]auth.User{7: agentAccount(), 8: {ID: 8, Role: auth.RoleMember, Kind: auth.KindHuman}}}
	admin := auth.NewAdministration(users, &fakeSessionRepository{}, auth.ServiceOptions{})

	if _, err := admin.SetRole(t.Context(), 1, 7, auth.RoleOwner); !errors.Is(err, auth.ErrAgentAccount) {
		t.Errorf("SetRole err = %v, want ErrAgentAccount", err)
	}
	if err := admin.SetPassword(t.Context(), 7, "correct-horse-battery"); !errors.Is(err, auth.ErrAgentAccount) {
		t.Errorf("SetPassword err = %v, want ErrAgentAccount", err)
	}
	if users.updateCalls+users.passwordWrites != 0 {
		t.Errorf("the agent was changed: %d updates, %d passwords", users.updateCalls, users.passwordWrites)
	}
	if err := admin.SetPassword(t.Context(), 8, "correct-horse-battery"); err != nil {
		t.Errorf("SetPassword of a person: %v", err)
	}
}

func TestDisablingAnAgentIsAudited(t *testing.T) {
	var audit []string
	users := &fakeUserRepository{byID: map[int64]auth.User{7: agentAccount(), 8: {ID: 8, Role: auth.RoleMember, Kind: auth.KindHuman}}}
	admin := auth.NewAdministration(users, &fakeSessionRepository{}, auth.ServiceOptions{Audit: func(line string) { audit = append(audit, line) }})

	for _, step := range []struct {
		id          int64
		deactivated bool
	}{{7, true}, {7, false}, {8, true}} {
		if _, err := admin.SetDeactivated(t.Context(), 1, step.id, step.deactivated); err != nil {
			t.Fatal(err)
		}
	}

	if want := []string{"agent 7 disabled, its tokens revoked, by user 1", "agent 7 enabled by user 1"}; !slices.Equal(audit, want) {
		t.Errorf("audit = %q, want %q", audit, want)
	}
}

func TestNobodyElseGetsAnAgentsAddress(t *testing.T) {
	users := &fakeUserRepository{}
	admin := auth.NewAdministration(users, &fakeSessionRepository{}, auth.ServiceOptions{Invites: &fakeInvites{}})

	if _, err := admin.Create(t.Context(), "Eve@Agents.Invalid", "Eve", "correct-horse-battery", auth.RoleMember); !errors.Is(err, auth.ErrEmailInvalid) {
		t.Errorf("Create err = %v, want ErrEmailInvalid", err)
	}
	if _, _, err := admin.CreateInvite(t.Context(), 1, "eve@agents.invalid", nil, time.Hour); !errors.Is(err, auth.ErrEmailInvalid) {
		t.Errorf("CreateInvite err = %v, want ErrEmailInvalid", err)
	}
	if len(users.created) != 0 {
		t.Errorf("created = %+v", users.created)
	}
}
