package notify

import (
	"reflect"
	"testing"
)

func TestMatch(t *testing.T) {
	everything := ChannelFilter{ID: 1, NotifyNew: true, NotifyRegression: true, MinLevel: "debug"}
	newIssue := IssueChange{IssueID: 10, Trigger: TriggerNew, Level: "error", Events: []ChangeEvent{
		{Environment: "staging", EventID: "evt-staging", Tags: map[string]string{"environment": "staging", "customer": "acme"}},
		{Environment: "production", EventID: "evt-production", Tags: map[string]string{"environment": "production", "customer": "globex"}},
		{Environment: "production", EventID: "evt-production-acme", Tags: map[string]string{"environment": "production", "customer": "acme-eu"}},
	}}

	cases := map[string]struct {
		channel ChannelFilter
		change  IssueChange
		want    []Delivery
	}{
		"an unfiltered channel takes a new issue and reports its first environment": {
			everything, newIssue,
			[]Delivery{{ChannelID: 1, IssueID: 10, Trigger: TriggerNew, Environment: "production", EventID: "evt-production"}},
		},
		"an unfiltered channel takes an issue whose events carried no environment": {
			everything, IssueChange{IssueID: 10, Trigger: TriggerNew, Level: "error"},
			[]Delivery{{ChannelID: 1, IssueID: 10, Trigger: TriggerNew, Environment: ""}},
		},
		"a channel muted for new issues skips one": {
			ChannelFilter{ID: 1, NotifyRegression: true, MinLevel: "debug"}, newIssue, nil,
		},
		"a channel muted for regressions skips one": {
			ChannelFilter{ID: 1, NotifyNew: true, MinLevel: "debug"},
			IssueChange{IssueID: 10, Trigger: TriggerRegression, Level: "error"}, nil,
		},
		"a regression reaches a channel that wants regressions": {
			ChannelFilter{ID: 1, NotifyRegression: true, MinLevel: "debug"},
			IssueChange{IssueID: 10, Trigger: TriggerRegression, Level: "error"},
			[]Delivery{{ChannelID: 1, IssueID: 10, Trigger: TriggerRegression}},
		},
		"an escalation reaches a channel that wants regressions": {
			ChannelFilter{ID: 1, NotifyRegression: true, MinLevel: "debug"},
			IssueChange{IssueID: 10, Trigger: TriggerEscalation, Level: "error"},
			[]Delivery{{ChannelID: 1, IssueID: 10, Trigger: TriggerEscalation}},
		},
		"a channel muted for regressions skips an escalation": {
			ChannelFilter{ID: 1, NotifyNew: true, MinLevel: "debug"},
			IssueChange{IssueID: 10, Trigger: TriggerEscalation, Level: "error"}, nil,
		},
		"a level below the channel minimum is skipped": {
			ChannelFilter{ID: 1, NotifyNew: true, MinLevel: "error"},
			IssueChange{IssueID: 10, Trigger: TriggerNew, Level: "warning"}, nil,
		},
		"a level equal to the channel minimum passes": {
			ChannelFilter{ID: 1, NotifyNew: true, MinLevel: "warning"},
			IssueChange{IssueID: 10, Trigger: TriggerNew, Level: "warning"},
			[]Delivery{{ChannelID: 1, IssueID: 10, Trigger: TriggerNew}},
		},
		"an unknown issue level is ranked as error rather than dropped": {
			ChannelFilter{ID: 1, NotifyNew: true, MinLevel: "error"},
			IssueChange{IssueID: 10, Trigger: TriggerNew, Level: "critical"},
			[]Delivery{{ChannelID: 1, IssueID: 10, Trigger: TriggerNew}},
		},
		"an environment filter reports the environment it matched": {
			ChannelFilter{ID: 1, NotifyNew: true, MinLevel: "debug", Environments: []string{"staging"}}, newIssue,
			[]Delivery{{ChannelID: 1, IssueID: 10, Trigger: TriggerNew, Environment: "staging", EventID: "evt-staging"}},
		},
		"an environment filter with no overlap skips the change": {
			ChannelFilter{ID: 1, NotifyNew: true, MinLevel: "debug", Environments: []string{"development"}}, newIssue, nil,
		},
		"a tag filter reports the first event it accepts": {
			ChannelFilter{ID: 1, NotifyNew: true, MinLevel: "debug", TagFilters: []TagFilter{{Key: "customer", Value: "acme-*"}}}, newIssue,
			[]Delivery{{ChannelID: 1, IssueID: 10, Trigger: TriggerNew, Environment: "production", EventID: "evt-production-acme"}},
		},
		"a tag filter with no matching event skips the change": {
			ChannelFilter{ID: 1, NotifyNew: true, MinLevel: "debug", TagFilters: []TagFilter{{Key: "customer", Value: "initech"}}}, newIssue, nil,
		},
		"tag and environment filters must hold on the same event": {
			ChannelFilter{ID: 1, NotifyNew: true, MinLevel: "debug", Environments: []string{"production"}, TagFilters: []TagFilter{{Key: "customer", Value: "acme"}}},
			newIssue, nil,
		},
		"every tag filter must match": {
			ChannelFilter{ID: 1, NotifyNew: true, MinLevel: "debug", TagFilters: []TagFilter{{Key: "customer", Value: "acme"}, {Key: "environment", Value: "staging"}}},
			newIssue,
			[]Delivery{{ChannelID: 1, IssueID: 10, Trigger: TriggerNew, Environment: "staging", EventID: "evt-staging"}},
		},
		"a tag filter skips a change that carried no event": {
			ChannelFilter{ID: 1, NotifyNew: true, MinLevel: "debug", TagFilters: []TagFilter{{Key: "customer", Value: "*"}}},
			IssueChange{IssueID: 10, Trigger: TriggerNew, Level: "error"}, nil,
		},
		"an environment filter skips an issue whose events carried no environment": {
			ChannelFilter{ID: 1, NotifyNew: true, MinLevel: "debug", Environments: []string{"production"}},
			IssueChange{IssueID: 10, Trigger: TriggerNew, Level: "error"}, nil,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got := Match([]ChannelFilter{tc.channel}, []IssueChange{tc.change})
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("Match = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestMatchStatusChangesAndReleases(t *testing.T) {
	statusChannel := ChannelFilter{ID: 1, NotifyResolved: true, NotifyIgnored: true, NotifyUnresolved: true, NotifyRelease: true, MinLevel: "error", Environments: []string{"production"}}
	latest := []ChangeEvent{{Environment: "production", EventID: "evt-latest"}}
	cases := map[string]struct {
		channel ChannelFilter
		change  IssueChange
		want    []Delivery
	}{
		"a resolve reaches a channel that wants it": {
			statusChannel, IssueChange{IssueID: 10, Trigger: TriggerResolved, Level: "error", Events: latest},
			[]Delivery{{ChannelID: 1, IssueID: 10, Trigger: TriggerResolved, Environment: "production", EventID: "evt-latest"}},
		},
		"an ignore reaches a channel that wants it": {
			statusChannel, IssueChange{IssueID: 10, Trigger: TriggerIgnored, Level: "error", Events: latest},
			[]Delivery{{ChannelID: 1, IssueID: 10, Trigger: TriggerIgnored, Environment: "production", EventID: "evt-latest"}},
		},
		"an unresolve reaches a channel that wants it": {
			statusChannel, IssueChange{IssueID: 10, Trigger: TriggerUnresolved, Level: "error", Events: latest},
			[]Delivery{{ChannelID: 1, IssueID: 10, Trigger: TriggerUnresolved, Environment: "production", EventID: "evt-latest"}},
		},
		"a status change is judged on the issue's latest event": {
			statusChannel, IssueChange{IssueID: 10, Trigger: TriggerResolved, Level: "error", Events: []ChangeEvent{{Environment: "staging", EventID: "evt-staging"}}}, nil,
		},
		"a status change below the minimum level is skipped": {
			statusChannel, IssueChange{IssueID: 10, Trigger: TriggerResolved, Level: "warning", Events: latest}, nil,
		},
		"a channel that wants only new issues skips a resolve": {
			ChannelFilter{ID: 1, NotifyNew: true, NotifyRegression: true, MinLevel: "debug"}, IssueChange{IssueID: 10, Trigger: TriggerResolved, Level: "error", Events: latest}, nil,
		},
		"a new release ignores the minimum level and carries its name": {
			statusChannel, IssueChange{IssueID: 10, Trigger: TriggerRelease, Level: "debug", Release: "2.4.0", Events: latest},
			[]Delivery{{ChannelID: 1, IssueID: 10, Trigger: TriggerRelease, Environment: "production", EventID: "evt-latest", Release: "2.4.0"}},
		},
		"a channel that does not want releases skips one": {
			ChannelFilter{ID: 1, NotifyNew: true, MinLevel: "debug"}, IssueChange{IssueID: 10, Trigger: TriggerRelease, Release: "2.4.0", Events: latest}, nil,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if got := Match([]ChannelFilter{tc.channel}, []IssueChange{tc.change}); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("Match = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestMatchFansEveryChangeOutToEveryAcceptingChannel(t *testing.T) {
	channels := []ChannelFilter{
		{ID: 1, NotifyNew: true, NotifyRegression: true, MinLevel: "debug"},
		{ID: 2, NotifyNew: true, MinLevel: "fatal"},
	}
	changes := []IssueChange{
		{IssueID: 10, Trigger: TriggerNew, Level: "fatal"},
		{IssueID: 11, Trigger: TriggerRegression, Level: "fatal"},
	}

	want := []Delivery{
		{ChannelID: 1, IssueID: 10, Trigger: TriggerNew},
		{ChannelID: 2, IssueID: 10, Trigger: TriggerNew},
		{ChannelID: 1, IssueID: 11, Trigger: TriggerRegression},
	}
	if got := Match(channels, changes); !reflect.DeepEqual(got, want) {
		t.Fatalf("Match = %+v, want %+v", got, want)
	}
}
