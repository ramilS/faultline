// Package netguard dials only addresses an outside caller could reach, for
// requests to URLs that a user, not the operator, supplied.
package netguard

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode"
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

// Policy is the operator's widening of what a guarded client may reach.
// The zero Policy allows public addresses only.
type Policy struct {
	// AllowPrivate opens every private range (10/8, 172.16/12, 192.168/16,
	// fc00::/7, 100.64/10).
	AllowPrivate bool
	// Networks opens the private addresses they contain, and loopback or
	// link-local addresses when the prefix lies wholly inside the loopback
	// or link-local range: a broad prefix such as 0.0.0.0/0 never opens the
	// host itself.
	Networks []netip.Prefix
}

var (
	// carrierGradeNAT (RFC 6598) is not covered by netip's IsPrivate, but
	// some clouds put internal services there.
	carrierGradeNAT = netip.MustParsePrefix("100.64.0.0/10")
	// hostRanges hold addresses that reach the host itself or its link,
	// which only a prefix inside them can open.
	hostRanges = []netip.Prefix{
		netip.MustParsePrefix("127.0.0.0/8"),
		netip.MustParsePrefix("::1/128"),
		netip.MustParsePrefix("169.254.0.0/16"),
		netip.MustParsePrefix("fe80::/10"),
	}
	// cloudMetadata are the instance metadata services of AWS, GCP, Azure
	// (169.254.169.254), AWS over IPv6 and Alibaba Cloud. They hand out the
	// instance's cloud credentials and no notification receiver lives there,
	// so no policy opens them.
	cloudMetadata = []netip.Addr{
		netip.MustParseAddr("169.254.169.254"),
		netip.MustParseAddr("fd00:ec2::254"),
		netip.MustParseAddr("100.100.100.200"),
	}
)

// Allows decides whether a guarded client may connect to address. Cloud
// metadata, unspecified and multicast addresses are never allowed; loopback
// and link-local only through a prefix inside their range; private ranges
// when AllowPrivate is set or a listed prefix contains the address.
func (p Policy) Allows(address netip.Addr) bool {
	address = address.Unmap()
	if slices.Contains(cloudMetadata, address) || address.IsLinkLocalMulticast() ||
		address.IsInterfaceLocalMulticast() || address.IsMulticast() || address.IsUnspecified() {
		return false
	}
	if address.IsLoopback() || address.IsLinkLocalUnicast() {
		return slices.ContainsFunc(p.Networks, func(network netip.Prefix) bool {
			return network.Contains(address) && insideHostRange(network)
		})
	}
	if address.IsPrivate() || carrierGradeNAT.Contains(address) {
		return p.AllowPrivate || slices.ContainsFunc(p.Networks, func(network netip.Prefix) bool { return network.Contains(address) })
	}
	return true
}

// Listable reports whether some Policy can allow address, so a refusal can
// say whether listing its network would help.
func Listable(address netip.Addr) bool {
	address = address.Unmap()
	return Policy{Networks: []netip.Prefix{netip.PrefixFrom(address, address.BitLen())}}.Allows(address)
}

func insideHostRange(network netip.Prefix) bool {
	return slices.ContainsFunc(hostRanges, func(host netip.Prefix) bool {
		return host.Bits() <= network.Bits() && host.Contains(network.Addr())
	})
}

// ParseNetworks reads a comma- or space-separated list of CIDR prefixes; a
// bare address stands for itself alone. A prefix with host bits set
// (10.0.0.5/8) is refused rather than widened silently, and an IPv4-mapped
// IPv6 prefix must be written in its IPv4 form.
func ParseNetworks(raw string) ([]netip.Prefix, error) {
	fields := strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || unicode.IsSpace(r) })
	networks := make([]netip.Prefix, 0, len(fields))
	for _, field := range fields {
		network, err := parseNetwork(field)
		if err != nil {
			return nil, err
		}
		networks = append(networks, network)
	}
	return networks, nil
}

func parseNetwork(field string) (netip.Prefix, error) {
	var network netip.Prefix
	if strings.Contains(field, "/") {
		parsed, err := netip.ParsePrefix(field)
		if err != nil {
			return netip.Prefix{}, fmt.Errorf("%q is not a CIDR prefix such as 10.0.0.0/8", field)
		}
		network = parsed
	} else {
		address, err := netip.ParseAddr(field)
		if err != nil || address.Zone() != "" {
			return netip.Prefix{}, fmt.Errorf("%q is not an IP address or CIDR prefix", field)
		}
		network = netip.PrefixFrom(address, address.BitLen())
	}
	if network.Addr().Is4In6() {
		return netip.Prefix{}, fmt.Errorf("%q: write an IPv4-mapped prefix in its IPv4 form", field)
	}
	if network.Masked() != network {
		return netip.Prefix{}, fmt.Errorf("%q has host bits set; did you mean %s?", field, network.Masked())
	}
	return network, nil
}

// Transport checks the address at connect time, after DNS resolution:
// checking the hostname when the URL is saved would let a name that later
// re-resolves to an internal address (DNS rebinding) through. It sets no
// Proxy, so it ignores HTTPS_PROXY; given a proxy, the guard checks the
// proxy's address, which is the only one this server dials.
func Transport(policy Policy) *http.Transport {
	dialer := &net.Dialer{
		Timeout: dialTimeout,
		Control: func(_, hostPort string, _ syscall.RawConn) error {
			addrPort, err := netip.ParseAddrPort(hostPort)
			if err != nil {
				return &RefusedDestinationError{address: hostPort}
			}
			if !policy.Allows(addrPort.Addr()) {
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
