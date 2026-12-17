package tracker

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/ramilS/faultline/internal/outbound"
	"github.com/ramilS/faultline/internal/platform/netguard"
)

func withToken(input IntegrationInput) IntegrationInput {
	token := testToken
	input.Name, input.Secret = "Tasks", &token
	return input
}

func TestNormalizeFillsTheDefaultsOfAKind(t *testing.T) {
	for name, test := range map[string]struct {
		input    IntegrationInput
		target   string
		settings Settings
	}{
		"linear": {IntegrationInput{Kind: KindLinear, Settings: Settings{Team: " ENG ", Project: "dropped"}}, linearEndpoint, Settings{Team: "ENG"}},
		"github": {IntegrationInput{Kind: KindGitHub, Settings: Settings{Repository: "acme/shop", Labels: []string{"bug", " bug "}}}, defaultGitHubAPI, Settings{Repository: "acme/shop", Labels: []string{"bug"}}},
		"gitlab": {IntegrationInput{Kind: KindGitLab, Settings: Settings{Project: "/acme/shop/"}}, defaultGitLab, Settings{Project: "acme/shop"}},
		"jira": {
			IntegrationInput{Kind: KindJira, Target: "https://acme.atlassian.net/", Settings: Settings{Project: "shop", Email: "dev@example.com"}},
			"https://acme.atlassian.net", Settings{Project: "SHOP", Email: "dev@example.com", IssueType: "Task"},
		},
		"youtrack": {IntegrationInput{Kind: KindYouTrack, Target: "https://acme.youtrack.cloud", Settings: Settings{Project: "SHOP"}}, "https://acme.youtrack.cloud", Settings{Project: "SHOP"}},
		"http": {
			IntegrationInput{Kind: KindHTTP, Target: "https://next.example/tasks?board=1"},
			"https://next.example/tasks?board=1", Settings{Method: "POST", IDPointer: "/id", URLPointer: "/url"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := normalize(withToken(test.input), nil, netguard.Policy{})
			if err != nil || got.Target != test.target || !reflect.DeepEqual(got.Settings, test.settings) {
				t.Fatalf("normalize = %q %+v, %v", got.Target, got.Settings, err)
			}
		})
	}
}

func TestNormalizeRefusesWhatATrackerCannotTake(t *testing.T) {
	custom := IntegrationInput{Kind: KindHTTP, Target: "https://next.example/tasks"}
	with := func(change func(*IntegrationInput)) IntegrationInput {
		input := custom
		change(&input)
		return input
	}
	for name, test := range map[string]struct {
		input IntegrationInput
		want  string
	}{
		"unknown kind":            {IntegrationInput{Kind: "trello"}, "kind must be one of"},
		"linear url":              {IntegrationInput{Kind: KindLinear, Target: "https://evil.example", Settings: Settings{Team: "ENG"}}, "leave the URL empty"},
		"linear label name":       {IntegrationInput{Kind: KindLinear, Settings: Settings{Team: "ENG", Labels: []string{"bug"}}}, "label ids"},
		"github path escape":      {IntegrationInput{Kind: KindGitHub, Settings: Settings{Repository: "acme/.."}}, "owner/name"},
		"gitlab dots":             {IntegrationInput{Kind: KindGitLab, Settings: Settings{Project: "../.."}}, "project must be"},
		"jira without url":        {IntegrationInput{Kind: KindJira, Settings: Settings{Project: "SHOP", Email: "dev@example.com"}}, "url"},
		"jira colon in email":     {IntegrationInput{Kind: KindJira, Target: "https://a.example", Settings: Settings{Project: "SHOP", Email: "a:b@example.com"}}, "email"},
		"youtrack labels":         {IntegrationInput{Kind: KindYouTrack, Target: "https://a.example", Settings: Settings{Project: "SHOP", Labels: []string{"x"}}}, "labels"},
		"template on a preset":    {IntegrationInput{Kind: KindGitHub, BodyTemplate: "{}", Settings: Settings{Repository: "a/b"}}, "custom tracker"},
		"private address":         {with(func(i *IntegrationInput) { i.Target = "http://127.0.0.1/tasks" }), "url"},
		"password in url":         {with(func(i *IntegrationInput) { i.Target = "https://me:secret@next.example" }), "user name or password"},
		"other scheme":            {with(func(i *IntegrationInput) { i.Target = "ftp://next.example" }), "url"},
		"method":                  {with(func(i *IntegrationInput) { i.Settings.Method = "DELETE" }), "POST or PUT"},
		"pointer":                 {with(func(i *IntegrationInput) { i.Settings.IDPointer = "data.id" }), "JSON Pointers"},
		"link without id":         {with(func(i *IntegrationInput) { i.Settings.URLTemplate = "https://next.example/" }), "{{.ID}}"},
		"link with another field": {with(func(i *IntegrationInput) { i.Settings.URLTemplate = "https://next.example/{{.ID}}/{{.Token}}" }), "{{.ID}}"},
		"script link":             {with(func(i *IntegrationInput) { i.Settings.URLTemplate = "javascript:{{.ID}}" }), "absolute http or https"},
		"broken json":             {with(func(i *IntegrationInput) { i.BodyTemplate = `{"t":"{{.Title}}"}` }), "valid JSON"},
		"icon color":              {with(func(i *IntegrationInput) { i.Settings.Icon.Color = "red" }), "#rrggbb"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := normalize(withToken(test.input), nil, netguard.Policy{})
			rejected, ok := errors.AsType[*ValidationError](err)
			if !ok || !strings.Contains(rejected.Message, test.want) {
				t.Fatalf("normalize = %v, want a message with %q", err, test.want)
			}
		})
	}
}

func TestAStoredTokenStaysWithItsAddress(t *testing.T) {
	stored := &Destination{Kind: KindJira, Target: "https://acme.atlassian.net", Secret: testToken}
	input := IntegrationInput{Name: "Jira", Kind: KindJira, Target: "https://acme.atlassian.net", Settings: Settings{Project: "SHOP", Email: "dev@example.com"}}
	if _, err := normalize(input, stored, netguard.Policy{}); err != nil {
		t.Fatalf("keeping the token at its address: %v", err)
	}
	input.Target = "https://elsewhere.example"
	if _, err := normalize(input, stored, netguard.Policy{}); !errors.Is(err, ErrInvalidIntegration) {
		t.Fatalf("moving the token to another address = %v, want a refusal", err)
	}
	if _, err := normalize(withToken(input), stored, netguard.Policy{}); err != nil {
		t.Fatalf("moving with the token entered again: %v", err)
	}
}

func TestAStoredHeaderValueStaysWithItsAddress(t *testing.T) {
	stored := &Destination{Kind: KindHTTP, Target: "https://next.example", Headers: []outbound.Header{{Name: "X-Key", Value: "hidden"}}}
	input := IntegrationInput{Name: "Next", Kind: KindHTTP, Target: "https://elsewhere.example"}
	if _, err := normalize(input, stored, netguard.Policy{}); !errors.Is(err, ErrInvalidIntegration) {
		t.Fatalf("normalize = %v, want a refusal", err)
	}
}

func TestAPresetNeedsAToken(t *testing.T) {
	_, err := normalize(IntegrationInput{Name: "GH", Kind: KindGitHub, Settings: Settings{Repository: "a/b"}}, nil, netguard.Policy{})
	if rejected, ok := errors.AsType[*ValidationError](err); !ok || rejected.Message != "token is required" {
		t.Fatalf("normalize = %v", err)
	}
}

func TestScopeDecidesWhichProjectsAnIntegrationServes(t *testing.T) {
	for name, test := range map[string]struct {
		projectID int64
		input     IntegrationInput
		valid     bool
	}{
		"project":               {1, IntegrationInput{}, true},
		"project for others":    {1, IntegrationInput{AllProjects: true}, false},
		"instance for all":      {InstanceScope, IntegrationInput{AllProjects: true}, true},
		"instance for some":     {InstanceScope, IntegrationInput{Projects: []string{"web", "web"}}, true},
		"instance for none":     {InstanceScope, IntegrationInput{}, false},
		"instance for all+some": {InstanceScope, IntegrationInput{AllProjects: true, Projects: []string{"web"}}, false},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := normalizeScope(test.projectID, test.input)
			if (err == nil) != test.valid || len(got.Projects) > 1 {
				t.Fatalf("normalizeScope = %+v, %v", got, err)
			}
		})
	}
}

func TestNormalizeTaskURLAcceptsOnlyPages(t *testing.T) {
	if got, err := NormalizeTaskURL(" https://tracker.example/issue/1 "); err != nil || got != "https://tracker.example/issue/1" {
		t.Fatalf("NormalizeTaskURL = %q, %v", got, err)
	}
	for _, raw := range []string{"", "tracker.example/1", "javascript:alert(1)", "https://", "https://me:pw@tracker.example/1", "https://a.example/" + strings.Repeat("a", outbound.MaxURLLength)} {
		if _, err := NormalizeTaskURL(raw); !errors.Is(err, ErrInvalidURL) {
			t.Errorf("NormalizeTaskURL(%.40q) = %v, want ErrInvalidURL", raw, err)
		}
	}
}
