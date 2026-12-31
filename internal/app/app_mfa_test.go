package app

import (
	"testing"

	"github.com/ramilS/faultline/internal/auth"
)

func TestMFARoutesActOnTheCallerExceptTheOwnersReset(t *testing.T) {
	dependencies := testDependencies(t)
	dependencies.MFAService = auth.NewMFA(nil, nil, nil, auth.ServiceOptions{})
	want := map[string]gate{
		"GET /api/v1/auth/mfa":                 gateSession,
		"POST /api/v1/auth/mfa/setup":          gateSession,
		"POST /api/v1/auth/mfa/enable":         gateSession,
		"POST /api/v1/auth/mfa/recovery-codes": gateSession,
		"POST /api/v1/auth/mfa/disable":        gateSession,
		"DELETE /api/v1/users/{id}/mfa":        gateOwner,
	}
	want["POST /api/v1/auth/login/mfa"] = gatePublic
	found := map[string]gate{}
	for _, current := range routeTable(dependencies, nil) {
		if _, ok := want[current.pattern]; ok {
			found[current.pattern] = current.gate
		}
	}
	for pattern, expected := range want {
		if got, ok := found[pattern]; !ok || got != expected {
			t.Errorf("route %q registered %v with gate %v, want %v", pattern, ok, got, expected)
		}
	}
}

func TestAccountRoutesNeedOnlyASession(t *testing.T) {
	want := map[string]bool{"PATCH /api/v1/auth/me": true, "GET /api/v1/auth/groups": true}
	for _, current := range routeTable(testDependencies(t), nil) {
		if want[current.pattern] && current.gate == gateSession {
			delete(want, current.pattern)
		}
	}
	if len(want) != 0 {
		t.Errorf("routes missing or not open to every session: %v", want)
	}
}

func TestMFARoutesAreAbsentWithoutAnMFAService(t *testing.T) {
	if routes := mfaRoutes(testDependencies(t)); len(routes) != 0 {
		t.Fatalf("mfa routes = %v, want none", routes)
	}
}
