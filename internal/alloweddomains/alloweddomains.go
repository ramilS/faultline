// Package alloweddomains holds a project's allowed browser origins: the
// grammar an owner writes them in and the match ingest applies to a request's
// Origin or Referer.
package alloweddomains

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

const (
	MaxDomains      = 100
	maxHostLength   = 253
	maxLabelLength  = 63
	wildcardPrefix  = "*."
	schemeSeparator = "://"
	nullOrigin      = "null"
)

var ErrInvalid = errors.New("invalid allowed domain")

// List is a normalized allowed-domain list. An empty list allows every origin.
type List []string

// Normalize lowercases and validates domains, accepting a pasted URL for its
// host, and drops duplicates in order. Each entry is a host name or IPv4
// address, or "*." followed by one for every subdomain of it.
func Normalize(domains []string) (List, error) {
	if len(domains) > MaxDomains {
		return nil, fmt.Errorf("%w: at most %d domains", ErrInvalid, MaxDomains)
	}
	normalized := make(List, 0, len(domains))
	seen := make(map[string]struct{}, len(domains))
	for _, raw := range domains {
		domain, err := normalizeDomain(raw)
		if err != nil {
			return nil, err
		}
		if _, duplicate := seen[domain]; duplicate {
			continue
		}
		seen[domain] = struct{}{}
		normalized = append(normalized, domain)
	}
	return normalized, nil
}

func normalizeDomain(raw string) (string, error) {
	domain := strings.ToLower(strings.TrimSpace(raw))
	if strings.Contains(domain, schemeSeparator) {
		parsed, err := url.Parse(domain)
		if err != nil || parsed.Hostname() == "" {
			return "", fmt.Errorf("%w: %q is not a host name", ErrInvalid, raw)
		}
		domain = parsed.Hostname()
	}
	host := strings.TrimPrefix(domain, wildcardPrefix)
	if !validHost(host) {
		return "", fmt.Errorf("%w: %q is not a host name or *.host", ErrInvalid, raw)
	}
	return domain, nil
}

func validHost(host string) bool {
	if host == "" || len(host) > maxHostLength {
		return false
	}
	for label := range strings.SplitSeq(host, ".") {
		if !validLabel(label) {
			return false
		}
	}
	return true
}

func validLabel(label string) bool {
	if label == "" || len(label) > maxLabelLength || label[0] == '-' || label[len(label)-1] == '-' {
		return false
	}
	for index := range len(label) {
		c := label[index]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' && c != '_' {
			return false
		}
	}
	return true
}

// AllowsRequest reports whether a request with these Origin and Referer header
// values may be admitted. Origin is decisive when present; Referer stands in
// only without it. A request carrying neither is not from a browser page and
// is always allowed, as is every request when the list is empty.
func (l List) AllowsRequest(origin, referer string) bool {
	if len(l) == 0 {
		return true
	}
	source := strings.TrimSpace(origin)
	if source == "" {
		source = strings.TrimSpace(referer)
	}
	if source == "" {
		return true
	}
	if source == nullOrigin {
		return false
	}
	parsed, err := url.Parse(source)
	if err != nil {
		return false
	}
	return l.allowsHost(strings.ToLower(parsed.Hostname()))
}

func (l List) allowsHost(host string) bool {
	if host == "" {
		return false
	}
	for _, domain := range l {
		if parent, wildcard := strings.CutPrefix(domain, wildcardPrefix); wildcard {
			if strings.HasSuffix(host, "."+parent) {
				return true
			}
			continue
		}
		if host == domain {
			return true
		}
	}
	return false
}
