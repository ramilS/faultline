package tracker

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ramilS/faultline/internal/outbound"
	"github.com/ramilS/faultline/internal/platform/netguard"
)

const (
	defaultGitHubAPI = "https://api.github.com"
	defaultGitLab    = "https://gitlab.com"
	defaultIssueType = "Task"
	sampleIssueURL   = "https://faultline.example.com/shop/issues/7"
	sampleTaskID     = "TASK-1"

	maxNameRunes     = 100
	maxSecretLength  = 1024
	maxEmailLength   = 254
	maxFieldRunes    = 200
	maxPointerLength = 200
	maxLabels        = 20
)

var (
	githubRepository  = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,100}/[A-Za-z0-9_.-]{1,100}$`)
	linearTeamKey     = regexp.MustCompile(`^[A-Za-z0-9]{1,10}$`)
	trackerProjectKey = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,99}$`)
	iconName          = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)
	iconColor         = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

	errURLTemplate = errors.New("task URL must contain {{.ID}} exactly once and no other template action")
)

// NormalizeTaskURL accepts only an address a browser opens as a page: a link
// is rendered from what a tracker or a member supplied.
func NormalizeTaskURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	parsed, err := url.Parse(raw)
	if err != nil || len(raw) > outbound.MaxURLLength || parsed.Scheme != "https" && parsed.Scheme != "http" || parsed.Hostname() == "" || parsed.User != nil {
		return "", ErrInvalidURL
	}
	return parsed.String(), nil
}

// normalize trims and validates input. stored is nil on create; on update it
// is the integration as saved, whose secret and header values a nil input keeps.
func normalize(input IntegrationInput, stored *Destination, network netguard.Policy) (IntegrationInput, error) {
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" || utf8.RuneCountInString(input.Name) > maxNameRunes {
		return IntegrationInput{}, invalid(fmt.Sprintf("name must be 1 to %d characters", maxNameRunes))
	}
	if !slices.Contains(Kinds, input.Kind) {
		return IntegrationInput{}, invalid("kind must be one of " + kindList())
	}
	input.BodyTemplate = strings.TrimSpace(input.BodyTemplate)
	input.Target = strings.TrimRight(strings.TrimSpace(input.Target), "/")
	if input.Secret != nil {
		trimmed := strings.TrimSpace(*input.Secret)
		if len(trimmed) > maxSecretLength || strings.ContainsFunc(trimmed, unicode.IsControl) {
			return IntegrationInput{}, invalid(fmt.Sprintf("token must be at most %d characters on one line", maxSecretLength))
		}
		input.Secret = &trimmed
	}
	settings, err := trimSettings(input.Settings)
	if err != nil {
		return IntegrationInput{}, err
	}
	if input.Settings, err = settingsOfKind(input.Kind, settings); err != nil {
		return IntegrationInput{}, err
	}
	if input.Kind != KindHTTP && (input.BodyTemplate != "" || len(input.Headers) > 0) {
		return IntegrationInput{}, invalid("a body template and headers can only be set on a custom tracker")
	}
	if input.Target, err = normalizeTarget(input, network); err != nil {
		return IntegrationInput{}, err
	}
	if err := requireToken(input, stored); err != nil {
		return IntegrationInput{}, err
	}
	if input.Kind == KindHTTP {
		return normalizeHTTP(input, stored)
	}
	return input, nil
}

func normalizeTarget(input IntegrationInput, network netguard.Policy) (string, error) {
	target := input.Target
	switch input.Kind {
	case KindLinear:
		if target != "" && target != linearEndpoint {
			return "", invalid("Linear has one address, so leave the URL empty")
		}
		return linearEndpoint, nil
	case KindGitHub:
		if target == "" {
			return defaultGitHubAPI, nil
		}
	case KindGitLab:
		if target == "" {
			return defaultGitLab, nil
		}
	case KindJira, KindYouTrack, KindHTTP:
	}
	parsed, err := outbound.ValidateURL("url", target, network)
	if err != nil {
		return "", invalid(err.Error())
	}
	if parsed.User != nil {
		return "", invalid("url must not contain a user name or password; use the token or a header")
	}
	if input.Kind != KindHTTP && (parsed.RawQuery != "" || parsed.Fragment != "") {
		return "", invalid("url must have no query, as in https://example.atlassian.net")
	}
	return target, nil
}

// requireToken refuses to keep a stored token while the address it is sent to
// changes: whoever edits the integration would otherwise receive a token they
// were never shown.
func requireToken(input IntegrationInput, stored *Destination) error {
	if input.Secret == nil && stored != nil {
		if stored.Secret != "" && stored.Target != input.Target {
			return invalid("enter the token again when changing the URL")
		}
		return nil
	}
	if input.Kind != KindHTTP && (input.Secret == nil || *input.Secret == "") {
		return invalid("token is required")
	}
	return nil
}

func trimSettings(settings Settings) (Settings, error) {
	for _, field := range []*string{
		&settings.Team, &settings.Repository, &settings.Project, &settings.IssueType, &settings.Email, &settings.Method,
		&settings.IDPointer, &settings.URLPointer, &settings.URLTemplate, &settings.Icon.Name, &settings.Icon.Color,
	} {
		*field = strings.TrimSpace(*field)
		if strings.ContainsFunc(*field, unicode.IsControl) {
			return Settings{}, invalid("settings must not contain control characters")
		}
	}
	var labels []string
	for _, label := range settings.Labels {
		label = strings.TrimSpace(label)
		if label == "" || utf8.RuneCountInString(label) > maxFieldRunes || strings.Contains(label, ",") || strings.ContainsFunc(label, unicode.IsControl) {
			return Settings{}, invalid(fmt.Sprintf("each label must be 1 to %d characters without commas", maxFieldRunes))
		}
		if !slices.Contains(labels, label) {
			labels = append(labels, label)
		}
	}
	if len(labels) > maxLabels {
		return Settings{}, invalid(fmt.Sprintf("at most %d labels", maxLabels))
	}
	settings.Labels = labels
	return settings, nil
}

// settingsOfKind validates the fields the kind uses and drops the rest.
func settingsOfKind(kind Kind, all Settings) (Settings, error) {
	switch kind {
	case KindLinear:
		if !linearID.MatchString(all.Team) && !linearTeamKey.MatchString(all.Team) {
			return Settings{}, invalid("team must be the team's key, such as ENG, or its id")
		}
		if slices.ContainsFunc(all.Labels, func(label string) bool { return !linearID.MatchString(label) }) {
			return Settings{}, invalid("Linear takes label ids, not names: copy them from Linear as UUIDs")
		}
		return Settings{Team: all.Team, Labels: all.Labels}, nil
	case KindGitHub:
		owner, name, _ := strings.Cut(all.Repository, "/")
		if !githubRepository.MatchString(all.Repository) || isDots(owner) || isDots(name) {
			return Settings{}, invalid("repository must be owner/name, such as acme/shop")
		}
		return Settings{Repository: all.Repository, Labels: all.Labels}, nil
	case KindGitLab:
		if all.Project == "" || utf8.RuneCountInString(all.Project) > maxFieldRunes || isDots(all.Project) {
			return Settings{}, invalid("project must be its path, such as acme/shop, or its numeric id")
		}
		return Settings{Project: strings.Trim(all.Project, "/"), Labels: all.Labels}, nil
	case KindJira:
		return jiraSettings(all)
	case KindYouTrack:
		if !youtrackEntityID.MatchString(all.Project) && !trackerProjectKey.MatchString(all.Project) {
			return Settings{}, invalid("project must be its key, such as SHOP")
		}
		if len(all.Labels) > 0 {
			return Settings{}, invalid("labels are not supported for YouTrack")
		}
		return Settings{Project: all.Project}, nil
	default:
		return httpSettings(all)
	}
}

func isDots(segment string) bool { return strings.Trim(segment, "./") == "" }

func jiraSettings(all Settings) (Settings, error) {
	if !trackerProjectKey.MatchString(all.Project) {
		return Settings{}, invalid("project must be its key, such as SHOP")
	}
	if len(all.Email) > maxEmailLength || !strings.Contains(all.Email, "@") || strings.ContainsFunc(all.Email, unicode.IsSpace) || strings.Contains(all.Email, ":") {
		return Settings{}, invalid("email must be the Atlassian account the API token belongs to")
	}
	if all.IssueType == "" {
		all.IssueType = defaultIssueType
	}
	if utf8.RuneCountInString(all.IssueType) > maxFieldRunes {
		return Settings{}, invalid(fmt.Sprintf("issue type must be at most %d characters", maxFieldRunes))
	}
	if slices.ContainsFunc(all.Labels, func(label string) bool { return strings.ContainsFunc(label, unicode.IsSpace) }) {
		return Settings{}, invalid("a Jira label cannot contain spaces")
	}
	return Settings{Project: strings.ToUpper(all.Project), Email: all.Email, IssueType: all.IssueType, Labels: all.Labels}, nil
}

func httpSettings(all Settings) (Settings, error) {
	settings := Settings{
		Method: strings.ToUpper(all.Method), IDPointer: all.IDPointer, URLPointer: all.URLPointer, URLTemplate: all.URLTemplate, Icon: all.Icon,
	}
	if settings.Method == "" {
		settings.Method = http.MethodPost
	}
	if settings.IDPointer == "" {
		settings.IDPointer = defaultIDPointer
	}
	if settings.URLPointer == "" {
		settings.URLPointer = defaultURLPointer
	}
	if settings.Method != http.MethodPost && settings.Method != http.MethodPut {
		return Settings{}, invalid("method must be POST or PUT")
	}
	for _, pointer := range []string{settings.IDPointer, settings.URLPointer} {
		if len(pointer) > maxPointerLength || !validPointer(pointer) {
			return Settings{}, invalid("the paths to the task's id and URL must be JSON Pointers, such as /data/id")
		}
	}
	if settings.URLTemplate != "" {
		link, err := renderTaskURL(settings.URLTemplate, sampleTaskID)
		if err != nil {
			return Settings{}, invalid(errURLTemplate.Error())
		}
		if _, err := NormalizeTaskURL(link); err != nil {
			return Settings{}, invalid("task URL must be an absolute http or https URL, such as https://tracker.example.com/issue/{{.ID}}")
		}
	}
	if settings.Icon.Name != "" && !iconName.MatchString(settings.Icon.Name) || settings.Icon.Color != "" && !iconColor.MatchString(settings.Icon.Color) {
		return Settings{}, invalid("icon must be an icon name and a #rrggbb color")
	}
	return settings, nil
}

func normalizeHTTP(input IntegrationInput, stored *Destination) (IntegrationInput, error) {
	var storedHeaders []outbound.Header
	if stored != nil {
		storedHeaders = stored.Headers
	}
	resolved, effective, err := outbound.ResolveHeaders(input.Headers, storedHeaders, stored != nil && stored.Target != input.Target)
	if err != nil {
		return IntegrationInput{}, invalid(err.Error())
	}
	input.Headers = resolved
	if input.BodyTemplate == "" {
		return input, nil
	}
	rendered, err := outbound.ValidateTemplate("body template", input.BodyTemplate, sampleDraft(sampleIssueURL).templateData())
	if err != nil {
		return IntegrationInput{}, invalid(err.Error())
	}
	if outbound.SendsJSON(effective) && !json.Valid(rendered) {
		return IntegrationInput{}, invalid("body template does not render valid JSON for a sample issue; quote strings with {{json .Title}}, or set a Content-Type header for a non-JSON body")
	}
	return input, nil
}

func normalizeScope(projectID int64, input IntegrationInput) (IntegrationInput, error) {
	if projectID != InstanceScope {
		if input.AllProjects || len(input.Projects) > 0 {
			return IntegrationInput{}, invalid("only an integration for all projects can serve other projects")
		}
		return input, nil
	}
	projects := make([]string, 0, len(input.Projects))
	for _, slug := range input.Projects {
		slug = strings.TrimSpace(slug)
		if slug == "" {
			return IntegrationInput{}, invalid("project slugs must not be empty")
		}
		if !slices.Contains(projects, slug) {
			projects = append(projects, slug)
		}
	}
	switch {
	case input.AllProjects && len(projects) > 0:
		return IntegrationInput{}, invalid("choose either all projects or a list of projects")
	case !input.AllProjects && len(projects) == 0:
		return IntegrationInput{}, invalid("choose all projects or at least one project")
	case len(projects) > MaxIntegrationProjects:
		return IntegrationInput{}, invalid(fmt.Sprintf("at most %d projects", MaxIntegrationProjects))
	}
	input.Projects = projects
	return input, nil
}

func kindList() string {
	names := make([]string, len(Kinds))
	for index, kind := range Kinds {
		names[index] = string(kind)
	}
	return strings.Join(names, ", ")
}
