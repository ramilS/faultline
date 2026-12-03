package command

import (
	"errors"
	"testing"

	"github.com/ramilS/faultline/internal/auth"
	"github.com/ramilS/faultline/internal/platform/config"
)

func TestSSOPolicyChecksTheConfiguredProvidersAllowlist(t *testing.T) {
	googleMember := auth.IdentityClaims{Subject: "s", Email: "p@example.com", EmailVerified: true, HostedDomain: "example.com"}
	zitadelMember := auth.IdentityClaims{Subject: "s", Email: "p@example.com", EmailVerified: true, Organization: "312"}
	cases := map[string]struct {
		sso     config.SSOConfig
		member  auth.IdentityClaims
		outside auth.IdentityClaims
	}{
		"google":  {config.SSOConfig{Provider: config.SSOProviderGoogle, AllowedDomains: []string{"example.com"}}, googleMember, zitadelMember},
		"zitadel": {config.SSOConfig{Provider: config.SSOProviderZitadel, AllowedOrganizations: []string{"312"}}, zitadelMember, googleMember},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			policy := ssoPolicy(testCase.sso)
			if err := policy.Permit(testCase.member); err != nil {
				t.Fatalf("Permit(member) error = %v", err)
			}
			if err := policy.Permit(testCase.outside); !errors.Is(err, auth.ErrIdentityRejected) {
				t.Fatalf("Permit(outside) error = %v, want ErrIdentityRejected", err)
			}
		})
	}
}
