//go:build integration

package app

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

const (
	oauthVerifier = "integration-verifier-0123456789-0123456789-abcdef"
	oauthRedirect = "http://127.0.0.1:53124/callback"
)

type oauthTokens struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
	Scope        string `json:"scope"`
}

type oauthResponse struct {
	StatusCode int
	Header     http.Header
}

func oauthDo(t *testing.T, server *httptest.Server, request *http.Request) (oauthResponse, string) {
	t.Helper()
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatalf("%s %s: %v", request.Method, request.URL.Path, err)
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return oauthResponse{StatusCode: response.StatusCode, Header: response.Header}, strings.TrimSpace(string(body))
}

func oauthRequest(t *testing.T, server *httptest.Server, method, path, contentType, body string, cookie *http.Cookie) *http.Request {
	t.Helper()
	request, err := http.NewRequest(method, server.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatalf("build %s %s: %v", method, path, err)
	}
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	if cookie != nil {
		request.AddCookie(cookie)
		request.Header.Set("Origin", server.URL)
	}
	return request
}

func registerOAuthClient(t *testing.T, server *httptest.Server) string {
	t.Helper()
	response, body := oauthDo(t, server, oauthRequest(t, server, http.MethodPost, "/oauth/register", "application/json",
		`{"redirect_uris":["http://127.0.0.1/callback"],"client_name":"Claude Code","token_endpoint_auth_method":"client_secret_post"}`, nil))
	var registered map[string]any
	if err := json.Unmarshal([]byte(body), &registered); err != nil || response.StatusCode != http.StatusCreated || registered["token_endpoint_auth_method"] != "none" {
		t.Fatalf("register = %d %s", response.StatusCode, body)
	}
	return registered["client_id"].(string)
}

func authorizeQuery(clientID string) string {
	digest := sha256.Sum256([]byte(oauthVerifier))
	return url.Values{
		"response_type":         {"code"},
		"client_id":             {clientID},
		"redirect_uri":          {oauthRedirect},
		"state":                 {"state-1"},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(digest[:])},
		"code_challenge_method": {"S256"},
		"scope":                 {"mcp:read offline_access"},
	}.Encode()
}

func startOAuthRequest(t *testing.T, server *httptest.Server, query string) string {
	t.Helper()
	encoded, _ := json.Marshal(map[string]string{"query": query})
	request := oauthRequest(t, server, http.MethodPost, "/api/v1/oauth/requests", "application/json", string(encoded), nil)
	request.Header.Set("Origin", server.URL)
	response, body := oauthDo(t, server, request)
	var started struct {
		RequestID string `json:"rid"`
	}
	if err := json.Unmarshal([]byte(body), &started); err != nil || response.StatusCode != http.StatusCreated || started.RequestID == "" {
		t.Fatalf("start request = %d %s", response.StatusCode, body)
	}
	return started.RequestID
}

func approveOAuthRequest(t *testing.T, server *httptest.Server, fixture *memberFixture, clientID string) string {
	t.Helper()
	rid := startOAuthRequest(t, server, authorizeQuery(clientID))
	described := fixture.getJSON(t, server, "/api/v1/oauth/requests/"+rid)
	if described != `{"consent":{"client_name":"Claude Code","client_host":null,"verified":false,"redirect_host":"127.0.0.1","redirect_host_differs":false,"loopback_redirect":true,"requested_write":false}}` {
		t.Fatalf("consent = %s", described)
	}
	response, body := oauthDo(t, server, oauthRequest(t, server, http.MethodPost, "/api/v1/oauth/requests/"+rid+"/decision", "application/json", `{"approve":true,"access":"read"}`, fixture.cookie))
	var decided struct {
		Redirect string `json:"redirect"`
	}
	if err := json.Unmarshal([]byte(body), &decided); err != nil || response.StatusCode != http.StatusOK {
		t.Fatalf("decision = %d %s", response.StatusCode, body)
	}
	redirect, err := url.Parse(decided.Redirect)
	if err != nil || !strings.HasPrefix(decided.Redirect, oauthRedirect+"?") || redirect.Query().Get("state") != "state-1" || redirect.Query().Get("iss") != server.URL {
		t.Fatalf("approval redirect = %s", decided.Redirect)
	}
	return redirect.Query().Get("code")
}

func postTokenForm(t *testing.T, server *httptest.Server, form url.Values) (int, oauthTokens, string) {
	t.Helper()
	response, body := oauthDo(t, server, oauthRequest(t, server, http.MethodPost, "/oauth/token", "application/x-www-form-urlencoded", form.Encode(), nil))
	var tokens oauthTokens
	_ = json.Unmarshal([]byte(body), &tokens)
	return response.StatusCode, tokens, body
}

func exchangeOAuthCode(t *testing.T, server *httptest.Server, clientID, code string) (int, oauthTokens, string) {
	t.Helper()
	return postTokenForm(t, server, url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "client_id": {clientID},
		"redirect_uri": {oauthRedirect}, "code_verifier": {oauthVerifier}, "resource": {server.URL + "/mcp"},
	})
}

func refreshOAuthToken(t *testing.T, server *httptest.Server, clientID, refreshToken string) (int, oauthTokens, string) {
	t.Helper()
	return postTokenForm(t, server, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refreshToken}, "client_id": {clientID}})
}

func connectOAuthClient(t *testing.T, server *httptest.Server, fixture *memberFixture) (string, oauthTokens) {
	t.Helper()
	clientID := registerOAuthClient(t, server)
	status, tokens, body := exchangeOAuthCode(t, server, clientID, approveOAuthRequest(t, server, fixture, clientID))
	if status != http.StatusOK || tokens.TokenType != "Bearer" || tokens.ExpiresIn != 3600 || tokens.Scope != "mcp:read" ||
		!strings.HasPrefix(tokens.AccessToken, "fl_oat_") || !strings.HasPrefix(tokens.RefreshToken, "fl_ort_") {
		t.Fatalf("token exchange = %d %s", status, body)
	}
	return clientID, tokens
}

func mcpChallenge(t *testing.T, server *httptest.Server, token string) (int, string) {
	t.Helper()
	request := oauthRequest(t, server, http.MethodPost, "/mcp", "application/json", `{"jsonrpc":"2.0","id":1,"method":"ping"}`, nil)
	request.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response, _ := oauthDo(t, server, request)
	return response.StatusCode, response.Header.Get("WWW-Authenticate")
}

func TestOAuthClientConnectsWithTheURLAlone(t *testing.T) {
	server, fixture := startMemberServer(t, memberServerOptions{oauth: true})

	status, challenge := mcpChallenge(t, server, "")
	wantChallenge := `Bearer resource_metadata="` + server.URL + `/.well-known/oauth-protected-resource/mcp", scope="mcp:read"`
	if status != http.StatusUnauthorized || challenge != wantChallenge {
		t.Fatalf("anonymous /mcp = %d %q, want 401 %q", status, challenge, wantChallenge)
	}
	_, resourceMetadata := oauthDo(t, server, oauthRequest(t, server, http.MethodGet, "/.well-known/oauth-protected-resource/mcp", "", "", nil))
	if !strings.Contains(resourceMetadata, `"resource":"`+server.URL+`/mcp"`) || !strings.Contains(resourceMetadata, `"authorization_servers":["`+server.URL+`"]`) {
		t.Fatalf("protected resource metadata = %s", resourceMetadata)
	}
	_, serverMetadata := oauthDo(t, server, oauthRequest(t, server, http.MethodGet, "/.well-known/oauth-authorization-server", "", "", nil))
	if !strings.Contains(serverMetadata, `"issuer":"`+server.URL+`"`) || !strings.Contains(serverMetadata, `"client_id_metadata_document_supported":true`) {
		t.Fatalf("authorization server metadata = %s", serverMetadata)
	}

	clientID, tokens := connectOAuthClient(t, server, fixture)
	session := connectMCP(t, server, tokens.AccessToken)
	found, _ := callTool(t, session, "search_issues", map[string]any{})
	if titles := issueTitles(t, found); strings.Join(titles, ",") != "local" {
		t.Fatalf("search_issues titles = %v, want only the member's issue", titles)
	}

	personal := createAPIToken(t, server, fixture.cookie)
	if response := postMCP(t, server, personal.raw, ""); response.StatusCode != http.StatusOK {
		t.Fatalf("personal token next to oauth = %d: %s", response.StatusCode, response.body)
	}

	grants := fixture.getJSON(t, server, "/api/v1/oauth/grants")
	var listed struct {
		Grants []struct {
			ID         int64   `json:"id"`
			ClientName string  `json:"client_name"`
			ClientHost *string `json:"client_host"`
			Verified   bool    `json:"verified"`
			Scope      string  `json:"scope"`
			LastUsedAt *string `json:"last_used_at"`
		} `json:"grants"`
	}
	if err := json.Unmarshal([]byte(grants), &listed); err != nil || len(listed.Grants) != 1 || listed.Grants[0].ClientName != "Claude Code" || listed.Grants[0].Scope != "mcp:read" ||
		listed.Grants[0].ClientHost != nil || listed.Grants[0].Verified || listed.Grants[0].LastUsedAt == nil {
		t.Fatalf("connected apps = %s", grants)
	}

	response, body := oauthDo(t, server, oauthRequest(t, server, http.MethodPost, "/api/v1/oauth/grants/"+strconv.FormatInt(listed.Grants[0].ID, 10)+"/revoke", "", "", fixture.cookie))
	if response.StatusCode != http.StatusNoContent {
		t.Fatalf("revoke = %d %s", response.StatusCode, body)
	}
	if status, challenge := mcpChallenge(t, server, tokens.AccessToken); status != http.StatusUnauthorized || !strings.HasSuffix(challenge, `error="invalid_token"`) {
		t.Fatalf("/mcp after revoke = %d %q, want 401 invalid_token", status, challenge)
	}
	if status, _, body := refreshOAuthToken(t, server, clientID, tokens.RefreshToken); status != http.StatusBadRequest || body != `{"error":"invalid_grant"}` {
		t.Fatalf("refresh after revoke = %d %s, want invalid_grant", status, body)
	}
	if after := fixture.getJSON(t, server, "/api/v1/oauth/grants"); after != `{"grants":[]}` {
		t.Fatalf("connected apps after revoke = %s", after)
	}
}

func TestOAuthGrantWithWriteAccessCanUpdateIssues(t *testing.T) {
	server, fixture := startMemberServer(t, memberServerOptions{oauth: true})
	clientID := registerOAuthClient(t, server)
	query, _ := url.ParseQuery(authorizeQuery(clientID))
	query.Set("scope", "mcp:read mcp:write offline_access")
	rid := startOAuthRequest(t, server, query.Encode())
	if described := fixture.getJSON(t, server, "/api/v1/oauth/requests/"+rid); !strings.Contains(described, `"requested_write":true`) {
		t.Fatalf("consent = %s, want requested_write", described)
	}
	response, body := oauthDo(t, server, oauthRequest(t, server, http.MethodPost, "/api/v1/oauth/requests/"+rid+"/decision", "application/json", `{"approve":true,"access":"read_write"}`, fixture.cookie))
	var decided struct {
		Redirect string `json:"redirect"`
	}
	if err := json.Unmarshal([]byte(body), &decided); err != nil || response.StatusCode != http.StatusOK {
		t.Fatalf("decision = %d %s", response.StatusCode, body)
	}
	redirect, err := url.Parse(decided.Redirect)
	if err != nil {
		t.Fatalf("approval redirect = %s", decided.Redirect)
	}
	status, tokens, body := exchangeOAuthCode(t, server, clientID, redirect.Query().Get("code"))
	if status != http.StatusOK || tokens.Scope != "mcp:read mcp:write" {
		t.Fatalf("token exchange = %d %s", status, body)
	}
	if grants := fixture.getJSON(t, server, "/api/v1/oauth/grants"); !strings.Contains(grants, `"scope":"mcp:read mcp:write"`) {
		t.Fatalf("connected apps = %s", grants)
	}

	session := connectMCP(t, server, tokens.AccessToken)
	updated, isError := callTool(t, session, "update_issue", map[string]any{"issue_id": fixture.localIssue, "status": "resolved"})
	if isError || updated["issue"].(map[string]any)["status"] != "resolved" {
		t.Fatalf("update_issue over oauth = %v", updated)
	}
}

func TestOAuthReplaysRevokeTheGrant(t *testing.T) {
	server, fixture := startMemberServer(t, memberServerOptions{oauth: true})

	clientID := registerOAuthClient(t, server)
	code := approveOAuthRequest(t, server, fixture, clientID)
	_, first, _ := exchangeOAuthCode(t, server, clientID, code)
	if status, _, body := exchangeOAuthCode(t, server, clientID, code); status != http.StatusBadRequest || body != `{"error":"invalid_grant"}` {
		t.Fatalf("second code exchange = %d %s", status, body)
	}
	if status, _ := mcpChallenge(t, server, first.AccessToken); status != http.StatusUnauthorized {
		t.Fatalf("access token of a replayed code = %d, want 401", status)
	}

	ownClient, issued := connectOAuthClient(t, server, fixture)
	otherClient := registerOAuthClient(t, server)
	if status, _, body := refreshOAuthToken(t, server, otherClient, issued.RefreshToken); status != http.StatusBadRequest || body != `{"error":"invalid_grant"}` {
		t.Fatalf("refresh by another client = %d %s", status, body)
	}
	status, rotated, body := refreshOAuthToken(t, server, ownClient, issued.RefreshToken)
	if status != http.StatusOK || rotated.RefreshToken == issued.RefreshToken {
		t.Fatalf("refresh = %d %s", status, body)
	}
	if response := postMCP(t, server, rotated.AccessToken, ""); response.StatusCode != http.StatusOK {
		t.Fatalf("the rotated access token = %d %s, want 200", response.StatusCode, response.body)
	}
	if status, _, body := refreshOAuthToken(t, server, ownClient, issued.RefreshToken); status != http.StatusBadRequest || body != `{"error":"invalid_grant"}` {
		t.Fatalf("replayed refresh = %d %s", status, body)
	}
	if status, _ := mcpChallenge(t, server, rotated.AccessToken); status != http.StatusUnauthorized {
		t.Fatalf("access token of a replayed grant = %d, want 401", status)
	}
}

func TestOAuthTokensStopForADeactivatedUser(t *testing.T) {
	server, fixture := startMemberServer(t, memberServerOptions{oauth: true})
	clientID, tokens := connectOAuthClient(t, server, fixture)

	if _, err := fixture.pool.Exec(t.Context(), `UPDATE users SET deactivated_at = now() WHERE id = $1`, fixture.memberID); err != nil {
		t.Fatalf("deactivate: %v", err)
	}
	if status, challenge := mcpChallenge(t, server, tokens.AccessToken); status != http.StatusUnauthorized || !strings.HasSuffix(challenge, `error="invalid_token"`) {
		t.Fatalf("/mcp for a deactivated user = %d %q", status, challenge)
	}
	if status, _, body := refreshOAuthToken(t, server, clientID, tokens.RefreshToken); status != http.StatusBadRequest || body != `{"error":"invalid_grant"}` {
		t.Fatalf("refresh for a deactivated user = %d %s", status, body)
	}
}

func TestOAuthRefusesAMetadataDocumentOnAPrivateAddress(t *testing.T) {
	server, fixture := startMemberServer(t, memberServerOptions{oauth: true, notifyAllowPrivate: true})

	rid := startOAuthRequest(t, server, authorizeQuery("https://10.0.0.1/client.json"))
	if described := fixture.getJSON(t, server, "/api/v1/oauth/requests/"+rid); described != `{"refusal":{"message":"Faultline could not fetch the client's metadata document."}}` {
		t.Fatalf("request with a private metadata document = %s", described)
	}
}

func TestOAuthOffKeepsTheTokenChallenge(t *testing.T) {
	server, _ := startServerForMemberOfWebOnly(t)

	if status, challenge := mcpChallenge(t, server, ""); status != http.StatusUnauthorized || challenge != `Bearer realm="faultline"` {
		t.Fatalf("/mcp with oauth off = %d %q", status, challenge)
	}
	for _, path := range []string{"/.well-known/oauth-protected-resource/mcp", "/.well-known/oauth-authorization-server"} {
		if response, body := oauthDo(t, server, oauthRequest(t, server, http.MethodGet, path, "", "", nil)); response.StatusCode != http.StatusNotFound {
			t.Fatalf("GET %s with oauth off = %d %s", path, response.StatusCode, body)
		}
	}
}
