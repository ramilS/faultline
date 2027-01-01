package usage

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

type clock struct{ at time.Time }

func (c *clock) now() time.Time { return c.at }

func TestThrottleRecordsAKeyOncePerInterval(t *testing.T) {
	c := &clock{at: time.Unix(1_000, 0)}
	throttle := NewThrottle(time.Hour, c.now)

	if !throttle.Due("a") {
		t.Fatal("first use not due")
	}
	c.at = c.at.Add(59 * time.Minute)
	if throttle.Due("a") {
		t.Fatal("due again within the interval")
	}
	if !throttle.Due("b") {
		t.Fatal("another key is not due")
	}
	c.at = c.at.Add(time.Minute)
	if !throttle.Due("a") {
		t.Fatal("not due once the interval has passed")
	}
}

func TestThrottleForgetMakesAKeyDueAgain(t *testing.T) {
	throttle := NewThrottle(time.Hour, (&clock{at: time.Unix(1_000, 0)}).now)
	throttle.Due("a")
	throttle.Forget("a")
	if !throttle.Due("a") {
		t.Fatal("not due after Forget")
	}
}

func TestThrottleNeverRemembersMoreThanItsLimit(t *testing.T) {
	throttle := NewThrottle(time.Hour, (&clock{at: time.Unix(1_000, 0)}).now)
	for i := range maxKeys + 1 {
		if !throttle.Due(strconv.Itoa(i)) {
			t.Fatalf("new key %d not due", i)
		}
		if len(throttle.last) > maxKeys {
			t.Fatalf("remembers %d keys, want at most %d", len(throttle.last), maxKeys)
		}
	}
	if throttle.Due(strconv.Itoa(maxKeys)) {
		t.Fatal("the key that overflowed the set is due again")
	}
}

func TestReleaseLabelDropsANameTooLongToBeARelease(t *testing.T) {
	longest := strings.Repeat("r", maxReleaseBytes)
	if got := ReleaseLabel(longest); got != longest {
		t.Fatalf("label = %q, want the longest allowed release kept", got)
	}
	if got := ReleaseLabel(longest + "r"); got != "" {
		t.Fatalf("label = %q, want none", got)
	}
}
