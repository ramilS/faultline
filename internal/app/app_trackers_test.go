package app

import (
	"strings"
	"testing"

	"github.com/ramilS/faultline/internal/api"
)

type appTrackerServiceStub struct{ api.TrackerService }

// The token of an integration is a credential and its address can carry one,
// so only the tasks of an issue are open to members.
func TestTrackerIntegrationRoutesAreOwnerGated(t *testing.T) {
	owners, members := 0, 0
	for _, current := range trackerRoutes(testDependencies(t)) {
		want := gateOwner
		if strings.Contains(current.pattern, "/issues/") {
			want = gateMember
			members++
		} else {
			owners++
		}
		if current.gate != want {
			t.Errorf("route %q gate = %v, want %v", current.pattern, current.gate, want)
		}
	}
	if owners != 10 || members != 4 {
		t.Fatalf("routes = %d for owners and %d for members, want 10 and 4", owners, members)
	}
}

func TestTrackerRoutesAbsentWithoutAService(t *testing.T) {
	if routes := trackerRoutes(Dependencies{}); routes != nil {
		t.Fatalf("routes = %v, want none", routes)
	}
}
