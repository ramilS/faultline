package netguard

import (
	"net/netip"
	"testing"
)

func TestPolicyAllowsWithoutNetworks(t *testing.T) {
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
		{"100.64.0.1", true, true},
		// netip's own predicates see through the IPv4-mapped form; a
		// prefix match does not, which is what Unmap is there for.
		{"::ffff:100.64.0.1", true, true},
		{"100.100.100.200", true, false},
		{"fd00:ec2::254", true, false},
		{"172.32.0.1", false, false},
	}
	for _, tc := range cases {
		address := netip.MustParseAddr(tc.address)
		if got := (Policy{}).Allows(address); got == tc.blocked {
			t.Errorf("Policy{}.Allows(%s) = %v, want %v", tc.address, got, !tc.blocked)
		}
		wantWithPrivate := !tc.blocked || tc.privateRange
		if got := (Policy{AllowPrivate: true}).Allows(address); got != wantWithPrivate {
			t.Errorf("Policy{AllowPrivate}.Allows(%s) = %v, want %v", tc.address, got, wantWithPrivate)
		}
	}
}

func TestPolicyAllowsListedNetworks(t *testing.T) {
	cases := []struct {
		name     string
		networks string
		address  string
		want     bool
	}{
		{"listed private range", "10.20.0.0/16", "10.20.3.4", true},
		{"private outside the list", "10.20.0.0/16", "10.21.0.1", false},
		{"other private range stays closed", "10.20.0.0/16", "192.168.1.1", false},
		{"listed IPv6 private range", "fd12::/16", "fd12::7", true},
		{"mapped address of a listed range", "10.20.0.0/16", "::ffff:10.20.0.1", true},
		{"listed CGNAT range", "100.64.0.0/10", "100.64.5.5", true},
		{"public stays open", "10.20.0.0/16", "8.8.8.8", true},
		{"listed loopback address", "127.0.0.1", "127.0.0.1", true},
		{"loopback outside the listed one", "127.0.0.1", "127.0.0.2", false},
		{"listed IPv6 loopback", "::1/128", "::1", true},
		{"listed link-local range", "169.254.10.0/24", "169.254.10.5", true},
		{"every address does not open loopback", "0.0.0.0/0", "127.0.0.1", false},
		{"every address does not open link-local", "0.0.0.0/0", "169.254.1.1", false},
		{"every address opens private", "0.0.0.0/0", "10.0.0.1", true},
		{"metadata inside a listed link-local range", "169.254.0.0/16", "169.254.169.254", false},
		{"metadata listed by itself", "169.254.169.254/32", "169.254.169.254", false},
		{"multicast listed by itself", "224.0.0.1", "224.0.0.1", false},
		{"unspecified listed by itself", "0.0.0.0", "0.0.0.0", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			networks, err := ParseNetworks(tc.networks)
			if err != nil {
				t.Fatalf("ParseNetworks(%q) = %v", tc.networks, err)
			}
			if got := (Policy{Networks: networks}).Allows(netip.MustParseAddr(tc.address)); got != tc.want {
				t.Errorf("Allows(%s) with %s = %v, want %v", tc.address, tc.networks, got, tc.want)
			}
		})
	}
}

func TestListable(t *testing.T) {
	cases := map[string]bool{
		"10.0.0.1":        true,
		"127.0.0.1":       true,
		"fe80::1":         true,
		"169.254.169.254": false,
		"224.0.0.1":       false,
		"::":              false,
	}
	for address, want := range cases {
		if got := Listable(netip.MustParseAddr(address)); got != want {
			t.Errorf("Listable(%s) = %v, want %v", address, got, want)
		}
	}
}

func TestParseNetworks(t *testing.T) {
	networks, err := ParseNetworks(" 10.0.0.0/8, 192.168.1.5 fd00::/8\n127.0.0.1/32 ")
	if err != nil {
		t.Fatalf("ParseNetworks = %v", err)
	}
	want := []string{"10.0.0.0/8", "192.168.1.5/32", "fd00::/8", "127.0.0.1/32"}
	if len(networks) != len(want) {
		t.Fatalf("ParseNetworks = %v, want %v", networks, want)
	}
	for index, network := range networks {
		if network.String() != want[index] {
			t.Errorf("network %d = %s, want %s", index, network, want[index])
		}
	}
	if empty, err := ParseNetworks("  "); err != nil || len(empty) != 0 {
		t.Errorf("ParseNetworks(blank) = %v, %v; want none", empty, err)
	}
	for _, bad := range []string{"10.0.0.5/8", "10.0.0.0/33", "example.com", "::ffff:10.0.0.0/104", "fe80::1%eth0"} {
		if _, err := ParseNetworks(bad); err == nil {
			t.Errorf("ParseNetworks(%q) accepted it", bad)
		}
	}
}
