package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/ramilS/faultline/internal/auth"
)

const ssoProviderBodyLimit = 32 << 10

type SSOProviderAdministration interface {
	List(ctx context.Context) ([]auth.ProviderView, error)
	CallbackURL() string
	Create(ctx context.Context, settings auth.ProviderSettings) (auth.ProviderView, error)
	Update(ctx context.Context, slug string, settings auth.ProviderSettings) (auth.ProviderView, error)
	Delete(ctx context.Context, slug string) error
}

type SSOProviderHandler struct {
	providers   SSOProviderAdministration
	reportError func(error)
}

func NewSSOProviderHandler(providers SSOProviderAdministration, options Options) *SSOProviderHandler {
	reportError := options.ReportError
	if reportError == nil {
		reportError = func(error) {}
	}
	return &SSOProviderHandler{providers: providers, reportError: reportError}
}

type ssoClaimMapping struct {
	Email         string `json:"email"`
	EmailVerified string `json:"email_verified"`
	Name          string `json:"name"`
	Domain        string `json:"domain"`
	Groups        string `json:"groups"`
}

type ssoProviderRequest struct {
	Slug           string          `json:"slug"`
	Name           string          `json:"name"`
	Issuer         string          `json:"issuer"`
	ClientID       string          `json:"client_id"`
	ClientSecret   string          `json:"client_secret"`
	Scopes         []string        `json:"scopes"`
	UseUserInfo    bool            `json:"use_userinfo"`
	Claims         ssoClaimMapping `json:"claims"`
	AllowedDomains []string        `json:"allowed_domains"`
	AllowedGroups  []string        `json:"allowed_groups"`
	LinkByEmail    bool            `json:"link_by_email"`
}

type ssoProviderResponse struct {
	Slug            string          `json:"slug"`
	Name            string          `json:"name"`
	Issuer          string          `json:"issuer"`
	ClientID        string          `json:"client_id"`
	ClientSecretSet bool            `json:"client_secret_set"`
	Scopes          []string        `json:"scopes"`
	UseUserInfo     bool            `json:"use_userinfo"`
	Claims          ssoClaimMapping `json:"claims"`
	AllowedDomains  []string        `json:"allowed_domains"`
	AllowedGroups   []string        `json:"allowed_groups"`
	LinkByEmail     bool            `json:"link_by_email"`
	Source          string          `json:"source"`
	CreatedAt       *time.Time      `json:"created_at"`
	UpdatedAt       *time.Time      `json:"updated_at"`
}

type ssoProviderListResponse struct {
	CallbackURL string                `json:"callback_url"`
	Providers   []ssoProviderResponse `json:"providers"`
}

func (h *SSOProviderHandler) List(w http.ResponseWriter, r *http.Request) {
	views, err := h.providers.List(r.Context())
	if err != nil {
		h.reportError(fmt.Errorf("list sso providers: %w", err))
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	body := ssoProviderListResponse{CallbackURL: h.providers.CallbackURL(), Providers: make([]ssoProviderResponse, 0, len(views))}
	for _, view := range views {
		body.Providers = append(body.Providers, ssoProviderView(view))
	}
	writeJSON(w, http.StatusOK, body)
}

func (h *SSOProviderHandler) Create(w http.ResponseWriter, r *http.Request) {
	settings, ok := decodeSSOProvider(w, r)
	if !ok {
		return
	}
	view, err := h.providers.Create(r.Context(), settings)
	if err != nil {
		h.writeChangeError(w, "create", err)
		return
	}
	writeJSON(w, http.StatusCreated, ssoProviderView(view))
}

func (h *SSOProviderHandler) Update(w http.ResponseWriter, r *http.Request) {
	settings, ok := decodeSSOProvider(w, r)
	if !ok {
		return
	}
	slug := r.PathValue("slug")
	if settings.Slug != "" && settings.Slug != slug {
		writeError(w, http.StatusBadRequest, "slug cannot change")
		return
	}
	view, err := h.providers.Update(r.Context(), slug, settings)
	if err != nil {
		h.writeChangeError(w, "update", err)
		return
	}
	writeJSON(w, http.StatusOK, ssoProviderView(view))
}

func (h *SSOProviderHandler) Delete(w http.ResponseWriter, r *http.Request) {
	if err := h.providers.Delete(r.Context(), r.PathValue("slug")); err != nil {
		h.writeChangeError(w, "delete", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// writeChangeError keeps discovery failures generic: the provider's response
// body is the operator's to read in the log, not something to echo back.
func (h *SSOProviderHandler) writeChangeError(w http.ResponseWriter, action string, err error) {
	switch {
	case errors.Is(err, auth.ErrInvalidProvider):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, auth.ErrIssuerImmutable):
		writeError(w, http.StatusBadRequest, "the issuer cannot change; delete the provider and add it again")
	case errors.Is(err, auth.ErrNotFound):
		writeError(w, http.StatusNotFound, "provider not found")
	case errors.Is(err, auth.ErrConflict):
		writeError(w, http.StatusConflict, "a provider with this slug already exists")
	case errors.Is(err, auth.ErrProviderReadOnly):
		writeError(w, http.StatusConflict, "this provider is configured in the environment")
	case errors.Is(err, auth.ErrCallbackURLUnknown):
		writeError(w, http.StatusConflict, "set FAULTLINE_PUBLIC_URL or FAULTLINE_OIDC_REDIRECT_URL before adding a provider")
	case errors.Is(err, auth.ErrProviderUnavailable):
		h.reportError(fmt.Errorf("%s sso provider: %w", action, err))
		writeError(w, http.StatusUnprocessableEntity, "the issuer did not answer OpenID Connect discovery")
	default:
		h.reportError(fmt.Errorf("%s sso provider: %w", action, err))
		writeError(w, http.StatusInternalServerError, "internal server error")
	}
}

func decodeSSOProvider(w http.ResponseWriter, r *http.Request) (auth.ProviderSettings, bool) {
	if !declaredJSONBody(r) {
		writeError(w, http.StatusBadRequest, "invalid request")
		return auth.ProviderSettings{}, false
	}
	var input ssoProviderRequest
	if err := decodeSingleJSON(w, r, ssoProviderBodyLimit, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return auth.ProviderSettings{}, false
	}
	return auth.ProviderSettings{
		Slug:         input.Slug,
		DisplayName:  input.Name,
		Issuer:       input.Issuer,
		ClientID:     input.ClientID,
		ClientSecret: input.ClientSecret,
		Scopes:       input.Scopes,
		UseUserInfo:  input.UseUserInfo,
		Claims: auth.ClaimMapping{
			Email:         input.Claims.Email,
			EmailVerified: input.Claims.EmailVerified,
			Name:          input.Claims.Name,
			Domain:        input.Claims.Domain,
			Groups:        input.Claims.Groups,
		},
		AllowedDomains: input.AllowedDomains,
		AllowedGroups:  input.AllowedGroups,
		LinkByEmail:    input.LinkByEmail,
	}, true
}

func ssoProviderView(view auth.ProviderView) ssoProviderResponse {
	settings := view.Settings
	return ssoProviderResponse{
		Slug:            settings.Slug,
		Name:            settings.DisplayName,
		Issuer:          settings.Issuer,
		ClientID:        settings.ClientID,
		ClientSecretSet: view.ClientSecretSet,
		Scopes:          nonNilStrings(settings.Scopes),
		UseUserInfo:     settings.UseUserInfo,
		Claims: ssoClaimMapping{
			Email:         settings.Claims.Email,
			EmailVerified: settings.Claims.EmailVerified,
			Name:          settings.Claims.Name,
			Domain:        settings.Claims.Domain,
			Groups:        settings.Claims.Groups,
		},
		AllowedDomains: nonNilStrings(settings.AllowedDomains),
		AllowedGroups:  nonNilStrings(settings.AllowedGroups),
		LinkByEmail:    settings.LinkByEmail,
		Source:         string(view.Source),
		CreatedAt:      view.CreatedAt,
		UpdatedAt:      view.UpdatedAt,
	}
}
