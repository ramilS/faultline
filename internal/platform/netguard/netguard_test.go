package netguard

import (
	"net/netip"
	"testing"
)

func TestAllowedAddress(t *testing.T) {
	cases := []struct {
		address      string
		blocked      bool
		privateRange bool
	}{
		{"8.8.8.8", false, false},
		{"2001:4860:4860::8888", false, false},
		{"127.0.0.1", true, false},
		{"127.10.0.1", true, false},
		{"::1", true, false},
		{"::ffff:127.0.0.1", true, false},
		{"169.254.169.254", true, false},
		{"fe80::1", true, false},
		{"0.0.0.0", true, false},
		{"::", true, false},
		{"224.0.0.1", true, false},
		{"ff02::1", true, false},
		{"10.0.0.5", true, true},
		{"172.16.0.1", true, true},
		{"172.31.255.255", true, true},
		{"192.168.1.10", true, true},
		{"fd00::1", true, true},
		{"::ffff:10.0.0.5", true, true},
		{"100.100.100.200", true, true},
		// netip's own predicates see through the IPv4-mapped form; a
		// prefix match does not, which is what Unmap is there for.
		{"::ffff:100.100.100.200", true, true},
		{"172.32.0.1", false, false},
	}
	for _, tc := range cases {
		address := netip.MustParseAddr(tc.address)
		if got := AllowedAddress(address, false); got == tc.blocked {
			t.Errorf("AllowedAddress(%s, false) = %v, want %v", tc.address, got, !tc.blocked)
		}
		wantWithPrivate := !tc.blocked || tc.privateRange
		if got := AllowedAddress(address, true); got != wantWithPrivate {
			t.Errorf("AllowedAddress(%s, true) = %v, want %v", tc.address, got, wantWithPrivate)
		}
	}
}
