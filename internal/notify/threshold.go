package notify

import (
	"slices"
	"time"
)

type RecentEvent struct {
	Environment string
	EventID     string
	ReceivedAt  time.Time
}

type IssueActivity struct {
	IssueID int64
	Level   string
	// Recent holds the batch's newest event per environment, oldest first.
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
func ThresholdProbes(channels []ChannelFilter, activity []IssueActivity) []ThresholdProbe {
	var probes []ThresholdProbe
	for _, issue := range activity {
		for _, channel := range channels {
			if channel.Threshold == nil || !levelAtLeast(issue.Level, channel.MinLevel) {
				continue
			}
			event, ok := newestAccepted(channel.Environments, issue.Recent)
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

func newestAccepted(accepted []string, recent []RecentEvent) (RecentEvent, bool) {
	for _, event := range slices.Backward(recent) {
		if len(accepted) == 0 || slices.Contains(accepted, event.Environment) {
			return event, true
		}
	}
	return RecentEvent{}, false
}
