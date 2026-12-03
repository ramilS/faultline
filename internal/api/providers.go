package api

import "net/http"

// NewProvidersHandler reports which sign-in methods the deployment offers. It
// is unauthenticated by necessity — the login page reads it before anyone has
// a session — and therefore says nothing beyond whether SSO is switched on and
// which provider it signs in with. An empty ssoProvider means SSO is off.
func NewProvidersHandler(ssoProvider string) http.Handler {
	type ssoStatus struct {
		Enabled  bool   `json:"enabled"`
		Provider string `json:"provider,omitempty"`
	}
	type response struct {
		SSO ssoStatus `json:"sso"`
	}
	body := response{SSO: ssoStatus{Enabled: ssoProvider != "", Provider: ssoProvider}}
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		setAuthCacheControl(w)
		writeJSON(w, http.StatusOK, body)
	})
}
