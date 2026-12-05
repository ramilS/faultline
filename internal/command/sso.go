package command

import (
	"context"
	"errors"
	"fmt"

	"github.com/ramilS/faultline/internal/auth"
	"github.com/ramilS/faultline/internal/platform/config"
)

// A stored provider with the environment provider's slug stops startup: identities are
// keyed by slug, so the environment's issuer would sign in as the accounts
// linked through the stored one.
func newSSODirectory(ctx context.Context, sso config.SSOConfig, repository auth.OIDCProviderRepository, audit func(string)) (*auth.ProviderDirectory, error) {
	var environment []*auth.OIDCProvider
	if sso.Enabled() {
		settings := environmentProviderSettings(sso)
		if repository != nil {
			_, err := repository.Find(ctx, settings.Slug)
			if err == nil {
				return nil, fmt.Errorf("provider %q is configured both in the environment and through the API; delete one or give the environment's provider another FAULTLINE_OIDC_SLUG", settings.Slug)
			}
			if !errors.Is(err, auth.ErrNotFound) {
				return nil, fmt.Errorf("check provider %q: %w", settings.Slug, err)
			}
		}
		provider, err := auth.NewOIDCProvider(ctx, settings, sso.RedirectURL)
		if err != nil {
			return nil, err
		}
		environment = append(environment, provider)
	}
	return auth.NewProviderDirectory(environment, repository, sso.CallbackURL, auth.DirectoryOptions{Audit: audit}), nil
}

func environmentProviderSettings(sso config.SSOConfig) auth.ProviderSettings {
	var settings auth.ProviderSettings
	switch sso.Provider {
	case config.SSOProviderZitadel:
		settings = auth.ZitadelSettings(sso.Issuer, sso.ClientID, sso.ClientSecret, sso.AllowedOrganizations)
	case config.SSOProviderGeneric:
		settings = auth.ProviderSettings{
			Slug:         sso.Slug,
			Issuer:       sso.Issuer,
			ClientID:     sso.ClientID,
			ClientSecret: sso.ClientSecret,
			Scopes:       sso.Scopes,
			UseUserInfo:  sso.UseUserInfo,
			Claims: auth.ClaimMapping{
				Email:         sso.EmailClaim,
				EmailVerified: sso.EmailVerifiedClaim,
				Name:          sso.NameClaim,
				Domain:        sso.DomainClaim,
				Groups:        sso.GroupsClaim,
			},
			AllowedDomains: sso.AllowedDomains,
			AllowedGroups:  sso.AllowedGroups,
		}
	default:
		settings = auth.GoogleSettings(sso.ClientID, sso.ClientSecret, sso.AllowedDomains)
		settings.Issuer = sso.Issuer
	}
	if sso.DisplayName != "" {
		settings.DisplayName = sso.DisplayName
	}
	settings.LinkByEmail = sso.LinkByEmail
	return settings
}

// ssoRequiredForMembers turns FAULTLINE_SSO_ONLY_MEMBERS on only when a
// provider exists at startup, so the switch never locks members out of a
// deployment that has no way for them to sign in.
func ssoRequiredForMembers(ctx context.Context, sso config.SSOConfig, directory *auth.ProviderDirectory) (bool, error) {
	if !sso.OnlyMembers {
		return false, nil
	}
	providers, err := directory.Providers(ctx)
	if err != nil {
		return false, fmt.Errorf("list identity providers: %w", err)
	}
	return len(providers) > 0, nil
}
