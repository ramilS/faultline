package outbound

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"strings"

	"github.com/ramilS/faultline/internal/platform/netguard"
)

const MaxURLLength = 2048

// ValidateURL refuses, up front, a URL whose host is plainly an address the
// sender's dial guard would refuse. It is early feedback only: a hostname is
// checked against what it resolves to at send time, not here.
func ValidateURL(field, raw string, network netguard.Policy) (*url.URL, error) {
	if len(raw) > MaxURLLength {
		return nil, fmt.Errorf("%s must be at most %d characters", field, MaxURLLength)
	}
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
		return nil, errors.New(field + " must be an absolute http or https URL")
	}
	if err := RefuseInsideHost(field, parsed.Hostname(), network); err != nil {
		return nil, err
	}
	return parsed, nil
}

// RefuseInsideHost refuses, up front, a host that is plainly an address the
// sender's dial guard would refuse. It is early feedback only: a hostname is
// checked against what it resolves to at send time, not here.
func RefuseInsideHost(field, host string, network netguard.Policy) error {
	host = strings.ToLower(host)
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		if network.Allows(netip.IPv6Loopback()) || network.Allows(netip.AddrFrom4([4]byte{127, 0, 0, 1})) {
			return nil
		}
		return errors.New(field + " must not point at this server (localhost) unless FAULTLINE_NOTIFY_ALLOWED_NETWORKS lists its loopback address")
	}
	address, parseErr := netip.ParseAddr(host)
	isLiteralAddress := parseErr == nil
	if !isLiteralAddress || network.Allows(address) {
		return nil
	}
	if (netguard.Policy{AllowPrivate: true}).Allows(address) {
		return errors.New(field + " points at a private network address; set FAULTLINE_NOTIFY_ALLOW_PRIVATE=true or list its network in FAULTLINE_NOTIFY_ALLOWED_NETWORKS on the server to allow it")
	}
	if netguard.Listable(address) {
		return errors.New(field + " must not point at a loopback or link-local address unless FAULTLINE_NOTIFY_ALLOWED_NETWORKS on the server lists it")
	}
	return errors.New(field + " must not point at a cloud metadata, multicast or unspecified address")
}
