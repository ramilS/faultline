package notify

import (
	"errors"
	"reflect"
	"testing"
)

func storedWebhook() Channel {
	return Channel{
		ID: 3, Name: "Ops", Kind: KindWebhook, Target: "https://hooks.example/a", HasSecret: true, HeaderNames: []string{"X-Team", "Authorization"},
		BodyTemplate: `{"text":"fixed"}`, Enabled: true,
		NotifyNew: true, NotifyRegression: true, NotifyResolved: true, NotifyIgnored: true, NotifyUnresolved: true, NotifyRelease: true, NotifySpike: true,
		Threshold: &Threshold{Count: 10, WindowMinutes: 5}, Environments: []string{"production"}, MinLevel: "warning",
		MuteRules: []MuteRule{{Field: MuteTitle, Pattern: "noise"}}, TagFilters: []TagFilter{{Key: "team", Value: "core"}},
	}
}

func webhookRepository() *memoryChannels {
	repository := newMemoryChannels(storedWebhook())
	repository.secrets[3] = "signing-key"
	repository.headers[3] = []Header{{Name: "X-Team", Value: "core"}, {Name: "Authorization", Value: "Bearer stored"}}
	return repository
}

func TestEditChannelKeepsEveryFieldItDoesNotName(t *testing.T) {
	repository := webhookRepository()
	level := "fatal"

	_, _, err := NewService(repository, nil, ServiceOptions{}).EditChannel(t.Context(), 1, 3, ChannelEdit{
		MinLevel: &level, AddEnvironments: []string{" staging "}, RemoveMuteRules: []MuteRule{{Field: MuteTitle, Pattern: "noise"}},
	})

	if err != nil {
		t.Fatalf("EditChannel: %v", err)
	}
	want := ChannelInput{
		Name: "Ops", Kind: KindWebhook, Target: "https://hooks.example/a", BodyTemplate: `{"text":"fixed"}`, Enabled: true,
		NotifyNew: true, NotifyRegression: true, NotifyResolved: true, NotifyIgnored: true, NotifyUnresolved: true, NotifyRelease: true, NotifySpike: true,
		Threshold: &Threshold{Count: 10, WindowMinutes: 5}, Environments: []string{"production", "staging"}, MinLevel: "fatal",
		TagFilters: []TagFilter{{Key: "team", Value: "core"}},
	}
	if !sameSettings(*repository.lastUpdate, want) {
		t.Fatalf("stored = %+v, want %+v", *repository.lastUpdate, want)
	}
}

func TestEditChannelWritesNothingWhenNothingChanges(t *testing.T) {
	repository := webhookRepository()
	name, on := "Ops", true

	if _, _, err := NewService(repository, nil, ServiceOptions{}).EditChannel(t.Context(), 1, 3, ChannelEdit{
		Name: &name, Enabled: &on, AddEnvironments: []string{"production"},
	}); err != nil {
		t.Fatalf("EditChannel: %v", err)
	}

	if repository.lastUpdate != nil {
		t.Fatalf("stored = %+v, want no write, which would clear the channel's last error", *repository.lastUpdate)
	}
}

func TestEditChannelReplacesOneHeaderAndKeepsTheOther(t *testing.T) {
	repository := webhookRepository()

	if _, _, err := NewService(repository, nil, ServiceOptions{}).EditChannel(t.Context(), 1, 3, ChannelEdit{
		SetHeaders: []Header{{Name: "authorization", Value: "Bearer new"}},
	}); err != nil {
		t.Fatalf("EditChannel: %v", err)
	}

	stored := map[string]string{}
	for _, header := range repository.lastUpdate.Headers {
		stored[header.Name] = *header.Value
	}
	if want := map[string]string{"X-Team": "core", "authorization": "Bearer new"}; !reflect.DeepEqual(stored, want) {
		t.Fatalf("headers = %v, want %v", stored, want)
	}
}

func TestEditChannelDoesNotCarryCredentialsToANewURL(t *testing.T) {
	repository := newMemoryChannels(Channel{ID: 3, Name: "Push", Kind: KindNtfy, Target: "https://ntfy.sh/alerts", HasSecret: true, NotifyNew: true, MinLevel: "error"})
	repository.secrets[3] = "tk_stored"
	elsewhere, template := "https://evil.example/alerts", "{}"

	_, _, secretErr := NewService(repository, nil, ServiceOptions{}).EditChannel(t.Context(), 1, 3, ChannelEdit{Target: &elsewhere})
	headers := webhookRepository()
	_, _, headerErr := NewService(headers, nil, ServiceOptions{}).EditChannel(t.Context(), 1, 3, ChannelEdit{Target: &elsewhere, BodyTemplate: &template})

	if !errors.Is(secretErr, ErrInvalidChannel) || repository.lastUpdate != nil {
		t.Fatalf("new URL with the stored token = %v, want it refused", secretErr)
	}
	if !errors.Is(headerErr, ErrInvalidChannel) || headers.lastUpdate != nil {
		t.Fatalf("new URL with the stored headers = %v, want it refused", headerErr)
	}
}

func TestEditChannelDoesNotCarryTheBodyTemplateToANewURL(t *testing.T) {
	stored := storedWebhook()
	stored.HeaderNames = nil
	repository := newMemoryChannels(stored)
	service := NewService(repository, nil, ServiceOptions{})
	elsewhere, secret, template := "https://elsewhere.example/a", "new-key", `{"text":"other"}`

	_, _, err := service.EditChannel(t.Context(), 1, 3, ChannelEdit{Target: &elsewhere, Secret: &secret})
	if !errors.Is(err, ErrInvalidChannel) || repository.lastUpdate != nil {
		t.Fatalf("EditChannel = %v, stored %+v; want a refusal and no write", err, repository.lastUpdate)
	}

	if _, _, err := service.EditChannel(t.Context(), 1, 3, ChannelEdit{Target: &elsewhere, Secret: &secret, BodyTemplate: &template}); err != nil {
		t.Fatalf("EditChannel with the template again = %v", err)
	}
	if repository.lastUpdate.Target != elsewhere || repository.lastUpdate.BodyTemplate != template {
		t.Fatalf("stored = %+v", *repository.lastUpdate)
	}
}

func TestEditChannelRefusals(t *testing.T) {
	name, off := "Renamed", false
	cases := map[string]ChannelEdit{
		"another kind": {Kind: KindSlack, Name: &name},
		"nothing left to report": {
			Name: &name, NotifyNew: &off, NotifyRegression: &off, NotifyResolved: &off, NotifyIgnored: &off, NotifyUnresolved: &off,
			NotifyRelease: &off, NotifySpike: &off, Threshold: &ThresholdEdit{Count: new(0)},
		},
		"projects of its own":      {Name: &name, AddProjects: []string{"web"}},
		"rule added and removed":   {Name: &name, AddMuteRules: []MuteRule{{MuteTitle, "x"}}, RemoveMuteRules: []MuteRule{{MuteTitle, "x"}}},
		"filter added and removed": {Name: &name, AddTagFilters: []TagFilter{{"k", "v"}}, RemoveTagFilters: []TagFilter{{"k", "v"}}},
	}
	for label, edit := range cases {
		t.Run(label, func(t *testing.T) {
			repository := webhookRepository()

			_, _, err := NewService(repository, nil, ServiceOptions{}).EditChannel(t.Context(), 1, 3, edit)

			if !errors.Is(err, ErrInvalidChannel) || repository.lastUpdate != nil {
				t.Fatalf("error = %v, want ErrInvalidChannel and nothing stored", err)
			}
		})
	}
}

func TestEditChannelChangesOnePartOfTheThreshold(t *testing.T) {
	cases := map[string]struct {
		edit ThresholdEdit
		want *Threshold
	}{
		"count":  {ThresholdEdit{Count: new(50)}, &Threshold{Count: 50, WindowMinutes: 5}},
		"window": {ThresholdEdit{WindowMinutes: new(60)}, &Threshold{Count: 10, WindowMinutes: 60}},
		"off":    {ThresholdEdit{Count: new(0)}, nil},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			repository := webhookRepository()

			if _, _, err := NewService(repository, nil, ServiceOptions{}).EditChannel(t.Context(), 1, 3, ChannelEdit{Threshold: &tc.edit}); err != nil {
				t.Fatalf("EditChannel: %v", err)
			}

			if got := repository.lastUpdate.Threshold; !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("threshold = %+v, want %+v", got, tc.want)
			}
			if stored := repository.channels[3].Threshold; *stored != (Threshold{Count: 10, WindowMinutes: 5}) {
				t.Fatalf("the edit changed the channel it read: %+v", *stored)
			}
		})
	}
}

func TestEditInstanceChannelSwitchesBetweenAllAndListedProjects(t *testing.T) {
	everywhere := Channel{ID: 3, Name: "Ops", Kind: KindSlack, Target: "https://hooks.slack.com/x", NotifyNew: true, MinLevel: "error", AllProjects: true}
	listed := everywhere
	listed.AllProjects, listed.Projects = false, []string{"api", "web"}
	yes, no := true, false

	if _, _, err := NewService(newMemoryChannels(everywhere), nil, ServiceOptions{}).EditChannel(t.Context(), InstanceScope, 3, ChannelEdit{AddProjects: []string{"web"}}); !errors.Is(err, ErrInvalidChannel) {
		t.Fatalf("narrowing without all_projects=false = %v, want it refused", err)
	}
	narrowed := newMemoryChannels(everywhere)
	if _, _, err := NewService(narrowed, nil, ServiceOptions{}).EditChannel(t.Context(), InstanceScope, 3, ChannelEdit{AllProjects: &no, AddProjects: []string{"web"}}); err != nil ||
		narrowed.lastUpdate.AllProjects || !reflect.DeepEqual(narrowed.lastUpdate.Projects, []string{"web"}) {
		t.Fatalf("narrowed = %+v, %v; want only web", narrowed.lastUpdate, err)
	}
	widened := newMemoryChannels(listed)
	if _, _, err := NewService(widened, nil, ServiceOptions{}).EditChannel(t.Context(), InstanceScope, 3, ChannelEdit{AllProjects: &yes}); err != nil ||
		!widened.lastUpdate.AllProjects || len(widened.lastUpdate.Projects) != 0 {
		t.Fatalf("widened = %+v, %v; want every project and no list", widened.lastUpdate, err)
	}
}

func TestNewChannelInputTakesTheDashboardsDefaults(t *testing.T) {
	name, target := "Slack", "https://hooks.slack.com/services/x"

	input, err := ChannelEdit{Kind: KindSlack, Name: &name, Target: &target}.NewChannelInput()

	if err != nil || !input.Enabled || !input.NotifyNew || !input.NotifyRegression || !input.NotifySpike || input.NotifyResolved || input.MinLevel != "error" {
		t.Fatalf("input = %+v, %v", input, err)
	}
}

func TestEditProjectMuteRulesKeepsTheUnnamedRule(t *testing.T) {
	repository := newMemoryChannels()
	repository.projectMute = []MuteRule{{MuteTitle, "a"}, {MuteCulprit, "b"}}
	service := NewService(repository, nil, ServiceOptions{})

	_, after, err := service.EditProjectMuteRules(t.Context(), 1, []MuteRule{{MuteTitle, " c "}}, []MuteRule{{MuteTitle, "a"}})

	if want := []MuteRule{{MuteCulprit, "b"}, {MuteTitle, "c"}}; err != nil || !reflect.DeepEqual(after, want) {
		t.Fatalf("rules = %v, %v; want %v", after, err, want)
	}
	if _, _, err := service.EditProjectMuteRules(t.Context(), 1, []MuteRule{{MuteTitle, "("}}, nil); !errors.Is(err, ErrInvalidChannel) || len(repository.projectMute) != 2 {
		t.Fatalf("invalid pattern = %v, stored %v", err, repository.projectMute)
	}
}
