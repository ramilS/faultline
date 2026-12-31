package api

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ramilS/faultline/internal/grouping"
	"github.com/ramilS/faultline/internal/inboundfilter"
	"github.com/ramilS/faultline/internal/markdown"
	"github.com/ramilS/faultline/internal/notify"
	"github.com/ramilS/faultline/internal/project"
	"github.com/ramilS/faultline/internal/scrub"
	"github.com/ramilS/faultline/internal/tracker"
)

func addProjectSettingsTool(server *mcp.Server, tools mcpTools) {
	mcp.AddTool(server, &mcp.Tool{
		Name: "get_project_settings",
		Description: "Read every setting of one project, led by what needs attention: DSN keys, allowed domains, rate limit, inbound filters, " +
			"spike protection, grouping rules, data scrubbing, notification channels, mute rules and issue tracker integrations, with the ids the other tools take.",
		Annotations: readOnlyTool(),
	}, tools.getProjectSettings)
}

func addInstanceSettingsTool(server *mcp.Server, tools mcpTools) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_instance_settings",
		Description: "Read the settings for all projects: notification channels and issue tracker integrations that serve several projects, and the data scrubbing rules that apply to every project.",
		Annotations: readOnlyTool(),
	}, tools.getInstanceSettings)
}

type mcpSourceLinks struct {
	Template   string `json:"template,omitempty"`
	StackRoot  string `json:"stack_root,omitempty"`
	SourceRoot string `json:"source_root,omitempty"`
}

type mcpFilterPreset struct {
	ID      string `json:"id"`
	Enabled bool   `json:"enabled"`
	Dropped int64  `json:"dropped"`
}

type mcpFilterRule struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Mode    string `json:"mode"`
	Pattern string `json:"pattern"`
	Dropped int64  `json:"dropped"`
}

type mcpInboundFilters struct {
	Presets []mcpFilterPreset       `json:"presets"`
	Rules   mcpItems[mcpFilterRule] `json:"rules"`
	URL     string                  `json:"url,omitempty"`
}

type mcpSpikeProtection struct {
	Effective       spikeSettingsView `json:"effective"`
	Defaults        spikeSettingsView `json:"defaults"`
	LimitPerHour    int64             `json:"limit_per_hour"`
	BaselinePerHour *int64            `json:"baseline_per_hour,omitempty"`
	EventsLastHour  int64             `json:"events_last_hour"`
	ActiveSpike     *spikeView        `json:"active_spike,omitempty"`
	URL             string            `json:"url,omitempty"`
}

type mcpGroupingRules struct {
	Rules mcpItems[groupingRuleResponse] `json:"rules"`
	URL   string                         `json:"url,omitempty"`
}

type mcpDataScrubbing struct {
	Enabled     bool                 `json:"enabled"`
	ExtraFields mcpItems[string]     `json:"extra_fields"`
	SafeFields  mcpItems[string]     `json:"safe_fields"`
	Rules       mcpItems[scrub.Rule] `json:"rules"`
	URL         string               `json:"url,omitempty"`
}

type mcpNotifications struct {
	Channels         mcpItems[mcpChannel]           `json:"channels"`
	InstanceChannels mcpItems[mcpChannel]           `json:"instance_channels"`
	MuteRules        mcpItems[notificationMuteRule] `json:"mute_rules"`
	URL              string                         `json:"url,omitempty"`
}

type projectSettingsInput struct {
	Project string `json:"project" jsonschema:"project slug from list_projects"`
}

type projectSettingsOutput struct {
	NeedsAttention          []string           `json:"needs_attention"`
	Project                 mcpProject         `json:"project"`
	SourceLinks             mcpSourceLinks     `json:"source_links"`
	AllowedDomains          mcpItems[string]   `json:"allowed_domains"`
	EventRateLimitPerMinute *int               `json:"event_rate_limit_per_minute,omitempty"`
	Keys                    mcpItems[mcpKey]   `json:"active_keys"`
	RevokedKeys             int                `json:"revoked_keys"`
	InboundFilters          mcpInboundFilters  `json:"inbound_filters"`
	SpikeProtection         mcpSpikeProtection `json:"spike_protection"`
	Grouping                mcpGroupingRules   `json:"grouping"`
	DataScrubbing           mcpDataScrubbing   `json:"data_scrubbing"`
	Notifications           mcpNotifications   `json:"notifications"`
	Trackers                *mcpTrackers       `json:"trackers,omitempty"`
	URL                     string             `json:"url,omitempty"`
	KeysURL                 string             `json:"keys_url,omitempty"`
	LimitsURL               string             `json:"limits_url,omitempty"`
}

func (t mcpTools) getProjectSettings(ctx context.Context, _ *mcp.CallToolRequest, input projectSettingsInput) (*mcp.CallToolResult, projectSettingsOutput, error) {
	current, err := t.findProject(ctx, input.Project)
	if err != nil {
		return mcpRefusal[projectSettingsOutput](err)
	}
	output, err := t.projectSettings(ctx, current)
	if err != nil {
		return mcpRefusal[projectSettingsOutput](t.settingsError("read project settings", err))
	}
	return mcpText(output.text()), output, nil
}

func (t mcpTools) projectSettings(ctx context.Context, current project.Project) (projectSettingsOutput, error) {
	links := t.links()
	output := projectSettingsOutput{
		Project:                 mcpProject{Slug: current.Slug, Name: current.Name, Platform: current.Platform},
		SourceLinks:             mcpSourceLinks(current.SourceLinks),
		AllowedDomains:          wholeList(current.AllowedDomains),
		EventRateLimitPerMinute: current.EventRateLimitPerMinute,
		URL:                     links.settings(current.Slug, pageGeneral),
		KeysURL:                 links.settings(current.Slug, pageKeys),
	}
	dependencies := t.handler.dependencies
	keys, err := dependencies.Projects.ListKeys(ctx, t.caller.scope, current.Slug)
	if err != nil {
		return projectSettingsOutput{}, err
	}
	active := slices.DeleteFunc(slices.Clone(keys), func(key project.Key) bool { return key.RevokedAt != nil })
	output.Keys = wholeMapped(active, links.key)
	output.RevokedKeys = len(keys) - len(active)

	filters, err := dependencies.InboundFilters.Get(ctx, current.ID)
	if err != nil {
		return projectSettingsOutput{}, err
	}
	filtersURL := links.settings(current.Slug, pageFilters)
	output.LimitsURL = filtersURL
	output.InboundFilters = toMCPInboundFilters(filters, filtersURL)

	status, err := dependencies.SpikeProtection.Get(ctx, current.ID)
	if err != nil {
		return projectSettingsOutput{}, err
	}
	output.SpikeProtection = toMCPSpikeProtection(toSpikeProtectionView(status), filtersURL)

	rules, err := dependencies.GroupingRules.ListRules(ctx, current.Slug)
	if err != nil {
		return projectSettingsOutput{}, err
	}
	output.Grouping = mcpGroupingRules{Rules: wholeMapped(rules, toGroupingRuleResponse), URL: links.settings(current.Slug, pageGrouping)}

	scrubbing, err := dependencies.DataScrubbing.Get(ctx, current.ID)
	if err != nil {
		return projectSettingsOutput{}, err
	}
	output.DataScrubbing = mcpDataScrubbing{
		Enabled: scrubbing.Enabled, ExtraFields: wholeList(scrubbing.ExtraFields), SafeFields: wholeList(scrubbing.SafeFields),
		Rules: wholeList(scrubbing.Rules), URL: links.settings(current.Slug, pageDataScrubbing),
	}

	channels, err := t.projectNotifications(ctx, current)
	if err != nil {
		return projectSettingsOutput{}, err
	}
	output.Notifications = channels

	if dependencies.Trackers != nil {
		trackers, err := t.projectTrackers(ctx, current)
		if err != nil {
			return projectSettingsOutput{}, err
		}
		output.Trackers = &trackers
	}
	output.NeedsAttention = output.attention()
	return output, nil
}

func (t mcpTools) projectNotifications(ctx context.Context, current project.Project) (mcpNotifications, error) {
	own, err := t.channelViews(ctx, current.ID)
	if err != nil {
		return mcpNotifications{}, err
	}
	service := t.handler.dependencies.Notifications
	instance, err := service.List(ctx, notify.InstanceScope)
	if err != nil {
		return mcpNotifications{}, err
	}
	serving := make([]mcpChannel, 0, len(instance))
	for _, channel := range instance {
		if !channel.AllProjects && !slices.Contains(channel.Projects, current.Slug) {
			continue
		}
		lastError, err := t.channelLastError(ctx, notify.InstanceScope, channel)
		if err != nil {
			return mcpNotifications{}, err
		}
		serving = append(serving, toMCPChannel(channel, lastError))
	}
	muted, err := service.ProjectMuteRules(ctx, current.ID)
	if err != nil {
		return mcpNotifications{}, err
	}
	return mcpNotifications{
		Channels: wholeList(own), InstanceChannels: wholeList(serving), MuteRules: wholeList(toMuteRules(muted)),
		URL: t.links().settings(current.Slug, pageNotifications),
	}, nil
}

func toMCPInboundFilters(overview inboundfilter.Overview, link string) mcpInboundFilters {
	view := toInboundFiltersView(overview)
	presets := make([]mcpFilterPreset, 0, len(view.Presets))
	for _, preset := range view.Presets {
		presets = append(presets, mcpFilterPreset{ID: string(preset.ID), Enabled: preset.Enabled, Dropped: preset.Dropped})
	}
	return mcpInboundFilters{
		Presets: presets,
		Rules: wholeMapped(view.Rules, func(rule inboundFilterRuleView) mcpFilterRule {
			return mcpFilterRule{ID: rule.ID, Kind: string(rule.Kind), Mode: string(rule.Mode), Pattern: rule.Pattern, Dropped: rule.Dropped}
		}),
		URL: link,
	}
}

func toMCPSpikeProtection(view spikeProtectionView, link string) mcpSpikeProtection {
	protection := mcpSpikeProtection{
		Effective: view.Effective, Defaults: view.Defaults, LimitPerHour: view.LimitPerHour,
		BaselinePerHour: view.BaselinePerHour, EventsLastHour: view.EventsLastHour, URL: link,
	}
	if index := slices.IndexFunc(view.Spikes, func(spike spikeView) bool { return spike.Active }); index >= 0 {
		protection.ActiveSpike = &view.Spikes[index]
	}
	return protection
}

func (o projectSettingsOutput) attention() []string {
	problems := []string{}
	if o.Keys.Total == 0 {
		problems = append(problems, "No active DSN key: the project cannot receive events. Create one with manage_dsn_key.")
	}
	if active := o.SpikeProtection.ActiveSpike; active != nil {
		problems = append(problems, fmt.Sprintf("Spike protection has been dropping events since %s: %d dropped above %d per hour.",
			active.StartedAt.UTC().Format(time.RFC3339), active.Dropped, active.LimitPerHour))
	}
	if !o.DataScrubbing.Enabled {
		problems = append(problems, scrubbingOffNote)
	}
	serving := slices.Concat(o.Notifications.Channels.Items, o.Notifications.InstanceChannels.Items)
	problems = append(problems, failingChannels(serving)...)
	if !slices.ContainsFunc(serving, func(channel mcpChannel) bool { return channel.Enabled }) {
		problems = append(problems, "No notification channel is on, so nobody is told about new issues.")
	}
	return problems
}

func failingChannels(channels []mcpChannel) []string {
	var problems []string
	for _, channel := range channels {
		if channel.Failing {
			problems = append(problems, fmt.Sprintf("Channel %s (id %d) is failing, last on %s: %s",
				markdown.Inline(channel.Name), channel.ID, dateText(*channel.LastErrorAt), channel.LastError))
		}
	}
	return problems
}

func dateText(at time.Time) string { return at.UTC().Format("2 Jan 2006") }

func attentionText(problems []string) string {
	if len(problems) == 0 {
		return "Nothing needs attention."
	}
	return "Needs attention:\n" + bulletList(problems)
}

func settingsSection(title, link string, lines ...string) string {
	section := "## " + title + "\n"
	if text := bulletList(lines); text != "" {
		section += text + "\n"
	}
	if link != "" {
		section += link + "\n"
	}
	return section
}

func itemLines[T any](items mcpItems[T], none string, render func(T) string) []string {
	if items.Total == 0 {
		return []string{none}
	}
	lines := make([]string, 0, len(items.Items)+1)
	for _, item := range items.Items {
		lines = append(lines, render(item))
	}
	if more := items.more(); more != "" {
		lines = append(lines, more)
	}
	return lines
}

func (o projectSettingsOutput) text() string {
	keys := itemLines(o.Keys, "no active DSN key", func(key mcpKey) string {
		address := key.DSN
		if address == "" {
			address = "public key " + key.PublicKey
		}
		return fmt.Sprintf("key %d: %s, %d requests per second, burst %d", key.ID, markdown.Inline(address), key.RateLimitRPS, key.RateLimitBurst)
	})
	keys = append(keys, fmt.Sprintf("revoked keys: %d", o.RevokedKeys))
	sourceLinks := "source links: off"
	if o.SourceLinks.Template != "" {
		sourceLinks = "source links: " + markdown.Inline(o.SourceLinks.Template)
	}
	notifications := itemLines(o.Notifications.Channels, "no channel of its own", mcpChannel.text)
	if o.Notifications.InstanceChannels.Total > 0 {
		notifications = append(notifications, itemLines(o.Notifications.InstanceChannels, "", func(channel mcpChannel) string {
			return "channel for all projects " + channel.text()
		})...)
	}
	notifications = append(notifications, itemLines(o.Notifications.MuteRules, "no mute rules", func(rule notificationMuteRule) string {
		return "muted: " + rule.Field + " ~ " + markdown.Inline(rule.Pattern)
	})...)
	sections := []string{
		"# " + o.Project.Name + "\n",
		attentionText(o.NeedsAttention) + "\n",
		settingsSection("General", o.URL, "slug: "+markdown.Inline(o.Project.Slug), "platform: "+o.Project.Platform, sourceLinks),
		settingsSection("DSN keys", o.KeysURL, keys...),
		settingsSection("Limits", o.LimitsURL,
			"allowed domains: "+inlineList(o.AllowedDomains, "every origin"),
			"event rate limit per minute: "+rateLimitText(o.EventRateLimitPerMinute)),
		settingsSection("Spike protection", o.SpikeProtection.URL, o.SpikeProtection.lines()...),
		settingsSection("Inbound filters", o.InboundFilters.URL, o.InboundFilters.lines()...),
		settingsSection("Grouping rules", o.Grouping.URL, itemLines(o.Grouping.Rules, "none", func(rule groupingRuleResponse) string {
			return fmt.Sprintf("%d. %s", rule.Position, markdown.Inline(groupingRuleName(grouping.Rule{ID: rule.ID, Matcher: rule.Matcher, Template: rule.Template})))
		})...),
		settingsSection("Data scrubbing", o.DataScrubbing.URL, o.DataScrubbing.lines()...),
		settingsSection("Notifications", o.Notifications.URL, notifications...),
	}
	if o.Trackers != nil {
		sections = append(sections, settingsSection("Issue trackers", o.Trackers.URL, o.Trackers.lines()...))
	}
	return strings.Join(sections, "\n")
}

func (s mcpSpikeProtection) lines() []string {
	baseline := "unknown yet"
	if s.BaselinePerHour != nil {
		baseline = fmt.Sprintf("%d events per hour", *s.BaselinePerHour)
	}
	return []string{
		fmt.Sprintf("%s, %d times the usual rate, at least %d events per hour", onOff(s.Effective.Enabled), s.Effective.Multiplier, s.Effective.FloorPerHour),
		fmt.Sprintf("usual rate: %s; limit now: %d per hour; last hour: %d", baseline, s.LimitPerHour, s.EventsLastHour),
	}
}

func (f mcpInboundFilters) lines() []string {
	lines := make([]string, 0, len(f.Presets)+len(f.Rules.Items)+1)
	for _, preset := range f.Presets {
		lines = append(lines, fmt.Sprintf("preset %s: %s, dropped %d", preset.ID, onOff(preset.Enabled), preset.Dropped))
	}
	return append(lines, itemLines(f.Rules, "no rules of its own", func(rule mcpFilterRule) string {
		return fmt.Sprintf("rule %s: %s %s %s, dropped %d", rule.ID, rule.Kind, rule.Mode, markdown.Inline(rule.Pattern), rule.Dropped)
	})...)
}

func (s mcpDataScrubbing) lines() []string {
	lines := []string{
		onOff(s.Enabled),
		"extra fields: " + inlineList(s.ExtraFields, noValue),
		"fields exempted in the dashboard: " + inlineList(s.SafeFields, noValue),
	}
	return append(lines, scrubRuleLines(s.Rules)...)
}

func scrubRuleLines(rules mcpItems[scrub.Rule]) []string {
	return itemLines(rules, "no rules", func(rule scrub.Rule) string {
		return "rule " + markdown.Inline(scrubRuleNames([]scrub.Rule{rule})[0])
	})
}

type instanceSettingsInput struct{}

type instanceSettingsOutput struct {
	NeedsAttention   []string              `json:"needs_attention"`
	Channels         mcpItems[mcpChannel]  `json:"channels"`
	ChannelsURL      string                `json:"channels_url,omitempty"`
	ScrubbingRules   mcpItems[scrub.Rule]  `json:"scrubbing_rules"`
	DataScrubbingURL string                `json:"data_scrubbing_url,omitempty"`
	Trackers         *mcpItems[mcpTracker] `json:"trackers,omitempty"`
	TrackersURL      string                `json:"trackers_url,omitempty"`
}

func (t mcpTools) getInstanceSettings(ctx context.Context, _ *mcp.CallToolRequest, _ instanceSettingsInput) (*mcp.CallToolResult, instanceSettingsOutput, error) {
	const operation = "read instance settings"
	channels, err := t.channelViews(ctx, notify.InstanceScope)
	if err != nil {
		return mcpRefusal[instanceSettingsOutput](t.settingsError(operation, err))
	}
	rules, err := t.handler.dependencies.GlobalDataScrubbing.GetGlobal(ctx)
	if err != nil {
		return mcpRefusal[instanceSettingsOutput](t.settingsError(operation, err))
	}
	links := t.links()
	output := instanceSettingsOutput{
		NeedsAttention: append([]string{}, failingChannels(channels)...),
		Channels:       wholeList(channels), ChannelsURL: links.settings("", pageNotifications),
		ScrubbingRules: wholeList(rules), DataScrubbingURL: links.settings("", pageDataScrubbing),
	}
	sections := []string{
		"# Instance settings\n",
		attentionText(output.NeedsAttention) + "\n",
		settingsSection("Notification channels", output.ChannelsURL, itemLines(output.Channels, "none", mcpChannel.text)...),
		settingsSection("Data scrubbing rules for every project", output.DataScrubbingURL, scrubRuleLines(output.ScrubbingRules)...),
	}
	if t.handler.dependencies.Trackers != nil {
		trackers, err := t.trackerViews(ctx, tracker.InstanceScope)
		if err != nil {
			return mcpRefusal[instanceSettingsOutput](t.settingsError(operation, err))
		}
		output.Trackers, output.TrackersURL = new(wholeList(trackers)), links.settings("", pageTrackers)
		sections = append(sections, settingsSection("Issue trackers", output.TrackersURL, itemLines(*output.Trackers, "none", mcpTracker.text)...))
	}
	return mcpText(strings.Join(sections, "\n")), output, nil
}
