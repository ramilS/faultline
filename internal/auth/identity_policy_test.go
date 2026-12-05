package auth_test

import (
	"errors"
	"testing"

	"github.com/ramilS/faultline/internal/auth"
)

func TestProviderPermitByDomain(t *testing.T) {
	allowed := auth.ProviderSettings{AllowedDomains: []string{"example.com", "second.example", "  Mixed-Case.example  "}}
	valid := auth.IdentityClaims{Subject: "sub-1", Email: "person@example.com", EmailVerified: true, Domain: "example.com", Name: "Person"}
	mutate := func(change func(*auth.IdentityClaims)) auth.IdentityClaims {
		claims := valid
		change(&claims)
		return claims
	}

	cases := []struct {
		name     string
		settings auth.ProviderSettings
		claims   auth.IdentityClaims
		allowed  bool
	}{
		{"exact match", allowed, valid, true},
		{"second domain", allowed, mutate(func(c *auth.IdentityClaims) { c.Domain = "second.example" }), true},
		{"uppercase domain", allowed, mutate(func(c *auth.IdentityClaims) { c.Domain = "Example.COM" }), true},
		{"mixed-case whitespace allowlist entry", allowed, mutate(func(c *auth.IdentityClaims) { c.Domain = "mixed-case.example" }), true},
		{"missing domain", allowed, mutate(func(c *auth.IdentityClaims) { c.Domain = "" }), false},
		{"missing domain with an empty entry", auth.ProviderSettings{AllowedDomains: []string{""}}, mutate(func(c *auth.IdentityClaims) { c.Domain = "" }), false},
		{"foreign domain", allowed, mutate(func(c *auth.IdentityClaims) { c.Domain = "other.example" }), false},
		{"suffix lookalike", allowed, mutate(func(c *auth.IdentityClaims) { c.Domain = "evil-example.com" }), false},
		{"subdomain", allowed, mutate(func(c *auth.IdentityClaims) { c.Domain = "sub.example.com" }), false},
		{"unverified email", allowed, mutate(func(c *auth.IdentityClaims) { c.EmailVerified = false }), false},
		{"missing subject", allowed, mutate(func(c *auth.IdentityClaims) { c.Subject = "" }), false},
		{"missing email", allowed, mutate(func(c *auth.IdentityClaims) { c.Email = "" }), false},
		{"no allowlist permits nobody", auth.ProviderSettings{}, valid, false},
	}
	assertPermits(t, cases)
}

func TestProviderPermitByGroup(t *testing.T) {
	allowed := auth.ProviderSettings{AllowedGroups: []string{"312", " 845 "}}
	member := auth.IdentityClaims{Subject: "sub-1", Email: "p@example.com", EmailVerified: true, Groups: []string{"other", "312"}}
	mutate := func(change func(*auth.IdentityClaims)) auth.IdentityClaims {
		claims := member
		change(&claims)
		return claims
	}
	both := auth.ProviderSettings{AllowedDomains: []string{"example.com"}, AllowedGroups: []string{"312"}}

	cases := []struct {
		name     string
		settings auth.ProviderSettings
		claims   auth.IdentityClaims
		allowed  bool
	}{
		{"member of one allowed group", allowed, member, true},
		{"whitespace allowlist entry", allowed, mutate(func(c *auth.IdentityClaims) { c.Groups = []string{"845"} }), true},
		{"foreign group", allowed, mutate(func(c *auth.IdentityClaims) { c.Groups = []string{"999"} }), false},
		{"prefix lookalike", allowed, mutate(func(c *auth.IdentityClaims) { c.Groups = []string{"3120"} }), false},
		{"no groups", allowed, mutate(func(c *auth.IdentityClaims) { c.Groups = nil }), false},
		{"empty group against an empty entry", auth.ProviderSettings{AllowedGroups: []string{""}}, mutate(func(c *auth.IdentityClaims) { c.Groups = []string{""} }), false},
		{"domain and group both required: both match", both, mutate(func(c *auth.IdentityClaims) { c.Domain = "example.com" }), true},
		{"domain and group both required: domain missing", both, member, false},
		{"unverified email", allowed, mutate(func(c *auth.IdentityClaims) { c.EmailVerified = false }), false},
	}
	assertPermits(t, cases)
}

func assertPermits(t *testing.T, cases []struct {
	name     string
	settings auth.ProviderSettings
	claims   auth.IdentityClaims
	allowed  bool
},
) {
	t.Helper()
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			err := testCase.settings.Permit(testCase.claims)
			if testCase.allowed && err != nil {
				t.Fatalf("Permit() error = %v, want nil", err)
			}
			if !testCase.allowed && !errors.Is(err, auth.ErrIdentityRejected) {
				t.Fatalf("Permit() error = %v, want ErrIdentityRejected", err)
			}
		})
	}
}
