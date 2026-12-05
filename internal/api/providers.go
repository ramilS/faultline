package api

import (
	"fmt"
	"net/http"
)

// NewProvidersHandler reports which sign-in methods the deployment offers. It
// is unauthenticated by necessity — the login page reads it before anyone has
// a session — and therefore says nothing beyond whether SSO is switched on,
// each provider's slug and display name, and whether MCP clients can connect
// with OAuth, which the well-known metadata already tells anyone. Issuers,
// client ids and allowlists stay private. sso.provider is the first
// provider's slug, kept for clients written when one provider was the limit.
// ssoRequiredForMembers says members cannot sign in with a password, which
// the login page needs to know to hide the form, and is reported only while
// SSO is on. providers may be nil when SSO cannot be configured at all.
func NewProvidersHandler(providers SSOProviders, ssoRequiredForMembers, oauthEnabled bool, options Options) http.Handler {
	type providerEntry struct {
		Slug string `json:"slug"`
		Name string `json:"name"`
	}
	type ssoStatus struct {
		Enabled            bool            `json:"enabled"`
		Provider           string          `json:"provider,omitempty"`
		Providers          []providerEntry `json:"providers"`
		RequiredForMembers bool            `json:"required_for_members,omitempty"`
	}
	type oauthStatus struct {
		Enabled bool `json:"enabled"`
	}
	type response struct {
		SSO   ssoStatus   `json:"sso"`
		OAuth oauthStatus `json:"mcp_oauth"`
	}
	reportError := options.ReportError
	if reportError == nil {
		reportError = func(error) {}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		setAuthCacheControl(w)
		sso := ssoStatus{Providers: []providerEntry{}}
		if providers != nil {
			summaries, err := providers.Providers(r.Context())
			if err != nil {
				reportError(fmt.Errorf("list sign-in providers: %w", err))
				writeError(w, http.StatusInternalServerError, "internal server error")
				return
			}
			for _, summary := range summaries {
				sso.Providers = append(sso.Providers, providerEntry{Slug: summary.Slug, Name: summary.DisplayName})
			}
		}
		if len(sso.Providers) > 0 {
			sso.Enabled = true
			sso.Provider = sso.Providers[0].Slug
			sso.RequiredForMembers = ssoRequiredForMembers
		}
		writeJSON(w, http.StatusOK, response{SSO: sso, OAuth: oauthStatus{Enabled: oauthEnabled}})
	})
}
