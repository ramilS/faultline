package auth

import (
	"errors"
	"fmt"
)

// ErrIdentityRejected reports an identity the sign-in policy refuses. It is
// deliberately one error for every reason: the sign-in page must not tell a
// caller which check failed.
var ErrIdentityRejected = errors.New("identity rejected")

// IdentityClaims is the subset of an OIDC identity faultline acts on, read
// through a provider's ClaimMapping.
type IdentityClaims struct {
	Subject       string
	Email         string
	EmailVerified bool
	Name          string
	Domain        string
	Groups        []string
}

func requireVerifiedEmail(claims IdentityClaims) error {
	if claims.Subject == "" {
		return fmt.Errorf("%w: no subject", ErrIdentityRejected)
	}
	if claims.Email == "" {
		return fmt.Errorf("%w: no email", ErrIdentityRejected)
	}
	if !claims.EmailVerified {
		return fmt.Errorf("%w: email not verified", ErrIdentityRejected)
	}
	return nil
}
