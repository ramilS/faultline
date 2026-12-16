package api

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	mcpauth "github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/oauthex"

	"github.com/ramilS/faultline/internal/oauth"
)

const (
	oauthBodyLimit                  = 16 << 10
	ProtectedResourceMetadataPath   = "/.well-known/oauth-protected-resource/mcp"
	AuthorizationServerMetadataPath = "/.well-known/oauth-authorization-server"
	OAuthTokenPath                  = "/oauth/token" //nolint:gosec // G101: an endpoint path, not a credential.
	OAuthRegisterPath               = "/oauth/register"
	oauthAuthorizePath              = "/oauth/authorize"
	grantAuthorizationCode          = "authorization_code"
	grantRefreshToken               = "refresh_token"
)

type OAuthService interface {
	Issuer() string
	Resource() string
	MetadataDocumentsSupported() bool
	StartRequest(ctx context.Context, rawQuery string) (string, error)
	Describe(ctx context.Context, userID int64, requestID string) (oauth.Consent, *oauth.Refusal, error)
	Decide(ctx context.Context, userID int64, requestID string, decision oauth.Decision) (string, *oauth.Refusal, error)
	ExchangeCode(ctx context.Context, exchange oauth.CodeExchange) (oauth.TokenPair, error)
	Refresh(ctx context.Context, exchange oauth.RefreshExchange) (oauth.TokenPair, error)
	Register(ctx context.Context, registration oauth.Registration) (oauth.Client, error)
	Authenticate(ctx context.Context, raw string) (oauth.Access, error)
	ListConnectedApps(ctx context.Context, userID int64) ([]oauth.ConnectedApp, error)
	RevokeConnectedApp(ctx context.Context, userID, grantID int64) error
}

type OAuthHandler struct {
	service     OAuthService
	reportError func(error)
}

func NewOAuthHandler(service OAuthService, options Options) *OAuthHandler {
	reportError := options.ReportError
	if reportError == nil {
		reportError = func(error) {}
	}
	return &OAuthHandler{service: service, reportError: reportError}
}

func resourceMetadataURL(issuer string) string {
	return issuer + ProtectedResourceMetadataPath
}

func (h *OAuthHandler) ProtectedResourceMetadata() http.Handler {
	return mcpauth.ProtectedResourceMetadataHandler(&oauthex.ProtectedResourceMetadata{
		Resource:               h.service.Resource(),
		AuthorizationServers:   []string{h.service.Issuer()},
		ScopesSupported:        oauth.SupportedScopes(),
		BearerMethodsSupported: []string{"header"},
		ResourceName:           productName,
	})
}

type authorizationServerMetadata struct {
	Issuer                                     string   `json:"issuer"`
	AuthorizationEndpoint                      string   `json:"authorization_endpoint"`
	TokenEndpoint                              string   `json:"token_endpoint"`
	RegistrationEndpoint                       string   `json:"registration_endpoint"`
	ScopesSupported                            []string `json:"scopes_supported"`
	ResponseTypesSupported                     []string `json:"response_types_supported"`
	GrantTypesSupported                        []string `json:"grant_types_supported"`
	TokenEndpointAuthMethodsSupported          []string `json:"token_endpoint_auth_methods_supported"`
	CodeChallengeMethodsSupported              []string `json:"code_challenge_methods_supported"`
	ClientIDMetadataDocumentSupported          bool     `json:"client_id_metadata_document_supported"`
	AuthorizationResponseIssParameterSupported bool     `json:"authorization_response_iss_parameter_supported"`
}

func (h *OAuthHandler) AuthorizationServerMetadata(w http.ResponseWriter, r *http.Request) {
	if !allowPublicCORS(w, r, http.MethodGet) {
		return
	}
	issuer := h.service.Issuer()
	writeJSON(w, http.StatusOK, authorizationServerMetadata{
		Issuer:                                     issuer,
		AuthorizationEndpoint:                      issuer + oauthAuthorizePath,
		TokenEndpoint:                              issuer + OAuthTokenPath,
		RegistrationEndpoint:                       issuer + OAuthRegisterPath,
		ScopesSupported:                            oauth.SupportedScopes(),
		ResponseTypesSupported:                     []string{"code"},
		GrantTypesSupported:                        []string{grantAuthorizationCode, grantRefreshToken},
		TokenEndpointAuthMethodsSupported:          []string{"none"},
		CodeChallengeMethodsSupported:              []string{"S256"},
		ClientIDMetadataDocumentSupported:          h.service.MetadataDocumentsSupported(),
		AuthorizationResponseIssParameterSupported: true,
	})
}

func allowPublicCORS(w http.ResponseWriter, r *http.Request, method string) bool {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	if r.Method == http.MethodOptions {
		w.Header().Set("Access-Control-Allow-Methods", method+", OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, MCP-Protocol-Version")
		w.Header().Set("Access-Control-Max-Age", "600")
		w.WriteHeader(http.StatusNoContent)
		return false
	}
	if r.Method != method {
		w.Header().Set("Allow", method+", OPTIONS")
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return false
	}
	return true
}

type oauthErrorResponse struct {
	Error            string `json:"error"`
	ErrorDescription string `json:"error_description,omitempty"`
}

func writeOAuthError(w http.ResponseWriter, status int, code, description string) {
	writeJSON(w, status, oauthErrorResponse{Error: code, ErrorDescription: description})
}

type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
	Scope        string `json:"scope"`
}

func (h *OAuthHandler) Token(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	if !allowPublicCORS(w, r, http.MethodPost) {
		return
	}
	form, ok := readOAuthForm(w, r)
	if !ok {
		writeOAuthError(w, http.StatusBadRequest, "invalid_request", "the body must be a single-valued application/x-www-form-urlencoded form")
		return
	}
	var (
		pair oauth.TokenPair
		err  error
	)
	switch form["grant_type"] {
	case grantAuthorizationCode:
		pair, err = h.service.ExchangeCode(r.Context(), oauth.CodeExchange{
			Code:         form["code"],
			ClientID:     form["client_id"],
			RedirectURI:  form["redirect_uri"],
			CodeVerifier: form["code_verifier"],
			Resource:     form["resource"],
		})
	case grantRefreshToken:
		pair, err = h.service.Refresh(r.Context(), oauth.RefreshExchange{
			RefreshToken: form["refresh_token"],
			ClientID:     form["client_id"],
			Resource:     form["resource"],
		})
	case "":
		err = oauth.ErrInvalidRequest
	default:
		err = oauth.ErrUnsupportedGrantType
	}
	switch {
	case errors.Is(err, oauth.ErrInvalidRequest):
		writeOAuthError(w, http.StatusBadRequest, "invalid_request", "a required parameter is missing")
	case errors.Is(err, oauth.ErrUnsupportedGrantType):
		writeOAuthError(w, http.StatusBadRequest, "unsupported_grant_type", "")
	case errors.Is(err, oauth.ErrInvalidGrant):
		writeOAuthError(w, http.StatusBadRequest, "invalid_grant", "")
	case err != nil:
		h.reportError(fmt.Errorf("oauth token: %w", err))
		writeOAuthError(w, http.StatusInternalServerError, "server_error", "")
	default:
		writeJSON(w, http.StatusOK, tokenResponse{
			AccessToken:  pair.AccessToken,
			TokenType:    "Bearer",
			ExpiresIn:    int64(pair.ExpiresIn / time.Second),
			RefreshToken: pair.RefreshToken,
			Scope:        pair.Scope,
		})
	}
}

func readOAuthForm(w http.ResponseWriter, r *http.Request) (map[string]string, bool) {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/x-www-form-urlencoded" {
		return nil, false
	}
	r.Body = http.MaxBytesReader(w, r.Body, oauthBodyLimit)
	if err := r.ParseForm(); err != nil {
		return nil, false
	}
	form := make(map[string]string, len(r.PostForm))
	for key, values := range r.PostForm {
		if len(values) != 1 {
			return nil, false
		}
		form[key] = values[0]
	}
	return form, true
}

type registrationRequest struct {
	RedirectURIs []string `json:"redirect_uris"`
	ClientName   string   `json:"client_name"`
}

type registrationResponse struct {
	ClientID                string   `json:"client_id"`
	ClientIDIssuedAt        int64    `json:"client_id_issued_at"`
	ClientName              string   `json:"client_name"`
	RedirectURIs            []string `json:"redirect_uris"`
	TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method"`
	GrantTypes              []string `json:"grant_types"`
	ResponseTypes           []string `json:"response_types"`
	Scope                   string   `json:"scope"`
}

func (h *OAuthHandler) Register(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !allowPublicCORS(w, r, http.MethodPost) {
		return
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeOAuthError(w, http.StatusBadRequest, "invalid_client_metadata", "the body must be JSON")
		return
	}
	var input registrationRequest
	if err := decodeJSONBody(w, r, oauthBodyLimit, &input, false); err != nil {
		writeOAuthError(w, http.StatusBadRequest, "invalid_client_metadata", "the body must be a JSON object")
		return
	}
	client, err := h.service.Register(r.Context(), oauth.Registration{RedirectURIs: input.RedirectURIs, ClientName: input.ClientName})
	switch {
	case errors.Is(err, oauth.ErrInvalidRedirectURI):
		writeOAuthError(w, http.StatusBadRequest, "invalid_redirect_uri", "redirect URIs must be https, or http on a loopback address")
	case err != nil:
		h.reportError(fmt.Errorf("oauth register: %w", err))
		writeOAuthError(w, http.StatusInternalServerError, "server_error", "")
	default:
		writeJSON(w, http.StatusCreated, registrationResponse{
			ClientID:                client.ClientID,
			ClientIDIssuedAt:        client.CreatedAt.Unix(),
			ClientName:              client.Name,
			RedirectURIs:            client.RedirectURIs,
			TokenEndpointAuthMethod: "none",
			GrantTypes:              []string{grantAuthorizationCode, grantRefreshToken},
			ResponseTypes:           []string{"code"},
			Scope:                   strings.Join(oauth.SupportedScopes(), " "),
		})
	}
}

type startRequestBody struct {
	Query string `json:"query"`
}

type startRequestResponse struct {
	RequestID string `json:"rid"`
}

func (h *OAuthHandler) StartRequest(w http.ResponseWriter, r *http.Request) {
	setAuthCacheControl(w)
	if !SameOrigin(r) {
		writeError(w, http.StatusForbidden, "origin not allowed")
		return
	}
	if !declaredJSONBody(r) {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	var input startRequestBody
	if err := decodeSingleJSON(w, r, oauthBodyLimit, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid authorization request")
		return
	}
	requestID, err := h.service.StartRequest(r.Context(), input.Query)
	if errors.Is(err, oauth.ErrInvalidRequest) {
		writeError(w, http.StatusBadRequest, "invalid authorization request")
		return
	}
	if err != nil {
		h.reportError(fmt.Errorf("oauth start request: %w", err))
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusCreated, startRequestResponse{RequestID: requestID})
}

type consentResponse struct {
	ClientName          string  `json:"client_name"`
	ClientHost          *string `json:"client_host"`
	Verified            bool    `json:"verified"`
	RedirectHost        string  `json:"redirect_host"`
	RedirectHostDiffers bool    `json:"redirect_host_differs"`
	LoopbackRedirect    bool    `json:"loopback_redirect"`
	RequestedWrite      bool    `json:"requested_write"`
}

type refusalResponse struct {
	Message string `json:"message"`
}

type authorizationStateResponse struct {
	Consent  *consentResponse `json:"consent,omitempty"`
	Refusal  *refusalResponse `json:"refusal,omitempty"`
	Redirect string           `json:"redirect,omitempty"`
}

func (h *OAuthHandler) DescribeRequest(w http.ResponseWriter, r *http.Request) {
	setAuthCacheControl(w)
	user, ok := UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	consent, refusal, err := h.service.Describe(r.Context(), user.ID, r.PathValue("rid"))
	if !h.writeRequestFailure(w, "describe", err) {
		return
	}
	if refusal != nil {
		writeJSON(w, http.StatusOK, refusalState(refusal))
		return
	}
	var clientHost *string
	if consent.ClientHost != "" {
		clientHost = &consent.ClientHost
	}
	writeJSON(w, http.StatusOK, authorizationStateResponse{Consent: &consentResponse{
		ClientName:          consent.ClientName,
		ClientHost:          clientHost,
		Verified:            consent.Verified,
		RedirectHost:        consent.RedirectHost,
		RedirectHostDiffers: consent.RedirectHostDiffers,
		LoopbackRedirect:    consent.LoopbackRedirect,
		RequestedWrite:      consent.RequestedWrite,
	}})
}

func refusalState(refusal *oauth.Refusal) authorizationStateResponse {
	if refusal.RedirectURL != "" {
		return authorizationStateResponse{Redirect: refusal.RedirectURL}
	}
	return authorizationStateResponse{Refusal: &refusalResponse{Message: refusal.Message}}
}

func (h *OAuthHandler) writeRequestFailure(w http.ResponseWriter, operation string, err error) bool {
	switch {
	case errors.Is(err, oauth.ErrRequestNotFound):
		writeError(w, http.StatusNotFound, "authorization request not found or expired")
	case err != nil:
		h.reportError(fmt.Errorf("oauth %s request: %w", operation, err))
		writeError(w, http.StatusInternalServerError, "internal server error")
	default:
		return true
	}
	return false
}

type decisionRequest struct {
	Approve *bool             `json:"approve"`
	Access  oauth.AccessLevel `json:"access"`
}

func (h *OAuthHandler) Decide(w http.ResponseWriter, r *http.Request) {
	setAuthCacheControl(w)
	user, ok := UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	if !declaredJSONBody(r) {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	var input decisionRequest
	if err := decodeSingleJSON(w, r, oauthBodyLimit, &input); err != nil || input.Approve == nil {
		writeError(w, http.StatusBadRequest, "invalid decision")
		return
	}
	if *input.Approve && input.Access == oauth.AccessAdmin && !user.IsOwner() {
		writeError(w, http.StatusForbidden, "owner role required")
		return
	}
	redirect, refusal, err := h.service.Decide(r.Context(), user.ID, r.PathValue("rid"), oauth.Decision{Approve: *input.Approve, Access: input.Access})
	if errors.Is(err, oauth.ErrInvalidAccess) {
		writeError(w, http.StatusBadRequest, "invalid access level")
		return
	}
	if !h.writeRequestFailure(w, "decide", err) {
		return
	}
	if refusal != nil {
		writeJSON(w, http.StatusOK, refusalState(refusal))
		return
	}
	writeJSON(w, http.StatusOK, authorizationStateResponse{Redirect: redirect})
}

type connectedAppResponse struct {
	ID         int64   `json:"id"`
	ClientName string  `json:"client_name"`
	ClientHost *string `json:"client_host"`
	Verified   bool    `json:"verified"`
	Scope      string  `json:"scope"`
	CreatedAt  string  `json:"created_at"`
	LastUsedAt *string `json:"last_used_at"`
}

type connectedAppsResponse struct {
	Grants []connectedAppResponse `json:"grants"`
}

func (h *OAuthHandler) ListGrants(w http.ResponseWriter, r *http.Request) {
	setAuthCacheControl(w)
	user, ok := UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	apps, err := h.service.ListConnectedApps(r.Context(), user.ID)
	if err != nil {
		h.reportError(fmt.Errorf("list connected apps: %w", err))
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	items := make([]connectedAppResponse, 0, len(apps))
	for _, app := range apps {
		var clientHost *string
		if host := oauth.ClientHost(app.Client); host != "" {
			clientHost = &host
		}
		items = append(items, connectedAppResponse{
			ID:         app.GrantID,
			ClientName: app.Client.Name,
			ClientHost: clientHost,
			Verified:   app.Client.Kind == oauth.ClientKindMetadataDocument,
			Scope:      app.Scope,
			CreatedAt:  app.CreatedAt.UTC().Format(time.RFC3339),
			LastUsedAt: formatOptionalTime(utcTime(app.LastUsedAt)),
		})
	}
	writeJSON(w, http.StatusOK, connectedAppsResponse{Grants: items})
}

func utcTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	converted := value.UTC()
	return &converted
}

func (h *OAuthHandler) RevokeGrant(w http.ResponseWriter, r *http.Request) {
	grantID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || grantID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid connected app id")
		return
	}
	user, ok := UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	err = h.service.RevokeConnectedApp(r.Context(), user.ID, grantID)
	switch {
	case errors.Is(err, oauth.ErrNotFound):
		writeError(w, http.StatusNotFound, "connected app not found")
	case err != nil:
		h.reportError(fmt.Errorf("revoke connected app: %w", err))
		writeError(w, http.StatusInternalServerError, "internal server error")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func OAuthNotEnabled(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusNotFound, "mcp oauth is not enabled on this server")
}
