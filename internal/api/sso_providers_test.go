package api_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ramilS/faultline/internal/api"
	"github.com/ramilS/faultline/internal/auth"
)

type stubSSOAdministration struct {
	views    []auth.ProviderView
	err      error
	received auth.ProviderSettings
	slug     string
}

func (s *stubSSOAdministration) List(context.Context) ([]auth.ProviderView, error) {
	return s.views, s.err
}

func (s *stubSSOAdministration) CallbackURL() string {
	return "https://faultline.example/api/v1/auth/sso/callback"
}

func (s *stubSSOAdministration) Create(_ context.Context, settings auth.ProviderSettings) (auth.ProviderView, error) {
	s.received = settings
	return auth.ProviderView{Settings: settings, ClientSecretSet: true, Source: auth.ProviderSourceAPI}, s.err
}

func (s *stubSSOAdministration) Update(_ context.Context, slug string, settings auth.ProviderSettings) (auth.ProviderView, error) {
	s.slug, s.received = slug, settings
	return auth.ProviderView{Settings: settings, ClientSecretSet: true, Source: auth.ProviderSourceAPI}, s.err
}

func (s *stubSSOAdministration) Delete(_ context.Context, slug string) error {
	s.slug = slug
	return s.err
}

func serveSSOProviders(handler *api.SSOProviderHandler, method, target, body string) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/settings/sso-providers", handler.List)
	mux.HandleFunc("POST /api/v1/settings/sso-providers", handler.Create)
	mux.HandleFunc("PUT /api/v1/settings/sso-providers/{slug}", handler.Update)
	mux.HandleFunc("DELETE /api/v1/settings/sso-providers/{slug}", handler.Delete)
	request := httptest.NewRequest(method, target, strings.NewReader(body))
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, request)
	return recorder
}

func TestSSOProviderListNeverCarriesTheSecret(t *testing.T) {
	created := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	admin := &stubSSOAdministration{views: []auth.ProviderView{{
		Settings: auth.ProviderSettings{
			Slug: "corp", DisplayName: "Corp", Issuer: "https://idp.example", ClientID: "client",
			Claims: auth.ClaimMapping{Groups: "roles"}, AllowedGroups: []string{"eng"}, LinkByEmail: true,
		},
		ClientSecretSet: true, Source: auth.ProviderSourceAPI, CreatedAt: &created, UpdatedAt: &created,
	}}}

	recorder := serveSSOProviders(api.NewSSOProviderHandler(admin, api.Options{}), http.MethodGet, "/api/v1/settings/sso-providers", "")

	want := `{"callback_url":"https://faultline.example/api/v1/auth/sso/callback","providers":[{"slug":"corp","name":"Corp",` +
		`"issuer":"https://idp.example","client_id":"client","client_secret_set":true,"scopes":[],"use_userinfo":false,` +
		`"claims":{"email":"","email_verified":"","name":"","domain":"","groups":"roles"},"allowed_domains":[],` +
		`"allowed_groups":["eng"],"link_by_email":true,"source":"api","created_at":"2026-12-01T10:00:00Z","updated_at":"2026-12-01T10:00:00Z"}]}` + "\n"
	if recorder.Code != http.StatusOK || recorder.Body.String() != want {
		t.Fatalf("status = %d, body = %s\nwant %s", recorder.Code, recorder.Body.String(), want)
	}
	if strings.Contains(recorder.Body.String(), `"client_secret"`) {
		t.Fatal("the response carries a client_secret key")
	}
}

func TestSSOProviderCreateReadsTheWireFields(t *testing.T) {
	admin := &stubSSOAdministration{}
	body := `{"slug":"corp","name":"Corp","issuer":"https://idp.example","client_id":"client","client_secret":"s3cret",` +
		`"scopes":["groups"],"use_userinfo":true,"claims":{"email":"mail","email_verified":"mail_ok","name":"display","domain":"hd","groups":"roles"},` +
		`"allowed_domains":["corp.example"],"allowed_groups":["eng"],"link_by_email":true}`

	recorder := serveSSOProviders(api.NewSSOProviderHandler(admin, api.Options{}), http.MethodPost, "/api/v1/settings/sso-providers", body)

	if recorder.Code != http.StatusCreated {
		t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
	}
	got := admin.received
	if got.Slug != "corp" || got.DisplayName != "Corp" || got.ClientSecret != "s3cret" || !got.UseUserInfo || !got.LinkByEmail ||
		got.Claims != (auth.ClaimMapping{Email: "mail", EmailVerified: "mail_ok", Name: "display", Domain: "hd", Groups: "roles"}) ||
		len(got.Scopes) != 1 || len(got.AllowedDomains) != 1 || len(got.AllowedGroups) != 1 {
		t.Fatalf("settings = %+v", got)
	}
	if strings.Contains(recorder.Body.String(), "s3cret") {
		t.Fatal("the create response echoes the secret")
	}
}

func TestSSOProviderUpdateCannotRenameTheSlug(t *testing.T) {
	admin := &stubSSOAdministration{}
	handler := api.NewSSOProviderHandler(admin, api.Options{})

	renamed := serveSSOProviders(handler, http.MethodPut, "/api/v1/settings/sso-providers/corp", `{"slug":"other","name":"Corp"}`)
	if renamed.Code != http.StatusBadRequest || admin.slug != "" {
		t.Fatalf("status = %d, update reached %q; want 400 before the service", renamed.Code, admin.slug)
	}
	same := serveSSOProviders(handler, http.MethodPut, "/api/v1/settings/sso-providers/corp", `{"name":"Corp"}`)
	if same.Code != http.StatusOK || admin.slug != "corp" {
		t.Fatalf("status = %d, slug = %q; want the path's slug updated", same.Code, admin.slug)
	}
}

func TestSSOProviderErrorsMapToStatuses(t *testing.T) {
	cases := []struct {
		err        error
		wantStatus int
		wantBody   string
	}{
		{fmt.Errorf("%w: allow at least one domain or group", auth.ErrInvalidProvider), http.StatusBadRequest, "allow at least one domain or group"},
		{auth.ErrIssuerImmutable, http.StatusBadRequest, "the issuer cannot change"},
		{auth.ErrNotFound, http.StatusNotFound, "provider not found"},
		{auth.ErrConflict, http.StatusConflict, "already exists"},
		{auth.ErrProviderReadOnly, http.StatusConflict, "configured in the environment"},
		{auth.ErrCallbackURLUnknown, http.StatusConflict, "FAULTLINE_PUBLIC_URL"},
		{fmt.Errorf("%w: 404 body <html>secret page</html>", auth.ErrProviderUnavailable), http.StatusUnprocessableEntity, "did not answer OpenID Connect discovery"},
		{errors.New("database down"), http.StatusInternalServerError, "internal server error"},
	}
	for _, testCase := range cases {
		t.Run(testCase.err.Error(), func(t *testing.T) {
			handler := api.NewSSOProviderHandler(&stubSSOAdministration{err: testCase.err}, api.Options{})
			recorder := serveSSOProviders(handler, http.MethodDelete, "/api/v1/settings/sso-providers/corp", "")

			if recorder.Code != testCase.wantStatus || !strings.Contains(recorder.Body.String(), testCase.wantBody) {
				t.Fatalf("status = %d, body = %s; want %d with %q", recorder.Code, recorder.Body.String(), testCase.wantStatus, testCase.wantBody)
			}
			if strings.Contains(recorder.Body.String(), "secret page") {
				t.Fatal("the provider's response body reached the client")
			}
		})
	}
}
