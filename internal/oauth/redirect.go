package oauth

import (
	"net/url"
)

func parseRedirectURI(raw string) (*url.URL, bool) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.Fragment != "" || parsed.Opaque != "" {
		return nil, false
	}
	switch parsed.Scheme {
	case "https":
		return parsed, true
	case "http":
		return parsed, isLoopbackHost(parsed.Hostname())
	default:
		return nil, false
	}
}

func validRedirectURI(raw string) bool {
	_, ok := parseRedirectURI(raw)
	return ok
}

func isLoopbackHost(host string) bool {
	return host == "127.0.0.1" || host == "::1" || host == "localhost"
}

func isLoopbackRedirect(parsed *url.URL) bool {
	return parsed.Scheme == "http" && isLoopbackHost(parsed.Hostname())
}

// redirectMatches compares a requested redirect URI with the client's list.
// RFC 8252 §7.3: a native client picks a free port at runtime, so a loopback
// redirect matches a registered one on any port.
func redirectMatches(registered []string, requested string) bool {
	candidate, ok := parseRedirectURI(requested)
	if !ok {
		return false
	}
	for _, entry := range registered {
		if entry == requested {
			return true
		}
		if !isLoopbackRedirect(candidate) {
			continue
		}
		stored, ok := parseRedirectURI(entry)
		if ok && isLoopbackRedirect(stored) && stored.Hostname() == candidate.Hostname() &&
			stored.EscapedPath() == candidate.EscapedPath() && stored.RawQuery == candidate.RawQuery {
			return true
		}
	}
	return false
}
