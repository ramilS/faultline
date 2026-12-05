package notify

import (
	"slices"
	"strings"
)

// IssueChange is one issue a batch created or reopened, with the events of
// that batch that landed on it, in the order they were received. A status
// change carries the issue's latest event, and a new release the batch's
// events in it.
type IssueChange struct {
	IssueID int64
	Trigger Trigger
	Level   string
	// Release names the new release of a TriggerRelease change.
	Release string
	Events  []ChangeEvent
}

// ChangeEvent is an event a channel's filters judge, and the one a
// notification links to when it is the first the channel accepts, so the
// reader opens on what was reported rather than on whatever came last.
type ChangeEvent struct {
	Environment string
	EventID     string
	// Tags are EventTags: the SDK's tags with environment and release.
	Tags map[string]string
}

// ChannelFilter is the part of a channel that decides whether it receives a
// given change.
type ChannelFilter struct {
	ID               int64
	NotifyNew        bool
	NotifyRegression bool
	NotifyResolved   bool
	NotifyIgnored    bool
	NotifyUnresolved bool
	NotifyRelease    bool
	Threshold        *Threshold
	Environments     []string
	MinLevel         string
	TagFilters       []TagFilter
}

// Delivery is one message owed to one channel.
type Delivery struct {
	ChannelID   int64
	IssueID     int64
	Trigger     Trigger
	Environment string
	// EventID is the event that caused the change in Environment, or "" when
	// the change carried none.
	EventID string
	Release string
}

// Match pairs every change with every channel whose filters accept it.
//
// The environment and tag filters are judged on the events of the batch that
// caused the change: an issue first seen in staging does not notify a
// production-only channel, and when production events for it arrive later
// the issue is no longer new, so that channel never hears of it. This is the
// same "created in" semantics Sentry's issue alerts use.
func Match(channels []ChannelFilter, changes []IssueChange) []Delivery {
	var deliveries []Delivery
	for _, change := range changes {
		for _, channel := range channels {
			if !channel.wants(change.Trigger) || (change.Trigger != TriggerRelease && !levelAtLeast(change.Level, channel.MinLevel)) {
				continue
			}
			event, ok := channel.firstAccepted(change.Events)
			if !ok {
				continue
			}
			deliveries = append(deliveries, Delivery{ChannelID: channel.ID, IssueID: change.IssueID, Trigger: change.Trigger, Environment: event.Environment, EventID: event.EventID, Release: change.Release})
		}
	}
	return deliveries
}

func (c ChannelFilter) wants(trigger Trigger) bool {
	switch trigger {
	case TriggerNew:
		return c.NotifyNew
	case TriggerRegression, TriggerEscalation:
		return c.NotifyRegression
	case TriggerResolved:
		return c.NotifyResolved
	case TriggerIgnored:
		return c.NotifyIgnored
	case TriggerUnresolved:
		return c.NotifyUnresolved
	case TriggerRelease:
		return c.NotifyRelease
	case TriggerThreshold, TriggerTest, TriggerAssigned, TriggerSpike:
		return false
	}
	return false
}

// firstAccepted returns the event to report for a change: in the first
// environment, in sorted order, that holds an event the channel accepts, the
// first such event. A change with no events reaches only a channel with no
// environment or tag filter.
func (c ChannelFilter) firstAccepted(events []ChangeEvent) (ChangeEvent, bool) {
	if len(events) == 0 {
		return ChangeEvent{}, len(c.Environments) == 0 && len(c.TagFilters) == 0
	}
	ordered := slices.SortedStableFunc(slices.Values(events), func(a, b ChangeEvent) int {
		return strings.Compare(a.Environment, b.Environment)
	})
	for _, event := range ordered {
		if c.accepts(event.Environment, event.Tags) {
			return event, true
		}
	}
	return ChangeEvent{}, false
}

func (c ChannelFilter) accepts(environment string, tags map[string]string) bool {
	return (len(c.Environments) == 0 || slices.Contains(c.Environments, environment)) && tagsMatch(c.TagFilters, tags)
}
