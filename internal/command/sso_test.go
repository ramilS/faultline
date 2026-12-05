package command

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/ramilS/faultline/internal/auth"
	"github.com/ramilS/faultline/internal/platform/config"
)

func TestEnvironmentProviderSettingsKeepThePresetsAllowlists(t *testing.T) {
	googleMember := auth.IdentityClaims{Subject: "s", Email: "p@example.com", EmailVerified: true, Domain: "example.com"}
	zitadelMember := auth.IdentityClaims{Subject: "s", Email: "p@other.example", EmailVerified: true, Domain: "other.example", Groups: []string{"312"}}
	genericMember := auth.IdentityClaims{Subject: "s", Email: "p@corp.example", EmailVerified: true, Domain: "corp.example", Groups: []string{"eng"}}
	cases := map[string]struct {
		sso      config.SSOConfig
		slug     string
		member   auth.IdentityClaims
		outsider auth.IdentityClaims
	}{
		"google": {
			config.SSOConfig{Provider: config.SSOProviderGoogle, Issuer: "https://accounts.google.com", AllowedDomains: []string{"example.com"}, LinkByEmail: true},
			auth.ProviderGoogle, googleMember, zitadelMember,
		},
		"zitadel": {
			config.SSOConfig{Provider: config.SSOProviderZitadel, Issuer: "https://auth.example", AllowedOrganizations: []string{"312"}, LinkByEmail: true},
			auth.ProviderZitadel, zitadelMember, googleMember,
		},
		"generic": {
			config.SSOConfig{Provider: config.SSOProviderGeneric, Slug: "corp", Issuer: "https://idp.corp.example", AllowedGroups: []string{"eng"}, LinkByEmail: true},
			"corp", genericMember, zitadelMember,
		},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			settings := environmentProviderSettings(testCase.sso)
			if settings.Slug != testCase.slug || settings.Issuer != testCase.sso.Issuer || !settings.LinkByEmail {
				t.Fatalf("settings = %+v, want slug %q, the configured issuer and link by email", settings, testCase.slug)
			}
			if err := settings.Permit(testCase.member); err != nil {
				t.Fatalf("Permit(member) error = %v", err)
			}
			if err := settings.Permit(testCase.outsider); !errors.Is(err, auth.ErrIdentityRejected) {
				t.Fatalf("Permit(outsider) error = %v, want ErrIdentityRejected", err)
			}
		})
	}
}

func TestEnvironmentProviderSettingsHonourTheLinkSwitchAndName(t *testing.T) {
	settings := environmentProviderSettings(config.SSOConfig{
		Provider: config.SSOProviderGoogle, Issuer: "https://accounts.google.com", AllowedDomains: []string{"example.com"},
		DisplayName: "Company account",
	})
	if settings.LinkByEmail || settings.DisplayName != "Company account" {
		t.Fatalf("settings = %+v, want link by email off and the configured name", settings)
	}
}

type storedProviders []auth.StoredProvider

func (s storedProviders) List(context.Context) ([]auth.StoredProvider, error) { return s, nil }

func (s storedProviders) Find(_ context.Context, slug string) (auth.StoredProvider, error) {
	for _, provider := range s {
		if provider.Settings.Slug == slug {
			return provider, nil
		}
	}
	return auth.StoredProvider{}, auth.ErrNotFound
}

func (s storedProviders) Create(context.Context, auth.ProviderSettings) (auth.StoredProvider, error) {
	return auth.StoredProvider{}, auth.ErrConflict
}

func (s storedProviders) Update(context.Context, auth.ProviderSettings) (auth.StoredProvider, error) {
	return auth.StoredProvider{}, auth.ErrNotFound
}

func (s storedProviders) Delete(context.Context, string) error { return auth.ErrNotFound }

func TestMembersAreRequiredToUseSSOOnlyWhenAProviderExists(t *testing.T) {
	corp := storedProviders{{Settings: auth.ProviderSettings{Slug: "corp", DisplayName: "Corp"}}}
	cases := map[string]struct {
		onlyMembers bool
		repository  auth.OIDCProviderRepository
		want        bool
	}{
		"switch on, stored provider": {true, corp, true},
		"switch on, no provider":     {true, storedProviders{}, false},
		"switch off":                 {false, corp, false},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			sso := config.SSOConfig{OnlyMembers: testCase.onlyMembers, CallbackURL: "https://faultline.example/api/v1/auth/sso/callback"}
			directory, err := newSSODirectory(t.Context(), sso, testCase.repository, nil)
			if err != nil {
				t.Fatalf("newSSODirectory() error = %v", err)
			}
			got, err := ssoRequiredForMembers(t.Context(), sso, directory)
			if err != nil || got != testCase.want {
				t.Fatalf("ssoRequiredForMembers() = %v, %v; want %v", got, err, testCase.want)
			}
		})
	}
}

func TestStartupRefusesAnEnvironmentProviderThatShadowsAStoredOne(t *testing.T) {
	sso := config.SSOConfig{
		Provider: config.SSOProviderGeneric, Slug: "corp", Issuer: "https://idp.corp.example", ClientID: "c", ClientSecret: "s",
		RedirectURL: "https://faultline.example/api/v1/auth/sso/callback", AllowedGroups: []string{"eng"},
	}
	corp := storedProviders{{Settings: auth.ProviderSettings{Slug: "corp", DisplayName: "Corp"}}}

	_, err := newSSODirectory(t.Context(), sso, corp, nil)
	if err == nil || !strings.Contains(err.Error(), "configured both in the environment and through the API") {
		t.Fatalf("newSSODirectory() error = %v, want the slug collision refused before any discovery", err)
	}
}
