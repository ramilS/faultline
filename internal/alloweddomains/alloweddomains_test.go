package alloweddomains

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestNormalizeLowercasesTakesHostsFromURLsAndDropsDuplicates(t *testing.T) {
	got, err := Normalize([]string{" App.Example.com ", "https://shop.example.com:8443/cart", "*.Example.org", "app.example.com"})
	if err != nil {
		t.Fatalf("Normalize() error = %v", err)
	}
	want := List{"app.example.com", "shop.example.com", "*.example.org"}
	if !slices.Equal(got, want) {
		t.Fatalf("Normalize() = %v, want %v", got, want)
	}
}

func TestNormalizeRefusesWhatIsNotAHost(t *testing.T) {
	for _, domain := range []string{"", "*", "*.", "exa mple.com", "-bad.com", "a..b", "example.com/path", "*.*.example.com", "https://", strings.Repeat("a", 64) + ".com"} {
		if _, err := Normalize([]string{domain}); !errors.Is(err, ErrInvalid) {
			t.Errorf("Normalize(%q) error = %v, want ErrInvalid", domain, err)
		}
	}
}

func TestNormalizeRefusesTooManyDomains(t *testing.T) {
	domains := make([]string, MaxDomains+1)
	for index := range domains {
		domains[index] = "example.com"
	}
	if _, err := Normalize(domains); !errors.Is(err, ErrInvalid) {
		t.Fatalf("Normalize() error = %v, want ErrInvalid", err)
	}
}

func TestAllowsRequest(t *testing.T) {
	list := List{"app.example.com", "*.example.org", "localhost"}
	cases := []struct {
		name    string
		list    List
		origin  string
		referer string
		want    bool
	}{
		{name: "empty list allows any origin", list: nil, origin: "https://evil.test", want: true},
		{name: "no origin and no referer is a server SDK", list: list, want: true},
		{name: "exact host", list: list, origin: "https://app.example.com", want: true},
		{name: "host compared without port and case", list: list, origin: "http://APP.example.com:3000", want: true},
		{name: "localhost", list: list, origin: "http://localhost:5173", want: true},
		{name: "wildcard subdomain", list: list, origin: "https://a.b.example.org", want: true},
		{name: "wildcard does not match its parent", list: list, origin: "https://example.org", want: false},
		{name: "suffix is not a subdomain", list: list, origin: "https://evilexample.org", want: false},
		{name: "unlisted origin", list: list, origin: "https://evil.test", want: false},
		{name: "opaque origin", list: list, origin: "null", want: false},
		{name: "referer without origin", list: list, referer: "https://app.example.com/checkout?step=2", want: true},
		{name: "unlisted referer", list: list, referer: "https://evil.test/", want: false},
		{name: "origin decides over referer", list: list, origin: "https://evil.test", referer: "https://app.example.com/", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.list.AllowsRequest(tc.origin, tc.referer); got != tc.want {
				t.Fatalf("AllowsRequest(%q, %q) = %v, want %v", tc.origin, tc.referer, got, tc.want)
			}
		})
	}
}
