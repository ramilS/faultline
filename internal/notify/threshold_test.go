package notify

import (
	"reflect"
	"testing"
	"time"
)

func TestThresholdProbes(t *testing.T) {
	early := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	late := early.Add(time.Minute)
	threshold := &Threshold{Count: 100, WindowMinutes: 10}
	issue := IssueActivity{IssueID: 7, Level: "error", Recent: []RecentEvent{
		{Environment: "production", EventID: "evt-production", ReceivedAt: early, Tags: map[string]string{"region": "eu"}},
		{Environment: "staging", EventID: "evt-staging", ReceivedAt: late, Tags: map[string]string{"region": "us"}},
	}}

	cases := map[string]struct {
		channel ChannelFilter
		want    []ThresholdProbe
	}{
		"an unfiltered channel probes the issue at its newest event": {
			ChannelFilter{ID: 1, Threshold: threshold, MinLevel: "debug"},
			[]ThresholdProbe{{ChannelID: 1, IssueID: 7, Threshold: *threshold, Environment: "staging", EventID: "evt-staging", WindowEnd: late}},
		},
		"an environment filter counts only its environments and ends the window at their newest event": {
			ChannelFilter{ID: 1, Threshold: threshold, MinLevel: "debug", Environments: []string{"production"}},
			[]ThresholdProbe{{ChannelID: 1, IssueID: 7, Threshold: *threshold, Environments: []string{"production"}, Environment: "production", EventID: "evt-production", WindowEnd: early}},
		},
		"a channel whose environments got no event in the batch is not probed": {
			ChannelFilter{ID: 1, Threshold: threshold, MinLevel: "debug", Environments: []string{"development"}}, nil,
		},
		"a tag filter reports the newest event it accepts": {
			ChannelFilter{ID: 1, Threshold: threshold, MinLevel: "debug", TagFilters: []TagFilter{{Key: "region", Value: "eu"}}},
			[]ThresholdProbe{{ChannelID: 1, IssueID: 7, Threshold: *threshold, Environment: "production", EventID: "evt-production", WindowEnd: early}},
		},
		"a tag filter no event of the batch matches is not probed": {
			ChannelFilter{ID: 1, Threshold: threshold, MinLevel: "debug", TagFilters: []TagFilter{{Key: "region", Value: "ap"}}}, nil,
		},
		"a channel without a threshold is not probed": {
			ChannelFilter{ID: 1, NotifyNew: true, MinLevel: "debug"}, nil,
		},
		"an issue below the channel's minimum level is not probed": {
			ChannelFilter{ID: 1, Threshold: threshold, MinLevel: "fatal"}, nil,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got := ThresholdProbes([]ChannelFilter{tc.channel}, []IssueActivity{issue})
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("ThresholdProbes =\n%+v\nwant\n%+v", got, tc.want)
			}
		})
	}
}

func TestMatchNeverQueuesAThresholdAsATransition(t *testing.T) {
	channel := ChannelFilter{ID: 1, NotifyNew: true, NotifyRegression: true, Threshold: &Threshold{Count: 1, WindowMinutes: 1}, MinLevel: "debug"}
	if got := Match([]ChannelFilter{channel}, []IssueChange{{IssueID: 7, Trigger: TriggerThreshold, Level: "error"}}); got != nil {
		t.Fatalf("Match = %+v, want nothing", got)
	}
}
