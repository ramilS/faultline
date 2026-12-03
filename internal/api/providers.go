package api

import "net/http"

// NewProvidersHandler reports which sign-in methods the deployment offers. It
// is unauthenticated by necessity — the login page reads it before anyone has
// a session — and therefore says nothing beyond whether SSO is switched on,
// which provider it signs in with, and whether MCP clients can connect with
// OAuth, which the well-known metadata already tells anyone. An empty
// ssoProvider means SSO is off.
func NewProvidersHandler(ssoProvider string, oauthEnabled bool) http.Handler {
	type ssoStatus struct {
		Enabled  bool   `json:"enabled"`
		Provider string `json:"provider,omitempty"`
	}
	type oauthStatus struct {
		Enabled bool `json:"enabled"`
	}
	type response struct {
		SSO   ssoStatus   `json:"sso"`
		OAuth oauthStatus `json:"mcp_oauth"`
	}
	body := response{SSO: ssoStatus{Enabled: ssoProvider != "", Provider: ssoProvider}, OAuth: oauthStatus{Enabled: oauthEnabled}}
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		setAuthCacheControl(w)
		writeJSON(w, http.StatusOK, body)
	})
}
