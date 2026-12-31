package notify

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ramilS/faultline/internal/platform/netguard"
)

type memoryChannels struct {
	channels    map[int64]Channel
	secrets     map[int64]string
	headers     map[int64][]Header
	lastCreate  *ChannelInput
	lastUpdate  *ChannelInput
	createCalls int
	projectMute []MuteRule
	attempts    []Attempt
}

func newMemoryChannels(existing ...Channel) *memoryChannels {
	repository := &memoryChannels{channels: map[int64]Channel{}, secrets: map[int64]string{}, headers: map[int64][]Header{}}
	for _, channel := range existing {
		repository.channels[channel.ID] = channel
	}
	return repository
}

func (m *memoryChannels) List(context.Context, int64) ([]Channel, error) { return nil, nil }

func (m *memoryChannels) Get(_ context.Context, _, channelID int64) (Channel, Destination, error) {
	channel, ok := m.channels[channelID]
	if !ok {
		return Channel{}, Destination{}, ErrChannelNotFound
	}
	return channel, Destination{Kind: channel.Kind, Target: channel.Target, Secret: m.secrets[channelID], Headers: m.headers[channelID]}, nil
}

func (m *memoryChannels) Create(_ context.Context, projectID int64, input ChannelInput) (Channel, error) {
	m.createCalls++
	m.lastCreate = &input
	return Channel{ID: 1, ProjectID: projectID, Name: input.Name, Kind: input.Kind}, nil
}

func (m *memoryChannels) Update(_ context.Context, _, channelID int64, input ChannelInput) (Channel, error) {
	m.lastUpdate = &input
	return m.channels[channelID], nil
}

func (m *memoryChannels) Delete(context.Context, int64, int64) error { return nil }

func (m *memoryChannels) RecordAttempt(_ context.Context, attempt Attempt) error {
	m.attempts = append(m.attempts, attempt)
	return nil
}

func (m *memoryChannels) Attempts(context.Context, int64, int64) ([]Attempt, error) {
	return m.attempts, nil
}

func (m *memoryChannels) ProjectMuteRules(context.Context, int64) ([]MuteRule, error) {
	return m.projectMute, nil
}

func (m *memoryChannels) SetProjectMuteRules(_ context.Context, _ int64, rules []MuteRule) error {
	m.projectMute = rules
	return nil
}

func (m *memoryChannels) Edit(ctx context.Context, projectID, channelID int64, edit func(Channel, Destination) (*ChannelInput, error)) (before, after Channel, err error) {
	before, destination, err := m.Get(ctx, projectID, channelID)
	if err != nil {
		return Channel{}, Channel{}, err
	}
	m.lastUpdate, err = edit(before, destination)
	if err != nil {
		return Channel{}, Channel{}, err
	}
	return before, before, nil
}

func (m *memoryChannels) EditProjectMuteRules(_ context.Context, _ int64, edit func([]MuteRule) ([]MuteRule, error)) (before, after []MuteRule, err error) {
	before = m.projectMute
	if after, err = edit(before); err != nil {
		return nil, nil, err
	}
	m.projectMute = after
	return before, after, nil
}

func validTelegram() ChannelInput {
	return ChannelInput{
		Name: "Ops chat", Kind: KindTelegram, Target: "-1001234567890", Secret: new("123456789:AAEhBP0av28fsJz-2kqEs_a1b2c3d4e5f6g"),
		Enabled: true, NotifyNew: true, NotifyRegression: true, Environments: []string{}, MinLevel: "error",
	}
}

func validWebhook() ChannelInput {
	return ChannelInput{
		Name: "Hook", Kind: KindWebhook, Target: "https://hooks.example/faultline",
		Enabled: true, NotifyNew: true, Environments: []string{}, MinLevel: "debug",
	}
}

func TestCreateRejectsInvalidInput(t *testing.T) {
	cases := map[string]struct {
		mutate  func(*ChannelInput)
		message string
	}{
		"blank name":            {func(i *ChannelInput) { i.Name = "   " }, "name must be"},
		"no trigger selected":   {func(i *ChannelInput) { i.NotifyNew, i.NotifyRegression = false, false }, "choose at least one"},
		"unknown level":         {func(i *ChannelInput) { i.MinLevel = "critical" }, "min_level must be"},
		"zero threshold count":  {func(i *ChannelInput) { i.Threshold = &Threshold{Count: 0, WindowMinutes: 10} }, "threshold count must be"},
		"huge threshold count":  {func(i *ChannelInput) { i.Threshold = &Threshold{Count: MaxThresholdCount + 1, WindowMinutes: 10} }, "threshold count must be"},
		"zero threshold window": {func(i *ChannelInput) { i.Threshold = &Threshold{Count: 10, WindowMinutes: 0} }, "threshold window must be"},
		"day-long-plus window": {func(i *ChannelInput) {
			i.Threshold = &Threshold{Count: 10, WindowMinutes: MaxThresholdWindowMinutes + 1}
		}, "threshold window must be"},
		"unknown kind":          {func(i *ChannelInput) { i.Kind = "pagerduty" }, "kind must be"},
		"blank environment":     {func(i *ChannelInput) { i.Environments = []string{"prod", " "} }, "each environment"},
		"telegram chat by name": {func(i *ChannelInput) { i.Target = "ops chat" }, "chat id must be"},
		"telegram no token":     {func(i *ChannelInput) { i.Secret = nil }, "bot token is required"},
		"telegram bad token":    {func(i *ChannelInput) { i.Secret = new("not-a-token") }, "bot token must look like"},
		"oversized secret":      {func(i *ChannelInput) { i.Secret = new(strings.Repeat("a", maxSecretLength+1)) }, "secret must be at most"},
		"invalid mute pattern":  {func(i *ChannelInput) { i.MuteRules = []MuteRule{{MuteTitle, "("}} }, `mute pattern "(" is not`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			repository := newMemoryChannels()
			input := validTelegram()
			tc.mutate(&input)

			_, err := NewService(repository, nil, ServiceOptions{}).Create(t.Context(), 1, input)

			var invalid *ValidationError
			if !errors.As(err, &invalid) || !errors.Is(err, ErrInvalidChannel) || !strings.HasPrefix(invalid.Message, tc.message) {
				t.Fatalf("Create = %v, want a ValidationError starting %q", err, tc.message)
			}
			if repository.createCalls != 0 {
				t.Fatal("an invalid channel reached the repository")
			}
		})
	}
}

func TestCreateRejectsWebhookURLsThatAreNotAbsoluteHTTP(t *testing.T) {
	for _, target := range []string{"hooks.example/x", "ftp://hooks.example/x", "/relative", "https://", "javascript:alert(1)"} {
		input := validWebhook()
		input.Target = target

		_, err := NewService(newMemoryChannels(), nil, ServiceOptions{}).Create(t.Context(), 1, input)

		if !errors.Is(err, ErrInvalidChannel) {
			t.Errorf("Create(%q) = %v, want ErrInvalidChannel", target, err)
		}
	}
}

func TestCreateNormalizesInput(t *testing.T) {
	repository := newMemoryChannels()
	input := validTelegram()
	input.Name = "  Ops chat "
	input.Target = " @faultline_alerts "
	input.Environments = []string{" production", "production", "staging "}

	if _, err := NewService(repository, nil, ServiceOptions{}).Create(t.Context(), 1, input); err != nil {
		t.Fatalf("Create = %v", err)
	}

	stored := repository.lastCreate
	if stored.Name != "Ops chat" || stored.Target != "@faultline_alerts" || !reflect.DeepEqual(stored.Environments, []string{"production", "staging"}) {
		t.Fatalf("stored input = %+v", stored)
	}
}

func TestCreateAcceptsAWebhookWithoutASecret(t *testing.T) {
	if _, err := NewService(newMemoryChannels(), nil, ServiceOptions{}).Create(t.Context(), 1, validWebhook()); err != nil {
		t.Fatalf("Create = %v", err)
	}
}

func TestUpdateWithoutSecretKeepsTheStoredToken(t *testing.T) {
	repository := newMemoryChannels(Channel{ID: 3, Kind: KindTelegram})
	input := validTelegram()
	input.Secret = nil

	if _, err := NewService(repository, nil, ServiceOptions{}).Update(t.Context(), 1, 3, input); err != nil {
		t.Fatalf("Update = %v", err)
	}
	if repository.lastUpdate == nil || repository.lastUpdate.Secret != nil {
		t.Fatalf("update input = %+v, want a nil secret passed through", repository.lastUpdate)
	}
}

func TestUpdateRefusesToChangeKind(t *testing.T) {
	repository := newMemoryChannels(Channel{ID: 3, Kind: KindTelegram})

	_, err := NewService(repository, nil, ServiceOptions{}).Update(t.Context(), 1, 3, validWebhook())

	var invalid *ValidationError
	if !errors.As(err, &invalid) || invalid.Message != "kind cannot be changed" || repository.lastUpdate != nil {
		t.Fatalf("Update = %v, want \"kind cannot be changed\" and no write", err)
	}
}

func TestUpdateOfAnUnknownChannelIsNotFound(t *testing.T) {
	_, err := NewService(newMemoryChannels(), nil, ServiceOptions{}).Update(t.Context(), 1, 99, validTelegram())

	if !errors.Is(err, ErrChannelNotFound) {
		t.Fatalf("Update = %v, want ErrChannelNotFound", err)
	}
}

func TestSendTestUsesTheStoredDestination(t *testing.T) {
	repository := newMemoryChannels(Channel{ID: 3, Kind: KindTelegram, Target: "-100"})
	repository.secrets[3] = "123456789:token"
	transport := &recordingTransport{}

	err := NewService(repository, transport, ServiceOptions{PublicURL: "https://faultline.example/"}).SendTest(t.Context(), 1, 3, ProjectRef{Slug: "shop", Name: "Shop", IconEmoji: "🛒"})

	if err != nil {
		t.Fatalf("SendTest = %v", err)
	}
	want := Destination{Kind: KindTelegram, Target: "-100", Secret: "123456789:token"}
	if !reflect.DeepEqual(transport.destination, want) || transport.notification.ProjectEmoji != "🛒" || transport.notification.Trigger != TriggerTest || transport.notification.IssueURL != "https://faultline.example/shop/issues" {
		t.Fatalf("sent %+v to %+v", transport.notification, transport.destination)
	}
}

type recordingTransport struct {
	destination  Destination
	notification Notification
	reply        Reply
	err          error
}

func (r *recordingTransport) Send(_ context.Context, destination Destination, n Notification, _ int64) (Reply, error) {
	r.destination, r.notification = destination, n
	return r.reply, r.err
}

func TestCreateRefusesWebhookURLsThatPointInside(t *testing.T) {
	cases := []struct {
		target       string
		allowPrivate bool
		message      string
	}{
		{"http://localhost:8080/hook", true, "url must not point at this server"},
		{"http://api.localhost/hook", true, "url must not point at this server"},
		{"http://127.0.0.1/hook", true, "url must not point at a loopback"},
		{"http://[::1]:9000/hook", true, "url must not point at a loopback"},
		{"http://169.254.169.254/latest/meta-data/", true, "url must not point at a cloud metadata"},
		{"http://10.0.0.5/hook", false, "url points at a private network address"},
		{"http://192.168.1.10/hook", false, "url points at a private network address"},
	}
	for _, tc := range cases {
		input := validWebhook()
		input.Target = tc.target

		_, err := NewService(newMemoryChannels(), nil, ServiceOptions{Network: netguard.Policy{AllowPrivate: tc.allowPrivate}}).Create(t.Context(), 1, input)

		invalid, ok := errors.AsType[*ValidationError](err)
		if !ok || !strings.HasPrefix(invalid.Message, tc.message) {
			t.Errorf("Create(%s, allowPrivate=%v) = %v, want %q", tc.target, tc.allowPrivate, err, tc.message)
		}
	}
}

func TestCreateAcceptsPrivateAddressesWhenAllowedAndAnyHostname(t *testing.T) {
	for _, tc := range []struct {
		target       string
		allowPrivate bool
	}{
		{"http://10.0.0.5/hook", true},
		{"http://n8n:5678/webhook/faultline", false},
		{"https://hooks.example.com/x", false},
	} {
		input := validWebhook()
		input.Target = tc.target

		if _, err := NewService(newMemoryChannels(), nil, ServiceOptions{Network: netguard.Policy{AllowPrivate: tc.allowPrivate}}).Create(t.Context(), 1, input); err != nil {
			t.Errorf("Create(%s, allowPrivate=%v) = %v", tc.target, tc.allowPrivate, err)
		}
	}
}

func TestCreateFollowsAllowedNetworks(t *testing.T) {
	networks, err := netguard.ParseNetworks("10.20.0.0/16, 127.0.0.1/32")
	if err != nil {
		t.Fatal(err)
	}
	policy := netguard.Policy{Networks: networks}
	cases := []struct {
		target  string
		proxy   string
		message string
	}{
		{target: "http://10.20.3.4/hook"},
		{target: "http://127.0.0.1:9000/hook"},
		{target: "http://localhost:9000/hook"},
		{proxy: "socks5://10.20.0.9:1080"},
		{proxy: "socks5://127.0.0.1:1080"},
		{target: "http://10.21.0.1/hook", message: "url points at a private network address"},
		{target: "http://127.0.0.2/hook", message: "url must not point at a loopback"},
		{proxy: "socks5://192.168.1.1:1080", message: "proxy points at a private network address"},
		{target: "http://169.254.169.254/latest/meta-data/", message: "url must not point at a cloud metadata"},
	}
	for _, tc := range cases {
		input := validWebhook()
		input.Target = tc.target
		if tc.proxy != "" {
			input = validTelegram()
			input.Proxy = new(tc.proxy)
		}

		_, err := NewService(newMemoryChannels(), nil, ServiceOptions{Network: policy}).Create(t.Context(), 1, input)

		if tc.message == "" {
			if err != nil {
				t.Errorf("Create(%s%s) = %v", tc.target, tc.proxy, err)
			}
			continue
		}
		invalid, ok := errors.AsType[*ValidationError](err)
		if !ok || !strings.HasPrefix(invalid.Message, tc.message) {
			t.Errorf("Create(%s%s) = %v, want %q", tc.target, tc.proxy, err, tc.message)
		}
	}
}

func TestCreateRejectsInvalidProxies(t *testing.T) {
	cases := []struct {
		proxy        string
		allowPrivate bool
		message      string
	}{
		{"tg://proxy?server=proxy.example.com&port=443&secret=abc", true, "proxy must be an http://"},
		{"ftp://proxy.example.com", true, "proxy must be an http://"},
		{"proxy.example.com:1080", true, "proxy must be an http://"},
		{"socks5://", true, "proxy must name a host"},
		{"http://proxy.example.com:3128/path", true, "proxy must be scheme://"},
		{"socks5://proxy.example.com:1080?x=1", true, "proxy must be scheme://"},
		{"socks5://localhost:1080", true, "proxy must not point at this server"},
		{"socks5://127.0.0.1:1080", true, "proxy must not point at a loopback"},
		{"http://169.254.169.254:80", true, "proxy must not point at a cloud metadata"},
		{"socks5://10.0.0.5:1080", false, "proxy points at a private network address"},
		{"socks5://" + strings.Repeat("a", maxProxyLength) + ":1080", true, "proxy must be at most"},
	}
	for _, tc := range cases {
		input := validTelegram()
		input.Proxy = new(tc.proxy)
		repository := newMemoryChannels()

		_, err := NewService(repository, nil, ServiceOptions{Network: netguard.Policy{AllowPrivate: tc.allowPrivate}}).Create(t.Context(), 1, input)

		invalid, ok := errors.AsType[*ValidationError](err)
		if !ok || !strings.HasPrefix(invalid.Message, tc.message) || repository.createCalls != 0 {
			t.Errorf("Create(proxy %s, allowPrivate=%v) = %v, want %q", tc.proxy, tc.allowPrivate, err, tc.message)
		}
	}
}

func TestCreateAcceptsEveryProxyScheme(t *testing.T) {
	for _, tc := range []struct {
		proxy        string
		allowPrivate bool
	}{
		{"socks5://bot:p%40ss@proxy.example.com:1080", false},
		{"socks5h://proxy.example.com:1080", false},
		{"http://user:secret@proxy.example.com:3128", false},
		{"https://proxy.example.com:443/", false},
		{"socks5://xray:1080", false},
		{"socks5://10.0.0.5:1080", true},
	} {
		repository := newMemoryChannels()
		input := validTelegram()
		input.Proxy = new("  " + tc.proxy + " ")

		_, err := NewService(repository, nil, ServiceOptions{Network: netguard.Policy{AllowPrivate: tc.allowPrivate}}).Create(t.Context(), 1, input)

		if err != nil {
			t.Errorf("Create(proxy %s) = %v", tc.proxy, err)
			continue
		}
		if stored := repository.lastCreate.Proxy; stored == nil || *stored != tc.proxy {
			t.Errorf("stored proxy = %v, want %q trimmed", stored, tc.proxy)
		}
	}
}

func TestProxyIsOnlyForTelegram(t *testing.T) {
	input := validWebhook()
	input.Proxy = new("socks5://proxy.example.com:1080")

	_, err := NewService(newMemoryChannels(), nil, ServiceOptions{}).Create(t.Context(), 1, input)

	if invalid, ok := errors.AsType[*ValidationError](err); !ok || invalid.Message != "a proxy can only be set on a Telegram channel" {
		t.Fatalf("Create = %v, want the webhook proxy refused", err)
	}
}

func TestUpdatePassesTheProxyChoiceThrough(t *testing.T) {
	for name, proxy := range map[string]*string{"keep": nil, "remove": new("")} {
		t.Run(name, func(t *testing.T) {
			repository := newMemoryChannels(Channel{ID: 3, Kind: KindTelegram})
			input := validTelegram()
			input.Proxy = proxy

			if _, err := NewService(repository, nil, ServiceOptions{}).Update(t.Context(), 1, 3, input); err != nil {
				t.Fatalf("Update = %v", err)
			}
			if got := repository.lastUpdate.Proxy; !reflect.DeepEqual(got, proxy) {
				t.Fatalf("proxy = %v, want %v", got, proxy)
			}
		})
	}
}

func TestRedactedProxyMasksOnlyThePassword(t *testing.T) {
	cases := map[string]string{
		"":                                "",
		"socks5://proxy.example.com:1080": "socks5://proxy.example.com:1080",
		"socks5://bot:s3cret@proxy.example.com:1080": "socks5://bot:xxxxx@proxy.example.com:1080",
		"http://bot@proxy.example.com:3128":          "http://bot@proxy.example.com:3128",
	}
	for raw, want := range cases {
		if got := RedactedProxy(raw); got != want {
			t.Errorf("RedactedProxy(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestButtonsAreOnlyForTelegram(t *testing.T) {
	webhook := validWebhook()
	webhook.TelegramButtons = true
	telegram := validTelegram()
	telegram.TelegramButtons = true
	channels := newMemoryChannels()
	service := NewService(channels, nil, ServiceOptions{})

	_, webhookErr := service.Create(t.Context(), 1, webhook)
	_, telegramErr := service.Create(t.Context(), 1, telegram)

	if invalid, ok := errors.AsType[*ValidationError](webhookErr); !ok || invalid.Message != "buttons can only be set on a Telegram channel" {
		t.Fatalf("webhook Create = %v, want buttons refused", webhookErr)
	}
	if telegramErr != nil || !channels.lastCreate.TelegramButtons {
		t.Fatalf("telegram Create = %v, saved buttons = %v; want them kept", telegramErr, channels.lastCreate.TelegramButtons)
	}
}

func TestCreateAcceptsAThresholdOnlyChannelAtTheBounds(t *testing.T) {
	for _, threshold := range []Threshold{{Count: 1, WindowMinutes: 1}, {Count: MaxThresholdCount, WindowMinutes: MaxThresholdWindowMinutes}} {
		repository := newMemoryChannels()
		input := validWebhook()
		input.NotifyNew = false
		input.Threshold = &threshold

		_, err := NewService(repository, nil, ServiceOptions{}).Create(t.Context(), 1, input)

		if err != nil || repository.lastCreate.Threshold == nil || *repository.lastCreate.Threshold != threshold {
			t.Fatalf("Create(%+v) = %v", threshold, err)
		}
	}
}

func TestSetProjectMuteRulesStoresNormalizedRules(t *testing.T) {
	repository := newMemoryChannels()
	service := NewService(repository, nil, ServiceOptions{})

	saved, err := service.SetProjectMuteRules(t.Context(), 1, []MuteRule{{MuteCulprit, " ^vendor/ "}})

	want := []MuteRule{{MuteCulprit, "^vendor/"}}
	if err != nil || !reflect.DeepEqual(saved, want) || !reflect.DeepEqual(repository.projectMute, want) {
		t.Fatalf("SetProjectMuteRules = %v, %v; stored %v", saved, err, repository.projectMute)
	}
	if _, err := service.SetProjectMuteRules(t.Context(), 1, []MuteRule{{"level", "x"}}); !errors.Is(err, ErrInvalidChannel) {
		t.Fatalf("SetProjectMuteRules(unknown field) = %v, want ErrInvalidChannel", err)
	}
	if !reflect.DeepEqual(repository.projectMute, want) {
		t.Fatalf("a rejected update replaced the stored rules with %v", repository.projectMute)
	}
}

func TestCreateAcceptsAChannelForStatusChangesOrReleasesAlone(t *testing.T) {
	for name, mutate := range map[string]func(*ChannelInput){
		"resolved":   func(i *ChannelInput) { i.NotifyResolved = true },
		"ignored":    func(i *ChannelInput) { i.NotifyIgnored = true },
		"unresolved": func(i *ChannelInput) { i.NotifyUnresolved = true },
		"release":    func(i *ChannelInput) { i.NotifyRelease = true },
	} {
		input := validWebhook()
		input.NotifyNew, input.NotifyRegression = false, false
		mutate(&input)

		if _, err := NewService(newMemoryChannels(), nil, ServiceOptions{}).Create(t.Context(), 1, input); err != nil {
			t.Errorf("%s only: Create = %v", name, err)
		}
	}
}

func TestChannelScope(t *testing.T) {
	cases := map[string]struct {
		projectID    int64
		allProjects  bool
		projects     []string
		wantErr      string
		wantProjects []string
	}{
		"a project channel serves only its project":            {1, false, nil, "", nil},
		"a project channel cannot serve all projects":          {1, true, nil, "only a channel for all projects can serve other projects", nil},
		"a project channel cannot list projects":               {1, false, []string{"shop"}, "only a channel for all projects can serve other projects", nil},
		"an instance channel can serve all projects":           {InstanceScope, true, nil, "", nil},
		"an instance channel lists trimmed, distinct projects": {InstanceScope, false, []string{" shop", "billing", "shop "}, "", []string{"shop", "billing"}},
		"an instance channel must serve some project":          {InstanceScope, false, nil, "choose all projects or at least one project", nil},
		"an instance channel cannot both list and take all":    {InstanceScope, true, []string{"shop"}, "choose either all projects or a list of projects", nil},
		"an instance channel refuses a blank project":          {InstanceScope, false, []string{" "}, "project slugs must not be empty", nil},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			repository := newMemoryChannels()
			input := validWebhook()
			input.AllProjects = tc.allProjects
			input.Projects = tc.projects

			_, err := NewService(repository, nil, ServiceOptions{}).Create(t.Context(), tc.projectID, input)

			if tc.wantErr != "" {
				var invalid *ValidationError
				if !errors.As(err, &invalid) || invalid.Message != tc.wantErr || repository.createCalls != 0 {
					t.Fatalf("Create = %v, want %q and no write", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Create = %v", err)
			}
			if !slices.Equal(repository.lastCreate.Projects, tc.wantProjects) {
				t.Fatalf("stored projects = %v, want %v", repository.lastCreate.Projects, tc.wantProjects)
			}
		})
	}
}

func TestUpdateChecksTheChannelScope(t *testing.T) {
	repository := newMemoryChannels(Channel{ID: 3, Kind: KindWebhook})

	_, err := NewService(repository, nil, ServiceOptions{}).Update(t.Context(), InstanceScope, 3, validWebhook())

	var invalid *ValidationError
	if !errors.As(err, &invalid) || invalid.Message != "choose all projects or at least one project" || repository.lastUpdate != nil {
		t.Fatalf("Update = %v, want a scope error and no write", err)
	}
}

func TestInstanceTestMessageLinksNowhere(t *testing.T) {
	repository := newMemoryChannels(Channel{ID: 3, Kind: KindWebhook, Target: "https://hooks.example/x"})
	transport := &recordingTransport{}

	err := NewService(repository, transport, ServiceOptions{PublicURL: "https://faultline.example/"}).SendTest(t.Context(), InstanceScope, 3, ProjectRef{Name: "Faultline"})

	if err != nil || transport.notification.IssueURL != "" || transport.notification.ProjectName != "Faultline" {
		t.Fatalf("SendTest = %v, sent %+v", err, transport.notification)
	}
}
