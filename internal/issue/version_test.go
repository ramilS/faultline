package issue

import (
	"slices"
	"testing"
)

func TestReleaseVersionsAreOrdered(t *testing.T) {
	ascending := []string{
		"com.acme.app@0.5.0+17", "0.5.1-beta.1", "v0.5.1", "app@0.5.1.2", "0.5.2", "0.10", "1.0.0", "2026.12.22",
	}
	for index := 1; index < len(ascending); index++ {
		older, olderOK := ParseVersion(ascending[index-1])
		newer, newerOK := ParseVersion(ascending[index])
		if !olderOK || !newerOK || slices.Compare(older, newer) >= 0 {
			t.Errorf("%s %v is not older than %s %v", ascending[index-1], older, ascending[index], newer)
		}
	}
}

func TestReleasesOfOneVersionAreEqual(t *testing.T) {
	want, _ := ParseVersion("0.5.0")
	for _, release := range []string{"v0.5.0", "0.5", "app@0.5.0", "@acme/web@0.5.0", "com.acme.app@0.5.0+17"} {
		if got, ok := ParseVersion(release); !ok || !slices.Equal(got, want) {
			t.Errorf("version of %s = %v, %v; want %v", release, got, ok, want)
		}
	}
}

func TestReleasesWithoutAVersionAreRefused(t *testing.T) {
	for _, release := range []string{"", "1234567", "a1b2c3d", "app@", "1.2.3.4.5", "0.5.x", "9999999999.1", "1..2"} {
		if got, ok := ParseVersion(release); ok {
			t.Errorf("version of %q = %v, want none", release, got)
		}
	}
}

func TestNewResolvedInTakesABareVersion(t *testing.T) {
	resolved, err := NewResolvedIn(" 0.5.2 ")
	if err != nil || resolved.Release != "0.5.2" || !slices.Equal(resolved.Version, Version{0, 5, 2, 0, 1}) {
		t.Fatalf("resolved in = %+v (%v), want 0.5.2", resolved, err)
	}
	for _, release := range []string{"", "com.acme.app@0.5.2", "0.5.2+19", "next", "a1b2c3d"} {
		if _, err := NewResolvedIn(release); err == nil {
			t.Errorf("NewResolvedIn(%q) succeeded, want a refusal", release)
		}
	}
}
