package notify

import (
	"errors"
	"strings"
	"testing"
)

func channelOf(kind Kind, target string) ChannelInput {
	return ChannelInput{
		Name: "Alerts", Kind: kind, Target: target,
		Enabled: true, NotifyNew: true, Environments: []string{}, MinLevel: "error",
	}
}

func zulipChannel() ChannelInput {
	input := channelOf(KindZulip, "https://example.zulipchat.com")
	input.Secret = new("zulip-api-key")
	input.Settings = Settings{BotEmail: "alerts-bot@example.zulipchat.com", Stream: "ops", Topic: "errors"}
	return input
}

func gotifyChannel() ChannelInput {
	input := channelOf(KindGotify, "https://gotify.example.com")
	input.Secret = new("AbCdEf123")
	return input
}

func TestCreateAcceptsEveryKindsMinimalSettings(t *testing.T) {
	for name, input := range map[string]ChannelInput{
		"slack":       channelOf(KindSlack, "https://hooks.slack.com/services/T/B/x"),
		"discord":     channelOf(KindDiscord, "https://discord.com/api/webhooks/1/x"),
		"teams":       channelOf(KindTeams, "https://prod.westeurope.logic.azure.com/workflows/x"),
		"google chat": channelOf(KindGoogleChat, "https://chat.googleapis.com/v1/spaces/S/messages?key=k&token=t"),
		"ntfy":        channelOf(KindNtfy, "https://ntfy.sh/faultline-alerts"),
		"gotify":      gotifyChannel(),
		"zulip":       zulipChannel(),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := NewService(newMemoryChannels(), nil, ServiceOptions{}).Create(t.Context(), 1, input); err != nil {
				t.Fatalf("Create = %v", err)
			}
		})
	}
}

func TestCreateRejectsInvalidKindSettings(t *testing.T) {
	cases := map[string]struct {
		input   func() ChannelInput
		message string
	}{
		"slack with a secret": {func() ChannelInput {
			input := channelOf(KindSlack, "https://hooks.slack.com/x")
			input.Secret = new("x")
			return input
		}, "this channel type takes no secret"},
		"template on slack": {func() ChannelInput {
			input := channelOf(KindSlack, "https://hooks.slack.com/x")
			input.BodyTemplate = "{}"
			return input
		}, "a body template can only be set on a webhook"},
		"headers on discord": {func() ChannelInput {
			input := channelOf(KindDiscord, "https://discord.com/x")
			input.Headers = []HeaderInput{{Name: "X-A", Value: new("1")}}
			return input
		}, "custom headers can only be set on a webhook"},
		"zulip settings on ntfy": {func() ChannelInput {
			input := channelOf(KindNtfy, "https://ntfy.sh/a")
			input.Settings = Settings{Stream: "ops"}
			return input
		}, "bot email, stream and topic can only be set on a Zulip channel"},
		"ntfy without a topic":   {func() ChannelInput { return channelOf(KindNtfy, "https://ntfy.sh/") }, "topic URL must end in the topic name"},
		"ntfy with a query":      {func() ChannelInput { return channelOf(KindNtfy, "https://ntfy.sh/a?x=1") }, "topic URL must have no query"},
		"ntfy on loopback":       {func() ChannelInput { return channelOf(KindNtfy, "http://127.0.0.1/a") }, "topic URL must not point at a loopback"},
		"gotify without a token": {func() ChannelInput { return channelOf(KindGotify, "https://gotify.example.com") }, "application token is required"},
		"teams on metadata":      {func() ChannelInput { return channelOf(KindTeams, "http://169.254.169.254/x") }, "url must not point at a cloud metadata"},
		"zulip without a key":    {func() ChannelInput { i := zulipChannel(); i.Secret = nil; return i }, "API key is required"},
		"zulip without a stream": {func() ChannelInput { i := zulipChannel(); i.Settings.Stream = " "; return i }, "stream must be"},
		"zulip without a topic":  {func() ChannelInput { i := zulipChannel(); i.Settings.Topic = ""; return i }, "topic must be"},
		"zulip with a bad email": {func() ChannelInput { i := zulipChannel(); i.Settings.BotEmail = "bot"; return i }, "bot email must be"},
		"webhook reserved header": {func() ChannelInput {
			return webhookWithHeaders(HeaderInput{Name: "X-Faultline-Signature", Value: new("x")})
		}, "header X-Faultline-Signature is set by Faultline"},
		"webhook host header": {func() ChannelInput { return webhookWithHeaders(HeaderInput{Name: "Host", Value: new("x")}) }, "header Host is set by Faultline"},
		"webhook header twice": {func() ChannelInput {
			return webhookWithHeaders(HeaderInput{Name: "X-A", Value: new("1")}, HeaderInput{Name: "x-a", Value: new("2")})
		}, "header x-a is listed twice"},
		"webhook header newline":   {func() ChannelInput { return webhookWithHeaders(HeaderInput{Name: "X-A", Value: new("a\r\nX-B: b")}) }, "header X-A must not contain control characters"},
		"webhook bad header name":  {func() ChannelInput { return webhookWithHeaders(HeaderInput{Name: "X A", Value: new("1")}) }, `header name "X A" is not`},
		"webhook header no value":  {func() ChannelInput { return webhookWithHeaders(HeaderInput{Name: "X-A"}) }, "header X-A needs a value"},
		"webhook template invalid": {func() ChannelInput { i := validWebhook(); i.BodyTemplate = `{"a": {{.Issue.Title}}}`; return i }, "body template does not render valid JSON"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			repository := newMemoryChannels()

			_, err := NewService(repository, nil, ServiceOptions{}).Create(t.Context(), 1, tc.input())

			var invalid *ValidationError
			if !errors.As(err, &invalid) || !strings.HasPrefix(invalid.Message, tc.message) {
				t.Fatalf("Create = %v, want a ValidationError starting %q", err, tc.message)
			}
			if repository.createCalls != 0 {
				t.Fatal("an invalid channel reached the repository")
			}
		})
	}
}

func webhookWithHeaders(headers ...HeaderInput) ChannelInput {
	input := validWebhook()
	input.Headers = headers
	return input
}

func TestCreateAcceptsANonJSONTemplateWithItsContentType(t *testing.T) {
	input := webhookWithHeaders(HeaderInput{Name: "content-type", Value: new("text/plain")})
	input.BodyTemplate = "{{.Text}}"

	if _, err := NewService(newMemoryChannels(), nil, ServiceOptions{}).Create(t.Context(), 1, input); err != nil {
		t.Fatalf("Create = %v", err)
	}
}

func TestUpdateKeepsAHeaderValueSavedWithoutOne(t *testing.T) {
	repository := newMemoryChannels(Channel{ID: 3, Kind: KindWebhook, Target: "https://hooks.example/faultline"})
	repository.headers[3] = []Header{{Name: "Authorization", Value: "Bearer stored"}, {Name: "X-Dropped", Value: "1"}}
	input := webhookWithHeaders(HeaderInput{Name: "authorization"}, HeaderInput{Name: "X-New", Value: new("2")})

	if _, err := NewService(repository, nil, ServiceOptions{}).Update(t.Context(), 1, 3, input); err != nil {
		t.Fatalf("Update = %v", err)
	}

	got := repository.lastUpdate.Headers
	if len(got) != 2 || got[0].Name != "authorization" || *got[0].Value != "Bearer stored" || got[1].Name != "X-New" || *got[1].Value != "2" {
		t.Fatalf("headers = %+v", got)
	}
}

func TestUpdateRequiresStoredCredentialsAgainForANewURL(t *testing.T) {
	cases := map[string]struct {
		stored  Channel
		secret  string
		headers []Header
		input   ChannelInput
		message string
	}{
		"gotify token": {
			stored: Channel{ID: 3, Kind: KindGotify, Target: "https://gotify.example.com"}, secret: "AbCdEf123",
			input: func() ChannelInput {
				i := gotifyChannel()
				i.Target = "https://elsewhere.example"
				i.Secret = nil
				return i
			}(),
			message: "enter the application token again when changing the URL",
		},
		"ntfy token": {
			stored: Channel{ID: 3, Kind: KindNtfy, Target: "https://ntfy.sh/a"}, secret: "tk_1",
			input:   channelOf(KindNtfy, "https://elsewhere.example/a"),
			message: "enter the access token again when changing the URL",
		},
		"zulip key": {
			stored: Channel{ID: 3, Kind: KindZulip, Target: "https://example.zulipchat.com"}, secret: "key",
			input: func() ChannelInput {
				i := zulipChannel()
				i.Target = "https://elsewhere.example"
				i.Secret = nil
				return i
			}(),
			message: "enter the API key again when changing the URL",
		},
		"webhook header kept by name": {
			stored: Channel{ID: 3, Kind: KindWebhook, Target: "https://hooks.example/old"}, headers: []Header{{Name: "Authorization", Value: "x"}},
			input:   webhookWithHeaders(HeaderInput{Name: "Authorization"}),
			message: "enter the value of header Authorization again",
		},
		"webhook headers omitted": {
			stored: Channel{ID: 3, Kind: KindWebhook, Target: "https://hooks.example/old"}, headers: []Header{{Name: "Authorization", Value: "x"}},
			input:   validWebhook(),
			message: "enter the header values again",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			repository := newMemoryChannels(tc.stored)
			repository.secrets[3] = tc.secret
			repository.headers[3] = tc.headers

			_, err := NewService(repository, nil, ServiceOptions{}).Update(t.Context(), 1, 3, tc.input)

			var invalid *ValidationError
			if !errors.As(err, &invalid) || !strings.HasPrefix(invalid.Message, tc.message) {
				t.Fatalf("Update = %v, want %q", err, tc.message)
			}
		})
	}
}

func TestUpdateKeepsStoredCredentialsForTheSameURL(t *testing.T) {
	repository := newMemoryChannels(Channel{ID: 3, Kind: KindGotify, Target: "https://gotify.example.com"})
	repository.secrets[3] = "AbCdEf123"
	input := gotifyChannel()
	input.Secret = nil

	if _, err := NewService(repository, nil, ServiceOptions{}).Update(t.Context(), 1, 3, input); err != nil {
		t.Fatalf("Update = %v", err)
	}
	if repository.lastUpdate.Secret != nil {
		t.Fatal("the stored token was replaced")
	}
}
