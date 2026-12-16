package notify

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/ramilS/faultline/internal/listedit"
)

const (
	defaultMinLevel   = levelError
	defaultZulipTopic = "Faultline"
)

type ChannelEdit struct {
	Kind               Kind
	Name               *string
	Target             *string
	Secret             *string
	Proxy              *string
	BodyTemplate       *string
	SetHeaders         []Header
	RemoveHeaders      []string
	BotEmail           *string
	Stream             *string
	Topic              *string
	Enabled            *bool
	NotifyNew          *bool
	NotifyRegression   *bool
	NotifyResolved     *bool
	NotifyIgnored      *bool
	NotifyUnresolved   *bool
	NotifyRelease      *bool
	NotifySpike        *bool
	Threshold          *ThresholdEdit
	AddEnvironments    []string
	RemoveEnvironments []string
	MinLevel           *string
	TelegramButtons    *bool
	AddMuteRules       []MuteRule
	RemoveMuteRules    []MuteRule
	AddTagFilters      []TagFilter
	RemoveTagFilters   []TagFilter
	// AllProjects set to true also clears the channel's project list.
	AllProjects    *bool
	AddProjects    []string
	RemoveProjects []string
}

type ThresholdEdit struct {
	Count         *int
	WindowMinutes *int
}

func (e ThresholdEdit) applyTo(current *Threshold) *Threshold {
	if e.Count != nil && *e.Count == 0 || e == (ThresholdEdit{}) && current == nil {
		return nil
	}
	var edited Threshold
	set(&edited, current)
	set(&edited.Count, e.Count)
	set(&edited.WindowMinutes, e.WindowMinutes)
	return &edited
}

func (e ChannelEdit) NewChannelInput() (ChannelInput, error) {
	defaults := ChannelInput{
		Kind: e.Kind, Enabled: true, NotifyNew: true, NotifyRegression: true, NotifySpike: true, MinLevel: defaultMinLevel,
	}
	if e.Kind == KindZulip {
		defaults.Settings.Topic = defaultZulipTopic
	}
	return e.applyTo(defaults, nil)
}

// EditChannel applies edit entirely or not at all and returns the channel
// before and after it. It validates like Update, so a stored credential is not
// kept when the URL it is sent to changes.
func (s *Service) EditChannel(ctx context.Context, projectID, channelID int64, edit ChannelEdit) (before, after Channel, err error) {
	before, after, err = s.repository.Edit(ctx, projectID, channelID, func(existing Channel, stored Destination) (*ChannelInput, error) {
		if edit.Kind != "" && edit.Kind != existing.Kind {
			return nil, invalid("kind cannot be changed")
		}
		current := inputOf(existing)
		draft, err := edit.applyTo(current, existing.HeaderNames)
		if err != nil {
			return nil, err
		}
		normalized, err := s.normalizeInput(draft, &stored)
		if err == nil {
			normalized, err = normalizeScope(projectID, normalized)
		}
		if err != nil {
			return nil, err
		}
		if !writesCredentials(normalized) && sameSettings(current, normalized) {
			return nil, nil
		}
		return &normalized, nil
	})
	if err != nil {
		return Channel{}, Channel{}, fmt.Errorf("edit notification channel: %w", err)
	}
	return before, after, nil
}

func (s *Service) EditProjectMuteRules(ctx context.Context, projectID int64, add, remove []MuteRule) (before, after []MuteRule, err error) {
	before, after, err = s.repository.EditProjectMuteRules(ctx, projectID, func(current []MuteRule) ([]MuteRule, error) {
		return editMuteRules(current, add, remove)
	})
	if err != nil {
		return nil, nil, fmt.Errorf("edit project mute rules: %w", err)
	}
	return before, after, nil
}

func (e ChannelEdit) applyTo(current ChannelInput, headerNames []string) (ChannelInput, error) {
	edited := current
	edited.Secret = e.Secret
	edited.Proxy = e.Proxy
	edited.Headers = e.editHeaders(headerNames)
	set(&edited.Name, e.Name)
	set(&edited.Target, e.Target)
	set(&edited.BodyTemplate, e.BodyTemplate)
	set(&edited.Settings.BotEmail, e.BotEmail)
	set(&edited.Settings.Stream, e.Stream)
	set(&edited.Settings.Topic, e.Topic)
	set(&edited.Enabled, e.Enabled)
	set(&edited.NotifyNew, e.NotifyNew)
	set(&edited.NotifyRegression, e.NotifyRegression)
	set(&edited.NotifyResolved, e.NotifyResolved)
	set(&edited.NotifyIgnored, e.NotifyIgnored)
	set(&edited.NotifyUnresolved, e.NotifyUnresolved)
	set(&edited.NotifyRelease, e.NotifyRelease)
	set(&edited.NotifySpike, e.NotifySpike)
	set(&edited.MinLevel, e.MinLevel)
	set(&edited.TelegramButtons, e.TelegramButtons)
	if e.Threshold != nil {
		edited.Threshold = e.Threshold.applyTo(current.Threshold)
	}
	var err error
	if edited.Environments, err = editNames("environments", current.Environments, e.AddEnvironments, e.RemoveEnvironments); err != nil {
		return ChannelInput{}, err
	}
	if edited.MuteRules, err = editMuteRules(current.MuteRules, e.AddMuteRules, e.RemoveMuteRules); err != nil {
		return ChannelInput{}, err
	}
	if edited.TagFilters, err = editTagFilters(current.TagFilters, e.AddTagFilters, e.RemoveTagFilters); err != nil {
		return ChannelInput{}, err
	}
	if err := e.editScope(&edited); err != nil {
		return ChannelInput{}, err
	}
	return edited, nil
}

func (e ChannelEdit) editScope(edited *ChannelInput) error {
	if len(e.AddProjects) > 0 && e.AllProjects == nil && edited.AllProjects {
		return invalid("the channel serves every project; set all_projects to false to limit it to a list")
	}
	projects, err := editNames("projects", edited.Projects, e.AddProjects, e.RemoveProjects)
	if err != nil {
		return err
	}
	edited.Projects = projects
	set(&edited.AllProjects, e.AllProjects)
	if edited.AllProjects && len(e.AddProjects) == 0 {
		edited.Projects = []string{}
	}
	return nil
}

func (e ChannelEdit) editHeaders(names []string) []HeaderInput {
	named := func(name string) func(string) bool {
		return func(other string) bool { return strings.EqualFold(strings.TrimSpace(name), strings.TrimSpace(other)) }
	}
	headers := make([]HeaderInput, 0, len(names)+len(e.SetHeaders))
	for _, name := range names {
		replaced := slices.ContainsFunc(e.SetHeaders, func(header Header) bool { return named(name)(header.Name) })
		if !replaced && !slices.ContainsFunc(e.RemoveHeaders, named(name)) {
			headers = append(headers, HeaderInput{Name: name})
		}
	}
	if len(headers) == len(names) && len(e.SetHeaders) == 0 {
		return nil
	}
	for _, header := range e.SetHeaders {
		headers = append(headers, HeaderInput{Name: header.Name, Value: &header.Value})
	}
	return headers
}

func editNames(what string, current, add, remove []string) ([]string, error) {
	edited, err := listedit.Apply(current, trimmed(add), trimmed(remove))
	if err != nil {
		return nil, invalid(fmt.Sprintf("%s: %v", what, err))
	}
	return edited, nil
}

func trimmed(values []string) []string {
	result := make([]string, len(values))
	for index, value := range values {
		result[index] = strings.TrimSpace(value)
	}
	return result
}

func editMuteRules(current, add, remove []MuteRule) ([]MuteRule, error) {
	added, err := NormalizeMuteRules(add)
	if err != nil {
		return nil, err
	}
	removed, err := NormalizeMuteRules(remove)
	if err != nil {
		return nil, err
	}
	edited, err := listedit.Apply(current, added, removed)
	if err != nil {
		return nil, invalid(fmt.Sprintf("mute rules: %v", err))
	}
	return NormalizeMuteRules(edited)
}

func editTagFilters(current, add, remove []TagFilter) ([]TagFilter, error) {
	added, err := NormalizeTagFilters(add)
	if err != nil {
		return nil, err
	}
	removed, err := NormalizeTagFilters(remove)
	if err != nil {
		return nil, err
	}
	edited, err := listedit.Apply(current, added, removed)
	if err != nil {
		return nil, invalid(fmt.Sprintf("tag filters: %v", err))
	}
	return NormalizeTagFilters(edited)
}

func set[T any](field, value *T) {
	if value != nil {
		*field = *value
	}
}

func inputOf(channel Channel) ChannelInput {
	return ChannelInput{
		Name:             channel.Name,
		Kind:             channel.Kind,
		Target:           channel.Target,
		BodyTemplate:     channel.BodyTemplate,
		Settings:         channel.Settings,
		Enabled:          channel.Enabled,
		NotifyNew:        channel.NotifyNew,
		NotifyRegression: channel.NotifyRegression,
		NotifyResolved:   channel.NotifyResolved,
		NotifyIgnored:    channel.NotifyIgnored,
		NotifyUnresolved: channel.NotifyUnresolved,
		NotifyRelease:    channel.NotifyRelease,
		NotifySpike:      channel.NotifySpike,
		Threshold:        channel.Threshold,
		Environments:     channel.Environments,
		MinLevel:         channel.MinLevel,
		TelegramButtons:  channel.TelegramButtons,
		MuteRules:        channel.MuteRules,
		TagFilters:       channel.TagFilters,
		AllProjects:      channel.AllProjects,
		Projects:         channel.Projects,
	}
}

func writesCredentials(input ChannelInput) bool {
	return input.Secret != nil || input.Proxy != nil || input.Headers != nil
}

func sameSettings(one, other ChannelInput) bool {
	return reflect.DeepEqual(withoutNilLists(one), withoutNilLists(other))
}

func withoutNilLists(input ChannelInput) ChannelInput {
	input.Environments = append([]string{}, input.Environments...)
	input.MuteRules = append([]MuteRule{}, input.MuteRules...)
	input.TagFilters = append([]TagFilter{}, input.TagFilters...)
	input.Projects = append([]string{}, input.Projects...)
	return input
}
