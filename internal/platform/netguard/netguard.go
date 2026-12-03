// Package netguard dials only addresses an outside caller could reach, for
// requests to URLs that a user, not the operator, supplied.
package netguard

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"
)

// ErrDestinationNotAllowed reports a URL that resolves to an address Faultline
// refuses to call: a request from the server reaches what no outside caller
// can (the host itself, the cloud metadata service, the private network), so a
// user-supplied URL must not be a way in.
var ErrDestinationNotAllowed = errors.New("destination address is not allowed")

const dialTimeout = 5 * time.Second

// RefusedDestinationError names the address the dial guard refused. Callers
// show it, so it must carry the address, never the URL.
type RefusedDestinationError struct {
	address string
}

func (e *RefusedDestinationError) Error() string {
	return ErrDestinationNotAllowed.Error() + ": " + e.address
}

func (e *RefusedDestinationError) Unwrap() error { return ErrDestinationNotAllowed }

// carrierGradeNAT (RFC 6598) is not covered by netip's IsPrivate, but some
// clouds put internal services there — Alibaba Cloud's metadata endpoint is
// 100.100.100.200.
var carrierGradeNAT = netip.MustParsePrefix("100.64.0.0/10")

// AllowedAddress decides whether a guarded client may connect to address.
// Loopback, link-local (which holds the 169.254.169.254 metadata service),
// unspecified and multicast addresses are never allowed; private ranges only
// when allowPrivate is set.
func AllowedAddress(address netip.Addr, allowPrivate bool) bool {
	address = address.Unmap()
	if address.IsLoopback() || address.IsLinkLocalUnicast() || address.IsLinkLocalMulticast() ||
		address.IsInterfaceLocalMulticast() || address.IsMulticast() || address.IsUnspecified() {
		return false
	}
	if address.IsPrivate() || carrierGradeNAT.Contains(address) {
		return allowPrivate
	}
	return true
}

// Transport checks the address at connect time, after DNS resolution:
// checking the hostname when the URL is saved would let a name that later
// re-resolves to an internal address (DNS rebinding) through. It sets no
// Proxy, so it ignores HTTPS_PROXY; given a proxy, the guard checks the
// proxy's address, which is the only one this server dials.
func Transport(allowPrivate bool) *http.Transport {
	dialer := &net.Dialer{
		Timeout: dialTimeout,
		Control: func(_, hostPort string, _ syscall.RawConn) error {
			addrPort, err := netip.ParseAddrPort(hostPort)
			if err != nil {
				return &RefusedDestinationError{address: hostPort}
			}
			if !AllowedAddress(addrPort.Addr(), allowPrivate) {
				return &RefusedDestinationError{address: addrPort.Addr().String()}
			}
			return nil
		},
	}
	return &http.Transport{
		DialContext:         dialer.DialContext,
		ForceAttemptHTTP2:   true,
		TLSHandshakeTimeout: dialTimeout,
		MaxIdleConns:        10,
		IdleConnTimeout:     90 * time.Second,
	}
}

// NewClient times out after timeout and does not follow redirects: an
// endpoint that moved should be reconfigured, not followed to wherever it now
// points — that could be an internal address the dial guard would then have
// to catch.
func NewClient(transport http.RoundTripper, timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}
