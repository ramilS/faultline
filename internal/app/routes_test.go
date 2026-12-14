package app

import (
	"context"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ramilS/faultline/internal/api"
	"github.com/ramilS/faultline/internal/auth"
)

// Every route must state its authorization posture. This is the whole point of
// the table: the posture is data, so a test can enumerate it.
func TestEveryRouteDeclaresAGate(t *testing.T) {
	dependencies := testDependencies(t)
	for _, current := range routeTable(dependencies, testAuthHandler(t, dependencies)) {
		if current.gate == gateUnset {
			t.Errorf("route %q declares no authorization gate", current.pattern)
		}
	}
}

// A route registered without a declared gate must stop the process at boot.
// Serving it would mean serving unscoped data, and a panic at startup is the
// only failure mode that cannot be missed.
func TestRegisterPanicsOnUndeclaredGate(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("register accepted a route with no gate")
		}
	}()
	register(http.NewServeMux(), testAuthHandler(t, testDependencies(t)), []route{
		{pattern: "GET /api/v1/undeclared", handler: http.NotFoundHandler()},
	})
}

// A malformed API path must never be served as a success, regardless of
// which HTTP status the mux's path-cleaning redirect happens to use.
func TestMalformedDoubleSlashPathNeverSucceeds(t *testing.T) {
	handler := New(testDependencies(t))
	request := httptest.NewRequest(http.MethodGet, "/api//v1/projects", http.NoBody)
	recorder := httptest.NewRecorder()

	handler.ServeHTTP(recorder, request)

	if recorder.Code == http.StatusOK {
		t.Fatalf("double-slash API path returned 200, want a redirect or an error")
	}
	t.Logf("double-slash API path status = %d", recorder.Code)
}

// stubSSOProviders and stubIdentityLoginService satisfy api.SSOProviders
// and api.IdentityLoginService just well enough to build an *api.SSOHandler
// for routing tests — none of these tests ever invoke a handler.
type stubSSOProviders struct{}

func (stubSSOProviders) Providers(context.Context) ([]auth.ProviderSummary, error) {
	return []auth.ProviderSummary{{Slug: auth.ProviderGoogle, DisplayName: "Google"}}, nil
}

func (stubSSOProviders) Provider(context.Context, string) (api.SSOService, error) {
	return nil, auth.ErrNotFound
}

type stubIdentityLoginService struct{}

func (stubIdentityLoginService) LoginWithIdentity(context.Context, auth.IdentitySource, auth.IdentityClaims, auth.SessionClient) (auth.User, string, error) {
	return auth.User{}, "", nil
}

func (stubIdentityLoginService) AcceptInviteWithIdentity(context.Context, string, string, auth.IdentityClaims, auth.SessionClient) (auth.User, string, error) {
	return auth.User{}, "", nil
}

func testSSOHandler() *api.SSOHandler {
	return api.NewSSOHandler(stubSSOProviders{}, stubIdentityLoginService{}, nil, api.Options{})
}

func TestSSORoutes(t *testing.T) {
	cases := map[string]struct {
		dependencies Dependencies
		want         map[string]gate
	}{
		"nothing wired": {Dependencies{}, map[string]gate{"GET /api/v1/auth/providers": gatePublic}},
		"sign-in flow": {Dependencies{SSOHandler: testSSOHandler()}, map[string]gate{
			"GET /api/v1/auth/providers":    gatePublic,
			"GET /api/v1/auth/sso/start":    gatePublic,
			"GET /api/v1/auth/sso/callback": gatePublic,
		}},
		"provider management": {Dependencies{SSOProviderAdministration: &auth.ProviderDirectory{}}, map[string]gate{
			"GET /api/v1/auth/providers":                   gatePublic,
			"GET /api/v1/settings/sso-providers":           gateOwner,
			"POST /api/v1/settings/sso-providers":          gateOwner,
			"PUT /api/v1/settings/sso-providers/{slug}":    gateOwner,
			"DELETE /api/v1/settings/sso-providers/{slug}": gateOwner,
		}},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			routes := ssoRoutes(testCase.dependencies)
			got := map[string]gate{}
			for _, current := range routes {
				got[current.pattern] = current.gate
			}
			if !maps.Equal(got, testCase.want) {
				t.Fatalf("routes = %v, want %v", got, testCase.want)
			}
		})
	}
}
