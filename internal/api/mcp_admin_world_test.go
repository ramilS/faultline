package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/api"
	"github.com/ramilS/faultline/internal/apitoken"
	"github.com/ramilS/faultline/internal/auth"
	"github.com/ramilS/faultline/internal/grouping"
	"github.com/ramilS/faultline/internal/inboundfilter"
	"github.com/ramilS/faultline/internal/notify"
	"github.com/ramilS/faultline/internal/outbound"
	"github.com/ramilS/faultline/internal/project"
	"github.com/ramilS/faultline/internal/scrub"
	"github.com/ramilS/faultline/internal/spike"
	"github.com/ramilS/faultline/internal/tracker"
)

const (
	webProjectID  int64 = 7
	slackURL            = "https://hooks.slack.com/services/T000/B000/slacksecretXYZ9"
	slackMasked         = "https://hooks.slack.com/…XYZ9"
	dashboardURL        = "https://faultline.example"
	storedBotKey        = "123456789:AAstoredstoredstoredstoredstoredstored"
	filterRuleID        = "00000000000000aa"
	groupingRule  int64 = 31
	webChannelID  int64 = 11
	instChannelID int64 = 12
	webTrackerID  int64 = 51
	instTrackerID int64 = 52

	storedTrackerToken = "ghp_storedtrackertoken"
	storedHeaderValue  = "stored-header-value"
	customTrackerURL   = "https://tracker.example/in/trackersecretWXY8"
	customTrackerShown = "https://tracker.example/…WXY8"
)

// adminWorld keeps one project's settings in memory behind the real services,
// so a tool test exercises their validation.
type adminWorld struct {
	project   project.Project
	keys      []project.Key
	keyErr    error
	filters   inboundfilter.Config
	override  spike.Override
	spikes    []spike.Record
	spikeErr  error
	rules     []grouping.Rule
	scrubbing scrub.Config
	global    []scrub.Rule
	channels  []notify.Channel
	secrets   map[int64]string
	muted     []notify.MuteRule
	trackers  []tracker.Integration
	saved     map[int64]tracker.Destination

	withoutTrackers bool

	attempts  map[int64][]notify.Attempt
	sendErr   error
	logErr    error
	sent      []notify.Destination
	publicURL string
	role      auth.Role
	mutex     sync.Mutex
	reported  []error
	audited   []string
}

func newAdminWorld() *adminWorld {
	return &adminWorld{
		project:   project.Project{ID: webProjectID, Slug: "web", Name: "Web", Platform: "javascript", AllowedDomains: []string{"a.example"}},
		keys:      []project.Key{{ID: 21, ProjectID: webProjectID, PublicKey: "aaaa1111bbbb", RateLimitRPS: 200, RateLimitBurst: 1000}},
		filters:   inboundfilter.Config{Rules: []inboundfilter.Rule{{ID: filterRuleID, Kind: "message", Mode: "glob", Pattern: "boom*"}}},
		rules:     []grouping.Rule{{ID: groupingRule, ProjectID: webProjectID, Position: 1, Matcher: "message:a*", Template: "a"}},
		scrubbing: scrub.DefaultConfig(),
		channels: []notify.Channel{
			{ID: webChannelID, ProjectID: webProjectID, Name: "Alerts", Kind: notify.KindSlack, Target: slackURL, Enabled: true, NotifyNew: true, MinLevel: "error"},
			{ID: instChannelID, Name: "Ops", Kind: notify.KindTelegram, Target: "-100200300", HasSecret: true, Enabled: true, NotifyNew: true, MinLevel: "error", AllProjects: true},
		},
		secrets:  map[int64]string{instChannelID: storedBotKey},
		attempts: map[int64][]notify.Attempt{},
		trackers: []tracker.Integration{
			{ID: webTrackerID, ProjectID: webProjectID, Name: "Board", Kind: tracker.KindGitHub, Target: "https://api.github.com", HasSecret: true, Enabled: true, Settings: tracker.Settings{Repository: "acme/shop", Labels: []string{"bug"}}},
			{ID: instTrackerID, Name: "Shared", Kind: tracker.KindHTTP, Target: customTrackerURL, HasSecret: true, HeaderNames: []string{"X-Key"}, Enabled: true, AllProjects: true, Settings: tracker.Settings{Method: "POST", IDPointer: "/id", URLPointer: "/url"}},
		},
		saved: map[int64]tracker.Destination{
			webTrackerID:  {Secret: storedTrackerToken},
			instTrackerID: {Secret: storedTrackerToken, Headers: []outbound.Header{{Name: "X-Key", Value: storedHeaderValue}}},
		},
		publicURL: dashboardURL,
		role:      auth.RoleOwner,
	}
}

func applyEdit[T any](stored *T, edit func(T) (T, error)) (before, after T, err error) {
	before = *stored
	if after, err = edit(before); err != nil {
		var none T
		return none, none, err
	}
	*stored = after
	return before, after, nil
}

type worldProjects struct {
	project.ProjectRepository
	*adminWorld
}

func (w worldProjects) FindBySlug(_ context.Context, _ access.Scope, slug string) (project.Project, error) {
	if slug != w.project.Slug {
		return project.Project{}, project.ErrNotFound
	}
	return w.project, nil
}

func (w worldProjects) Create(_ context.Context, input project.CreateProject) (project.Project, error) {
	if input.Slug == w.project.Slug {
		return project.Project{}, project.ErrConflict
	}
	return project.Project{ID: 8, Slug: input.Slug, Name: input.Name, Platform: input.Platform}, nil
}

func (w worldProjects) Edit(_ context.Context, slug string, edit func(project.Project) (project.Project, error)) (before, after project.Project, err error) {
	if slug != w.project.Slug {
		return project.Project{}, project.Project{}, project.ErrNotFound
	}
	return applyEdit(&w.project, edit)
}

type worldKeys struct{ *adminWorld }

func (w worldKeys) Create(_ context.Context, input project.CreateKey) (project.Key, error) {
	if w.keyErr != nil {
		return project.Key{}, w.keyErr
	}
	key := project.Key{ID: 22, ProjectID: input.ProjectID, PublicKey: "cccc2222dddd", RateLimitRPS: input.RateLimitRPS, RateLimitBurst: input.RateLimitBurst}
	w.keys = append(w.keys, key)
	return key, nil
}

func (w worldKeys) ListByProjectSlug(context.Context, access.Scope, string) ([]project.Key, error) {
	return slices.Clone(w.keys), nil
}

func (w worldKeys) Revoke(_ context.Context, _ access.Scope, _ string, keyID int64) error {
	for index := range w.keys {
		if w.keys[index].ID == keyID {
			w.keys[index].RevokedAt = new(time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC))
			return nil
		}
	}
	return project.ErrNotFound
}

type worldFilters struct {
	inboundfilter.Repository
	*adminWorld
}

func (w worldFilters) Get(context.Context, int64) (inboundfilter.Config, error) {
	return w.filters, nil
}

func (w worldFilters) Drops(context.Context, int64) (map[string]inboundfilter.DropStat, error) {
	return map[string]inboundfilter.DropStat{inboundfilter.RuleKey(filterRuleID): {Dropped: 42}}, nil
}

func (w worldFilters) Edit(_ context.Context, _ int64, edit func(inboundfilter.Config) (inboundfilter.Config, error)) (before, after inboundfilter.Config, err error) {
	return applyEdit(&w.filters, edit)
}

type worldSpikes struct {
	spike.Repository
	*adminWorld
}

func (w worldSpikes) Override(context.Context, int64) (spike.Override, error) {
	return w.override, w.spikeErr
}

func (w worldSpikes) Spikes(context.Context, int64) ([]spike.Record, error) { return w.spikes, nil }

func (worldSpikes) Window(context.Context, []int64, time.Time) (map[int64]int64, error) {
	return nil, nil
}

func (worldSpikes) History(context.Context, []int64, time.Time, time.Time) (map[int64]spike.History, error) {
	return nil, nil
}

func (w worldSpikes) EditOverride(_ context.Context, _ int64, edit func(spike.Override) (spike.Override, error)) (spike.Override, error) {
	before, _, err := applyEdit(&w.override, edit)
	return before, err
}

type worldGrouping struct {
	grouping.RuleRepository
	*adminWorld
}

func (w worldGrouping) ListByProjectSlug(context.Context, string) ([]grouping.Rule, error) {
	return slices.Clone(w.rules), nil
}

func (w worldGrouping) ListByProjectID(context.Context, int64) ([]grouping.Rule, error) {
	return slices.Clone(w.rules), nil
}

func (w worldGrouping) Create(_ context.Context, projectID int64, matcher, template string) (grouping.Rule, error) {
	rule := grouping.Rule{ID: 32, ProjectID: projectID, Position: len(w.rules) + 1, Matcher: matcher, Template: template}
	w.rules = append(w.rules, rule)
	return rule, nil
}

func (w worldGrouping) Edit(_ context.Context, _, ruleID int64, edit func(grouping.Rule) (grouping.Rule, error)) (before, after grouping.Rule, err error) {
	for index := range w.rules {
		if w.rules[index].ID == ruleID {
			return applyEdit(&w.rules[index], edit)
		}
	}
	return grouping.Rule{}, grouping.Rule{}, grouping.ErrRuleNotFound
}

func (w worldGrouping) Move(_ context.Context, _, ruleID int64, direction grouping.MoveDirection) (before, after grouping.Rule, err error) {
	index := slices.IndexFunc(w.rules, func(rule grouping.Rule) bool { return rule.ID == ruleID })
	if index < 0 {
		return grouping.Rule{}, grouping.Rule{}, grouping.ErrRuleNotFound
	}
	before, after = w.rules[index], w.rules[index]
	neighbour := index - 1
	if direction == grouping.MoveDown {
		neighbour = index + 1
	}
	if neighbour >= 0 && neighbour < len(w.rules) {
		after.Position = w.rules[neighbour].Position
	}
	return before, after, nil
}

func (w worldGrouping) Delete(_ context.Context, _, ruleID int64) error {
	w.rules = slices.DeleteFunc(w.rules, func(rule grouping.Rule) bool { return rule.ID == ruleID })
	return nil
}

type worldScrubbing struct {
	scrub.Repository
	*adminWorld
}

func (w worldScrubbing) Get(context.Context, int64) (scrub.Config, error)  { return w.scrubbing, nil }
func (w worldScrubbing) GlobalRules(context.Context) ([]scrub.Rule, error) { return w.global, nil }
func (w worldScrubbing) StoresUserIP(context.Context, int64) (bool, error) { return false, nil }
func (w worldScrubbing) HasEvents(context.Context, int64) (bool, error)    { return true, nil }

func (w worldScrubbing) Edit(_ context.Context, _ int64, edit func(scrub.Config) (scrub.Config, error)) (before, after scrub.Config, err error) {
	return applyEdit(&w.scrubbing, edit)
}

func (w worldScrubbing) EditGlobalRules(_ context.Context, edit func([]scrub.Rule) ([]scrub.Rule, error)) (before, after []scrub.Rule, err error) {
	return applyEdit(&w.global, edit)
}

type worldChannels struct {
	notify.ChannelRepository
	*adminWorld
}

func (w worldChannels) List(_ context.Context, projectID int64) ([]notify.Channel, error) {
	var listed []notify.Channel
	for _, channel := range w.channels {
		if channel.ProjectID == projectID {
			listed = append(listed, channel)
		}
	}
	return listed, nil
}

func (w worldChannels) find(projectID, channelID int64) int {
	return slices.IndexFunc(w.channels, func(channel notify.Channel) bool { return channel.ID == channelID && channel.ProjectID == projectID })
}

func (w worldChannels) Get(_ context.Context, projectID, channelID int64) (notify.Channel, notify.Destination, error) {
	index := w.find(projectID, channelID)
	if index < 0 {
		return notify.Channel{}, notify.Destination{}, notify.ErrChannelNotFound
	}
	channel := w.channels[index]
	return channel, notify.Destination{Kind: channel.Kind, Target: channel.Target, Secret: w.secrets[channelID]}, nil
}

func channelFrom(id, projectID int64, input notify.ChannelInput) notify.Channel {
	channel := notify.Channel{
		ID: id, ProjectID: projectID, Name: input.Name, Kind: input.Kind, Target: input.Target, HasSecret: input.Secret != nil && *input.Secret != "",
		BodyTemplate: input.BodyTemplate, Settings: input.Settings, Enabled: input.Enabled, NotifyNew: input.NotifyNew,
		NotifyRegression: input.NotifyRegression, NotifyRelease: input.NotifyRelease, NotifySpike: input.NotifySpike, Threshold: input.Threshold, Environments: input.Environments,
		MinLevel: input.MinLevel, MuteRules: input.MuteRules, TagFilters: input.TagFilters, AllProjects: input.AllProjects, Projects: input.Projects,
	}
	if input.Proxy != nil {
		channel.Proxy = notify.RedactedProxy(*input.Proxy)
	}
	for _, header := range input.Headers {
		channel.HeaderNames = append(channel.HeaderNames, header.Name)
	}
	return channel
}

func (w worldChannels) Create(_ context.Context, projectID int64, input notify.ChannelInput) (notify.Channel, error) {
	channel := channelFrom(13, projectID, input)
	w.channels = append(w.channels, channel)
	return channel, nil
}

func (w worldChannels) Edit(ctx context.Context, projectID, channelID int64, edit func(notify.Channel, notify.Destination) (*notify.ChannelInput, error)) (before, after notify.Channel, err error) {
	before, destination, err := w.Get(ctx, projectID, channelID)
	if err != nil {
		return notify.Channel{}, notify.Channel{}, err
	}
	input, err := edit(before, destination)
	if err != nil {
		return notify.Channel{}, notify.Channel{}, err
	}
	if input == nil {
		return before, before, nil
	}
	after = channelFrom(channelID, projectID, *input)
	w.channels[w.find(projectID, channelID)] = after
	return before, after, nil
}

func (w worldChannels) Delete(_ context.Context, projectID, channelID int64) error {
	index := w.find(projectID, channelID)
	if index < 0 {
		return notify.ErrChannelNotFound
	}
	w.channels = slices.Delete(w.channels, index, index+1)
	return nil
}

func (w worldChannels) RecordAttempt(context.Context, notify.Attempt) error { return w.logErr }

func (w worldChannels) Attempts(_ context.Context, projectID, channelID int64) ([]notify.Attempt, error) {
	if w.find(projectID, channelID) < 0 {
		return nil, notify.ErrChannelNotFound
	}
	return w.attempts[channelID], nil
}

func (w worldChannels) ProjectMuteRules(context.Context, int64) ([]notify.MuteRule, error) {
	return w.muted, nil
}

func (w worldChannels) EditProjectMuteRules(_ context.Context, _ int64, edit func([]notify.MuteRule) ([]notify.MuteRule, error)) (before, after []notify.MuteRule, err error) {
	return applyEdit(&w.muted, edit)
}

func (w *adminWorld) Send(_ context.Context, destination notify.Destination, _ notify.Notification, _ int64) (notify.Reply, error) {
	w.sent = append(w.sent, destination)
	return notify.Reply{}, w.sendErr
}

type worldTrackers struct{ *adminWorld }

func (w worldTrackers) List(_ context.Context, projectID int64) ([]tracker.Integration, error) {
	var listed []tracker.Integration
	for _, integration := range w.trackers {
		if integration.ProjectID == projectID {
			listed = append(listed, integration)
		}
	}
	return listed, nil
}

func (w worldTrackers) find(projectID, integrationID int64) int {
	return slices.IndexFunc(w.trackers, func(integration tracker.Integration) bool {
		return integration.ID == integrationID && integration.ProjectID == projectID
	})
}

func (w worldTrackers) Get(_ context.Context, projectID, integrationID int64) (tracker.Integration, tracker.Destination, error) {
	index := w.find(projectID, integrationID)
	if index < 0 {
		return tracker.Integration{}, tracker.Destination{}, tracker.ErrIntegrationNotFound
	}
	integration, destination := w.trackers[index], w.saved[integrationID]
	destination.Kind, destination.Target = integration.Kind, integration.Target
	destination.BodyTemplate, destination.Settings = integration.BodyTemplate, integration.Settings
	return integration, destination, nil
}

func (w worldTrackers) store(id, projectID int64, input tracker.IntegrationInput) tracker.Integration {
	destination := w.saved[id]
	if input.Secret != nil {
		destination.Secret = *input.Secret
	}
	if input.Headers != nil {
		destination.Headers = nil
		for _, header := range input.Headers {
			destination.Headers = append(destination.Headers, outbound.Header{Name: header.Name, Value: *header.Value})
		}
	}
	w.saved[id] = destination
	stored := tracker.Integration{
		ID: id, ProjectID: projectID, Name: input.Name, Kind: input.Kind, Target: input.Target, HasSecret: destination.Secret != "",
		BodyTemplate: input.BodyTemplate, Settings: input.Settings, Enabled: input.Enabled, AllProjects: input.AllProjects, Projects: input.Projects,
	}
	for _, header := range destination.Headers {
		stored.HeaderNames = append(stored.HeaderNames, header.Name)
	}
	return stored
}

func (w worldTrackers) Create(_ context.Context, projectID int64, input tracker.IntegrationInput) (tracker.Integration, error) {
	for _, integration := range w.trackers {
		if integration.ProjectID == projectID && integration.Name == input.Name {
			return tracker.Integration{}, tracker.ErrDuplicateIntegration
		}
	}
	created := w.store(53, projectID, input)
	w.trackers = append(w.trackers, created)
	return created, nil
}

func (w worldTrackers) Edit(ctx context.Context, projectID, integrationID int64, edit func(tracker.Integration, tracker.Destination) (*tracker.IntegrationInput, error)) (before, after tracker.Integration, err error) {
	before, destination, err := w.Get(ctx, projectID, integrationID)
	if err != nil {
		return tracker.Integration{}, tracker.Integration{}, err
	}
	input, err := edit(before, destination)
	if err != nil {
		return tracker.Integration{}, tracker.Integration{}, err
	}
	if input == nil {
		return before, before, nil
	}
	after = w.store(integrationID, projectID, *input)
	w.trackers[w.find(projectID, integrationID)] = after
	return before, after, nil
}

func (w worldTrackers) Delete(_ context.Context, projectID, integrationID int64) error {
	index := w.find(projectID, integrationID)
	if index < 0 {
		return tracker.ErrIntegrationNotFound
	}
	w.trackers = slices.Delete(w.trackers, index, index+1)
	return nil
}

func (w *adminWorld) connect(t *testing.T) *mcp.ClientSession {
	t.Helper()
	scrubbing := scrub.NewService(worldScrubbing{adminWorld: w})
	var trackers api.TrackerService
	if !w.withoutTrackers {
		trackers = tracker.NewService(worldTrackers{w}, nil, tracker.NewHTTPProvider(nil), tracker.Options{PublicURL: w.publicURL})
	}
	server := httptest.NewServer(api.NewMCPHandler(api.MCPDependencies{
		Tokens:              &scopedAPITokens{access: apitoken.Access{TokenID: 41, User: auth.User{ID: 3, Role: w.role}, Scope: apitoken.ScopeAdmin}},
		Scopes:              allowAllScopes{},
		Projects:            project.NewService(worldProjects{adminWorld: w}, worldKeys{w}),
		InboundFilters:      inboundfilter.NewService(worldFilters{adminWorld: w}),
		SpikeProtection:     spike.NewService(worldSpikes{adminWorld: w}, spike.Settings{Enabled: true, Multiplier: 10, FloorPerHour: 1000}, time.Now),
		GroupingRules:       grouping.NewRuleService(worldGrouping{adminWorld: w}),
		DataScrubbing:       scrubbing,
		GlobalDataScrubbing: scrubbing,
		Notifications:       notify.NewService(worldChannels{adminWorld: w}, w, notify.ServiceOptions{}),
		Trackers:            trackers,
		PublicURL:           w.publicURL,
	}, api.Options{
		ReportError: func(err error) {
			w.mutex.Lock()
			defer w.mutex.Unlock()
			w.reported = append(w.reported, err)
		},
		Audit: func(line string) {
			w.mutex.Lock()
			defer w.mutex.Unlock()
			w.audited = append(w.audited, line)
		},
	}))
	t.Cleanup(server.Close)
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(t.Context(), &mcp.StreamableClientTransport{
		Endpoint: server.URL, HTTPClient: &http.Client{Transport: bearer("fl_pat_x")}, MaxRetries: -1,
	}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

type toolAnswer struct {
	text       string
	isError    bool
	structured string
}

func (a toolAnswer) everything() string { return a.text + "\n" + a.structured }

func callAdmin(t *testing.T, session *mcp.ClientSession, tool, arguments string) toolAnswer {
	t.Helper()
	result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: json.RawMessage(arguments)})
	if err != nil {
		t.Fatalf("call %s: %v", tool, err)
	}
	if len(result.Content) != 1 {
		t.Fatalf("%s content = %d blocks, want 1", tool, len(result.Content))
	}
	text, ok := result.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("%s content = %T, want text", tool, result.Content[0])
	}
	structured := ""
	if result.StructuredContent != nil {
		encoded, err := json.Marshal(result.StructuredContent)
		if err != nil {
			t.Fatalf("encode %s structured content: %v", tool, err)
		}
		structured = string(encoded)
	}
	return toolAnswer{text: text.Text, isError: result.IsError, structured: structured}
}

func (a toolAnswer) decode(t *testing.T, into any) {
	t.Helper()
	if a.isError {
		t.Fatalf("tool refused: %s", a.text)
	}
	if err := json.Unmarshal([]byte(a.structured), into); err != nil {
		t.Fatalf("structured content %s: %v", a.structured, err)
	}
}

func assertContains(t *testing.T, text string, wanted ...string) {
	t.Helper()
	for _, want := range wanted {
		if !strings.Contains(text, want) {
			t.Errorf("answer lacks %q:\n%s", want, text)
		}
	}
}

func assertHides(t *testing.T, text string, hidden ...string) {
	t.Helper()
	for _, secret := range hidden {
		if strings.Contains(text, secret) {
			t.Errorf("answer shows %q:\n%s", secret, text)
		}
	}
}

var errStorageDown = errors.New("connection reset")
