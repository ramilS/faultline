package postgres

import (
	"slices"
	"strconv"
	"strings"

	"github.com/ramilS/faultline/internal/issue"
	"github.com/ramilS/faultline/internal/storage"
)

// newestVersions finds the newest version among each issue's events. An issue with an event whose
// version cannot be read maps to nil, which reopens it: nothing shows that event to be older than the fix.
func newestVersions[K comparable](events []storage.EventRow, issueOf func(fingerprint string) K) map[K]issue.Version {
	newest := make(map[K]issue.Version)
	for _, event := range events {
		key := issueOf(event.Fingerprint)
		version, _ := issue.ParseVersion(valueOrEmpty(event.Release))
		current, found := newest[key]
		switch {
		case !found || version == nil:
			newest[key] = version
		case current != nil && slices.Compare(version, current) > 0:
			newest[key] = version
		}
	}
	return newest
}

func versionLiteral(version issue.Version) *string {
	if version == nil {
		return nil
	}
	numbers := make([]string, len(version))
	for index, number := range version {
		numbers[index] = strconv.FormatInt(number, 10)
	}
	literal := "{" + strings.Join(numbers, ",") + "}"
	return &literal
}

// causedBy reports whether the event belongs to the transition: an event older than the version
// the issue was resolved in did not reopen it.
func (t issueTransition) causedBy(event storage.EventRow) bool {
	if t.resolvedIn == nil {
		return true
	}
	version, ok := issue.ParseVersion(valueOrEmpty(event.Release))
	return !ok || slices.Compare(version, t.resolvedIn) >= 0
}
