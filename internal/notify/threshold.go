package notify

import (
	"slices"
	"time"
)

type RecentEvent struct {
	Environment string
	EventID     string
	ReceivedAt  time.Time
	// Tags are EventTags, for the channel's tag filter.
	Tags map[string]string
}

type IssueActivity struct {
	IssueID int64
	Level   string
	// Recent holds the batch's events on the issue, oldest first.
	Recent []RecentEvent
}

// ThresholdProbe is a (channel, issue) pair whose event count, in
// Environments (empty: all) over the window ending at WindowEnd, must be
// checked against Threshold. Environment and EventID name the batch event
// a fired alert links to.
type ThresholdProbe struct {
	ChannelID    int64
	IssueID      int64
	Threshold    Threshold
	Environments []string
	Environment  string
	EventID      string
	WindowEnd    time.Time
}

// ThresholdProbes skips a channel whose environments got none of the batch's
// events for the issue: the batch cannot have moved that channel's count.
// The tag filter is judged on the event that would report the alert, the
// newest one the channel accepts; the count itself covers every event in the
// channel's environments.
func ThresholdProbes(channels []ChannelFilter, activity []IssueActivity) []ThresholdProbe {
	var probes []ThresholdProbe
	for _, issue := range activity {
		for _, channel := range channels {
			if channel.Threshold == nil || !levelAtLeast(issue.Level, channel.MinLevel) {
				continue
			}
			event, ok := newestAccepted(channel, issue.Recent)
			if !ok {
				continue
			}
			probes = append(probes, ThresholdProbe{
				ChannelID:    channel.ID,
				IssueID:      issue.IssueID,
				Threshold:    *channel.Threshold,
				Environments: channel.Environments,
				Environment:  event.Environment,
				EventID:      event.EventID,
				WindowEnd:    event.ReceivedAt,
			})
		}
	}
	return probes
}

func newestAccepted(channel ChannelFilter, recent []RecentEvent) (RecentEvent, bool) {
	for _, event := range slices.Backward(recent) {
		if channel.accepts(event.Environment, event.Tags) {
			return event, true
		}
	}
	return RecentEvent{}, false
}
