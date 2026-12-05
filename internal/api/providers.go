package api

import "net/http"

// NewProvidersHandler reports which sign-in methods the deployment offers. It
// is unauthenticated by necessity — the login page reads it before anyone has
// a session — and therefore says nothing beyond whether SSO is switched on,
// which provider it signs in with, and whether MCP clients can connect with
// OAuth, which the well-known metadata already tells anyone. An empty
// ssoProvider means SSO is off; ssoRequiredForMembers says members cannot
// sign in with a password, which the login page needs to know to hide the
// form, and is reported only while SSO is on.
func NewProvidersHandler(ssoProvider string, ssoRequiredForMembers, oauthEnabled bool) http.Handler {
	type ssoStatus struct {
		Enabled            bool   `json:"enabled"`
		Provider           string `json:"provider,omitempty"`
		RequiredForMembers bool   `json:"required_for_members,omitempty"`
	}
	type oauthStatus struct {
		Enabled bool `json:"enabled"`
	}
	type response struct {
		SSO   ssoStatus   `json:"sso"`
		OAuth oauthStatus `json:"mcp_oauth"`
	}
	body := response{SSO: ssoStatus{Enabled: ssoProvider != "", Provider: ssoProvider, RequiredForMembers: ssoProvider != "" && ssoRequiredForMembers}, OAuth: oauthStatus{Enabled: oauthEnabled}}
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		setAuthCacheControl(w)
		writeJSON(w, http.StatusOK, body)
	})
}
