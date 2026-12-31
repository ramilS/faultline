package notify

import (
	"net/url"
	"strings"
)

func (n Notification) WithSpike(spike Spike) Notification {
	n.Spike = &spike
	n.Title = "Dropping error events above " + plural(int(spike.LimitPerHour), "event") + " an hour"
	n.Level = levelWarning
	return n
}

func (s Spike) usualRate() string {
	if s.BaselinePerHour == nil {
		return "not known yet, less than a day of history"
	}
	return plural(int(*s.BaselinePerHour), "event") + " an hour"
}

func spikeDetails(spike *Spike) []messageDetail {
	if spike == nil {
		return nil
	}
	return []messageDetail{
		{label: "Limit", value: plural(int(spike.LimitPerHour), "event") + " an hour"},
		{label: "Usual rate", value: spike.usualRate()},
	}
}

func SpikeURL(publicURL, projectSlug string) string {
	if publicURL == "" {
		return ""
	}
	return strings.TrimRight(publicURL, "/") + "/" + url.PathEscape(projectSlug) + "/settings/filters#spike-protection"
}

func (n Notification) link(publicURL string) string {
	if n.Spike != nil {
		return SpikeURL(publicURL, n.ProjectSlug)
	}
	return IssueURL(publicURL, n.ProjectSlug, n.IssueID, n.EventID, n.Environment)
}
