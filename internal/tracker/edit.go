package tracker

import (
	"fmt"
	"strings"

	"github.com/ramilS/faultline/internal/listedit"
	"github.com/ramilS/faultline/internal/outbound"
)

// IntegrationEdit changes only the fields that are set.
type IntegrationEdit struct {
	Kind          Kind
	Name          *string
	Target        *string
	Secret        *string
	SetHeaders    []outbound.Header
	RemoveHeaders []string
	BodyTemplate  *string
	Settings      SettingsEdit
	Enabled       *bool
	// AllProjects set to true also clears the integration's project list.
	AllProjects    *bool
	AddProjects    []string
	RemoveProjects []string
}

type SettingsEdit struct {
	Team         *string
	Repository   *string
	Project      *string
	IssueType    *string
	Email        *string
	AddLabels    []string
	RemoveLabels []string
	Method       *string
	IDPointer    *string
	URLPointer   *string
	URLTemplate  *string
}

func (e IntegrationEdit) NewIntegrationInput() (IntegrationInput, error) {
	return e.applyTo(Integration{Kind: e.Kind, Enabled: true})
}

func (e IntegrationEdit) applyTo(current Integration) (IntegrationInput, error) {
	if e.Target != nil && *e.Target != current.Target && current.BodyTemplate != "" && e.BodyTemplate == nil {
		return IntegrationInput{}, invalid("enter the body template again when changing the URL: it can hold a credential")
	}
	edited := inputOf(current)
	if e.Kind != "" {
		edited.Kind = e.Kind
	}
	edited.Secret = e.Secret
	edited.Headers = outbound.EditHeaders(current.HeaderNames, e.SetHeaders, e.RemoveHeaders)
	set(&edited.Name, e.Name)
	set(&edited.Target, e.Target)
	set(&edited.BodyTemplate, e.BodyTemplate)
	set(&edited.Enabled, e.Enabled)
	set(&edited.Settings.Team, e.Settings.Team)
	set(&edited.Settings.Repository, e.Settings.Repository)
	set(&edited.Settings.Project, e.Settings.Project)
	set(&edited.Settings.IssueType, e.Settings.IssueType)
	set(&edited.Settings.Email, e.Settings.Email)
	set(&edited.Settings.Method, e.Settings.Method)
	set(&edited.Settings.IDPointer, e.Settings.IDPointer)
	set(&edited.Settings.URLPointer, e.Settings.URLPointer)
	set(&edited.Settings.URLTemplate, e.Settings.URLTemplate)
	labels, err := editNames("labels", current.Settings.Labels, e.Settings.AddLabels, e.Settings.RemoveLabels)
	if err != nil {
		return IntegrationInput{}, err
	}
	edited.Settings.Labels = labels
	if len(e.AddProjects) > 0 && e.AllProjects == nil && current.AllProjects {
		return IntegrationInput{}, invalid("the integration serves every project; set all_projects to false to limit it to a list")
	}
	if edited.Projects, err = editNames("projects", current.Projects, e.AddProjects, e.RemoveProjects); err != nil {
		return IntegrationInput{}, err
	}
	set(&edited.AllProjects, e.AllProjects)
	if edited.AllProjects && len(e.AddProjects) == 0 {
		edited.Projects = nil
	}
	return edited, nil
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

func set[T any](field, value *T) {
	if value != nil {
		*field = *value
	}
}
