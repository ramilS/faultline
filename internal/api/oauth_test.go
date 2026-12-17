package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/api"
	"github.com/ramilS/faultline/internal/apitoken"
	"github.com/ramilS/faultline/internal/auth"
	"github.com/ramilS/faultline/internal/oauth"
)

type stubOAuthService struct {
	exchange     oauth.CodeExchange
	exchangeErr  error
	registration oauth.Registration
	registerErr  error
	authUser     auth.User
	authErr      error
	decision     *oauth.Decision
	noDocuments  bool
}

func (s *stubOAuthService) Issuer() string                   { return "https://faultline.example" }
func (s *stubOAuthService) Resource() string                 { return "https://faultline.example/mcp" }
func (s *stubOAuthService) MetadataDocumentsSupported() bool { return !s.noDocuments }
func (s *stubOAuthService) StartRequest(context.Context, string) (string, error) {
	return "rid", nil
}
func (s *stubOAuthService) Describe(context.Context, int64, string) (oauth.Consent, *oauth.Refusal, error) {
	return oauth.Consent{}, nil, nil
}
func (s *stubOAuthService) Decide(_ context.Context, _ int64, _ string, decision oauth.Decision) (string, *oauth.Refusal, error) {
	if decision.Approve {
		if _, err := oauth.GrantScope(decision.Access); err != nil {
			return "", nil, err
		}
	}
	s.decision = &decision
	return "", nil, nil
}
func (s *stubOAuthService) ExchangeCode(_ context.Context, exchange oauth.CodeExchange) (oauth.TokenPair, error) {
	s.exchange = exchange
	if s.exchangeErr != nil {
		return oauth.TokenPair{}, s.exchangeErr
	}
	return oauth.TokenPair{AccessToken: "fl_oat_a", RefreshToken: "fl_ort_r", ExpiresIn: time.Hour, Scope: oauth.ScopeRead}, nil
}
func (s *stubOAuthService) Refresh(context.Context, oauth.RefreshExchange) (oauth.TokenPair, error) {
	return oauth.TokenPair{}, oauth.ErrInvalidGrant
}
func (s *stubOAuthService) Register(_ context.Context, registration oauth.Registration) (oauth.Client, error) {
	s.registration = registration
	if s.registerErr != nil {
		return oauth.Client{}, s.registerErr
	}
	return oauth.Client{ClientID: "abc", Kind: oauth.ClientKindDynamic, Name: registration.ClientName, RedirectURIs: registration.RedirectURIs, CreatedAt: time.Unix(1700000000, 0)}, nil
}
func (s *stubOAuthService) Authenticate(context.Context, string) (oauth.Access, error) {
	return oauth.Access{User: s.authUser, Scope: oauth.ScopeRead}, s.authErr
}
func (s *stubOAuthService) ListConnectedApps(context.Context, int64) ([]oauth.ConnectedApp, error) {
	return nil, nil
}
func (s *stubOAuthService) RevokeConnectedApp(context.Context, int64, int64) error { return nil }

func TestAuthorizationServerMetadataDocument(t *testing.T) {
	handler := api.NewOAuthHandler(&stubOAuthService{}, api.Options{})
	recorder := httptest.NewRecorder()
	handler.AuthorizationServerMetadata(recorder, httptest.NewRequest(http.MethodGet, api.AuthorizationServerMetadataPath, http.NoBody))

	want := `{"issuer":"https://faultline.example","authorization_endpoint":"https://faultline.example/oauth/authorize",` +
		`"token_endpoint":"https://faultline.example/oauth/token","registration_endpoint":"https://faultline.example/oauth/register",` +
		`"scopes_supported":["mcp:read","mcp:write","mcp:admin"],"response_types_supported":["code"],"grant_types_supported":["authorization_code","refresh_token"],` +
		`"token_endpoint_auth_methods_supported":["none"],"code_challenge_methods_supported":["S256"],` +
		`"client_id_metadata_document_supported":true,"authorization_response_iss_parameter_supported":true}`
	if recorder.Code != http.StatusOK || strings.TrimSpace(recorder.Body.String()) != want {
		t.Fatalf("metadata = %d %s", recorder.Code, recorder.Body)
	}
	if recorder.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("metadata CORS = %q", recorder.Header().Get("Access-Control-Allow-Origin"))
	}
}

func TestAuthorizationServerMetadataStopsAdvertisingMetadataDocumentsWhenOff(t *testing.T) {
	handler := api.NewOAuthHandler(&stubOAuthService{noDocuments: true}, api.Options{})
	recorder := httptest.NewRecorder()
	handler.AuthorizationServerMetadata(recorder, httptest.NewRequest(http.MethodGet, api.AuthorizationServerMetadataPath, http.NoBody))

	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `"client_id_metadata_document_supported":false`) {
		t.Fatalf("metadata = %d %s", recorder.Code, recorder.Body)
	}
}

func TestProtectedResourceMetadataNamesTheMCPResource(t *testing.T) {
	handler := api.NewOAuthHandler(&stubOAuthService{}, api.Options{})
	recorder := httptest.NewRecorder()
	handler.ProtectedResourceMetadata().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, api.ProtectedResourceMetadataPath, http.NoBody))
	var body map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("body %s: %v", recorder.Body, err)
	}
	servers, _ := body["authorization_servers"].([]any)
	if scopes, _ := json.Marshal(body["scopes_supported"]); string(scopes) != `["mcp:read","mcp:write","mcp:admin"]` {
		t.Fatalf("protected resource scopes = %s", scopes)
	}
	if body["resource"] != "https://faultline.example/mcp" || len(servers) != 1 || servers[0] != "https://faultline.example" {
		t.Fatalf("protected resource metadata = %s", recorder.Body)
	}
}

func postToken(handler *api.OAuthHandler, contentType, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, api.OAuthTokenPath, strings.NewReader(body))
	request.Header.Set("Content-Type", contentType)
	recorder := httptest.NewRecorder()
	handler.Token(recorder, request)
	return recorder
}

func TestTokenEndpointWireShape(t *testing.T) {
	form := url.Values{"grant_type": {"authorization_code"}, "code": {"c"}, "client_id": {"abc"}, "code_verifier": {"v"}, "redirect_uri": {"http://127.0.0.1/cb"}, "resource": {"https://faultline.example/mcp"}}
	cases := map[string]struct {
		contentType string
		body        string
		serviceErr  error
		wantStatus  int
		wantBody    string
	}{
		"issued":           {"application/x-www-form-urlencoded", form.Encode(), nil, 200, `{"access_token":"fl_oat_a","token_type":"Bearer","expires_in":3600,"refresh_token":"fl_ort_r","scope":"mcp:read"}`},
		"invalid grant":    {"application/x-www-form-urlencoded", form.Encode(), oauth.ErrInvalidGrant, 400, `{"error":"invalid_grant"}`},
		"json body":        {"application/json", `{"grant_type":"authorization_code"}`, nil, 400, `{"error":"invalid_request","error_description":"the body must be a single-valued application/x-www-form-urlencoded form"}`},
		"repeated param":   {"application/x-www-form-urlencoded", form.Encode() + "&code=d", nil, 400, `{"error":"invalid_request","error_description":"the body must be a single-valued application/x-www-form-urlencoded form"}`},
		"password grant":   {"application/x-www-form-urlencoded", "grant_type=password&username=a&password=b", nil, 400, `{"error":"unsupported_grant_type"}`},
		"missing grant":    {"application/x-www-form-urlencoded", "code=c", nil, 400, `{"error":"invalid_request","error_description":"a required parameter is missing"}`},
		"replayed refresh": {"application/x-www-form-urlencoded", "grant_type=refresh_token&refresh_token=x&client_id=abc", nil, 400, `{"error":"invalid_grant"}`},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			service := &stubOAuthService{exchangeErr: testCase.serviceErr}
			recorder := postToken(api.NewOAuthHandler(service, api.Options{}), testCase.contentType, testCase.body)
			if recorder.Code != testCase.wantStatus || strings.TrimSpace(recorder.Body.String()) != testCase.wantBody {
				t.Fatalf("token = %d %s, want %d %s", recorder.Code, recorder.Body, testCase.wantStatus, testCase.wantBody)
			}
			if recorder.Header().Get("Cache-Control") != "no-store" || recorder.Header().Get("Access-Control-Allow-Origin") != "*" {
				t.Fatalf("token headers = %v", recorder.Header())
			}
			if name == "issued" && (service.exchange.Code != "c" || service.exchange.ClientID != "abc" || service.exchange.CodeVerifier != "v" ||
				service.exchange.RedirectURI != "http://127.0.0.1/cb" || service.exchange.Resource != "https://faultline.example/mcp") {
				t.Fatalf("exchange passed to the service = %+v", service.exchange)
			}
		})
	}
}

func TestRegisterAlwaysRegistersAPublicClient(t *testing.T) {
	service := &stubOAuthService{}
	request := httptest.NewRequest(http.MethodPost, api.OAuthRegisterPath, strings.NewReader(
		`{"redirect_uris":["http://localhost:4000/cb"],"client_name":"Cursor","token_endpoint_auth_method":"client_secret_basic","grant_types":["authorization_code"]}`))
	request.Header.Set("Content-Type", "application/json; charset=utf-8")
	recorder := httptest.NewRecorder()
	api.NewOAuthHandler(service, api.Options{}).Register(recorder, request)

	want := `{"client_id":"abc","client_id_issued_at":1700000000,"client_name":"Cursor","redirect_uris":["http://localhost:4000/cb"],` +
		`"token_endpoint_auth_method":"none","grant_types":["authorization_code","refresh_token"],"response_types":["code"],"scope":"mcp:read mcp:write mcp:admin"}`
	if recorder.Code != http.StatusCreated || strings.TrimSpace(recorder.Body.String()) != want {
		t.Fatalf("register = %d %s", recorder.Code, recorder.Body)
	}

	service.registerErr = oauth.ErrInvalidRedirectURI
	request = httptest.NewRequest(http.MethodPost, api.OAuthRegisterPath, strings.NewReader(`{"redirect_uris":["http://app.example/cb"]}`))
	request.Header.Set("Content-Type", "application/json")
	recorder = httptest.NewRecorder()
	api.NewOAuthHandler(service, api.Options{}).Register(recorder, request)
	if recorder.Code != http.StatusBadRequest || !strings.HasPrefix(recorder.Body.String(), `{"error":"invalid_redirect_uri"`) {
		t.Fatalf("register with a plain-http redirect = %d %s", recorder.Code, recorder.Body)
	}
}

func TestStartRequestRequiresTheDashboardOrigin(t *testing.T) {
	handler := api.NewOAuthHandler(&stubOAuthService{}, api.Options{})
	for origin, want := range map[string]int{"": http.StatusForbidden, "https://evil.example": http.StatusForbidden, "http://example.com": http.StatusCreated} {
		request := httptest.NewRequest(http.MethodPost, "/api/v1/oauth/requests", strings.NewReader(`{"query":"client_id=x"}`))
		request.Header.Set("Content-Type", "application/json")
		if origin != "" {
			request.Header.Set("Origin", origin)
		}
		recorder := httptest.NewRecorder()
		handler.StartRequest(recorder, request)
		if recorder.Code != want {
			t.Errorf("origin %q = %d %s, want %d", origin, recorder.Code, recorder.Body, want)
		}
	}
}

type allowAllScopes struct{}

func (allowAllScopes) ScopeFor(context.Context, auth.User) (access.Scope, error) {
	return access.Unrestricted(), nil
}

type refusingAPITokens struct{ api.APITokenService }

func (refusingAPITokens) Authenticate(context.Context, string) (apitoken.Access, error) {
	return apitoken.Access{}, apitoken.ErrUnauthorized
}

func TestMCPChallengePointsAtTheResourceMetadataWhenOAuthIsOn(t *testing.T) {
	oauthAccessToken := "fl_oat_" + strings.Repeat("A", 43) + "_" + strings.Repeat("B", 43)
	cases := map[string]struct {
		oauth         bool
		token         string
		wantChallenge string
	}{
		"oauth on, no token":     {true, "", `Bearer resource_metadata="https://faultline.example/.well-known/oauth-protected-resource/mcp", scope="mcp:read"`},
		"oauth on, bad pat":      {true, "fl_pat_nope", `Bearer resource_metadata="https://faultline.example/.well-known/oauth-protected-resource/mcp", scope="mcp:read", error="invalid_token"`},
		"oauth on, bad oauth":    {true, oauthAccessToken, `Bearer resource_metadata="https://faultline.example/.well-known/oauth-protected-resource/mcp", scope="mcp:read", error="invalid_token"`},
		"oauth off, no token":    {false, "", `Bearer realm="faultline"`},
		"oauth off, oauth token": {false, oauthAccessToken, `Bearer realm="faultline"`},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			dependencies := api.MCPDependencies{Tokens: refusingAPITokens{}, Scopes: allowAllScopes{}}
			if testCase.oauth {
				dependencies.OAuth = &stubOAuthService{authErr: oauth.ErrUnauthorized}
			}
			request := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
			if testCase.token != "" {
				request.Header.Set("Authorization", "Bearer "+testCase.token)
			}
			recorder := httptest.NewRecorder()
			api.NewMCPHandler(dependencies, api.Options{}).ServeHTTP(recorder, request)
			if recorder.Code != http.StatusUnauthorized || recorder.Header().Get("WWW-Authenticate") != testCase.wantChallenge {
				t.Fatalf("mcp = %d, WWW-Authenticate %q, want %q", recorder.Code, recorder.Header().Get("WWW-Authenticate"), testCase.wantChallenge)
			}
		})
	}
}

func TestDecisionGrantsTheChosenAccess(t *testing.T) {
	cases := map[string]struct {
		role       auth.Role
		body       string
		wantStatus int
		want       *oauth.Decision
	}{
		"read":                      {auth.RoleMember, `{"approve":true,"access":"read"}`, http.StatusOK, &oauth.Decision{Approve: true, Access: oauth.AccessRead}},
		"read and write":            {auth.RoleMember, `{"approve":true,"access":"read_write"}`, http.StatusOK, &oauth.Decision{Approve: true, Access: oauth.AccessReadWrite}},
		"admin by an owner":         {auth.RoleOwner, `{"approve":true,"access":"admin"}`, http.StatusOK, &oauth.Decision{Approve: true, Access: oauth.AccessAdmin}},
		"admin by a member":         {auth.RoleMember, `{"approve":true,"access":"admin"}`, http.StatusForbidden, nil},
		"unknown access":            {auth.RoleOwner, `{"approve":true,"access":"root"}`, http.StatusBadRequest, nil},
		"approval without a choice": {auth.RoleOwner, `{"approve":true}`, http.StatusBadRequest, nil},
		"denial":                    {auth.RoleMember, `{"approve":false}`, http.StatusOK, &oauth.Decision{}},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			service := &stubOAuthService{}
			handler := api.NewOAuthHandler(service, api.Options{})
			request := httptest.NewRequest(http.MethodPost, "/api/v1/oauth/requests/rid/decision", strings.NewReader(testCase.body))
			request.Header.Set("Content-Type", "application/json")
			request.SetPathValue("rid", "rid")
			request = request.WithContext(api.ContextWithUser(request.Context(), auth.User{ID: 3, Role: testCase.role}))
			recorder := httptest.NewRecorder()
			handler.Decide(recorder, request)
			if recorder.Code != testCase.wantStatus || !reflect.DeepEqual(service.decision, testCase.want) {
				t.Fatalf("Decide(%s) = %d, decision %+v; want %d, %+v", testCase.body, recorder.Code, service.decision, testCase.wantStatus, testCase.want)
			}
		})
	}
}
