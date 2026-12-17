// Package tracker creates tasks in external issue trackers for Faultline issues
// and keeps the links between the two.
package tracker

import (
	"errors"
	"time"

	"github.com/ramilS/faultline/internal/outbound"
)

var (
	ErrIntegrationNotFound  = errors.New("tracker integration not found")
	ErrInvalidIntegration   = errors.New("invalid tracker integration")
	ErrTooManyIntegrations  = errors.New("too many tracker integrations")
	ErrDuplicateIntegration = errors.New("tracker integration name is taken")
	ErrUnknownProject       = errors.New("unknown project")
	ErrIssueNotFound        = errors.New("issue not found")
	ErrLinkNotFound         = errors.New("tracker link not found")
	ErrLinkPending          = errors.New("the task is still being created")
	ErrInvalidURL           = errors.New("invalid task url")
)

const (
	// MaxIntegrations bounds the integrations of one project, and those of the
	// instance.
	MaxIntegrations = 20
	// MaxIntegrationProjects bounds the projects one instance integration lists.
	MaxIntegrationProjects = 200
)

// InstanceScope is the projectID that addresses the instance-wide integrations.
const InstanceScope int64 = 0

type Kind string

const (
	KindLinear   Kind = "linear"
	KindGitHub   Kind = "github"
	KindGitLab   Kind = "gitlab"
	KindJira     Kind = "jira"
	KindYouTrack Kind = "youtrack"
	KindHTTP     Kind = "http"
)

var Kinds = []Kind{KindLinear, KindGitHub, KindGitLab, KindJira, KindYouTrack, KindHTTP}

type Icon struct {
	Name  string `json:"name,omitempty"`
	Color string `json:"color,omitempty"`
}

// Settings holds a kind's fields beyond target and secret; each kind uses a few
// of them, and the rest is dropped.
type Settings struct {
	Team        string   `json:"team,omitempty"`
	Repository  string   `json:"repository,omitempty"`
	Project     string   `json:"project,omitempty"`
	IssueType   string   `json:"issue_type,omitempty"`
	Email       string   `json:"email,omitempty"`
	Labels      []string `json:"labels,omitempty"`
	Method      string   `json:"method,omitempty"`
	IDPointer   string   `json:"id_pointer,omitempty"`
	URLPointer  string   `json:"url_pointer,omitempty"`
	URLTemplate string   `json:"url_template,omitempty"`
	Icon        Icon     `json:"icon,omitzero"`
}

// Integration is a configured tracker as the dashboard sees it: the secret and
// the header values never leave storage through this type.
type Integration struct {
	ID           int64
	ProjectID    int64
	Name         string
	Kind         Kind
	Target       string
	HasSecret    bool
	HeaderNames  []string
	BodyTemplate string
	Settings     Settings
	Enabled      bool
	AllProjects  bool
	Projects     []string
	CreatedAt    time.Time
}

// IntegrationInput is a create or full update. A nil Secret or Headers on
// update keeps the stored one.
type IntegrationInput struct {
	Name         string
	Kind         Kind
	Target       string
	Secret       *string
	Headers      []outbound.HeaderInput
	BodyTemplate string
	Settings     Settings
	Enabled      bool
	AllProjects  bool
	Projects     []string
}

// Destination is everything a provider needs to reach a tracker, the secret
// included. It exists only between storage and the provider.
type Destination struct {
	Kind         Kind
	Target       string
	Secret       string
	Headers      []outbound.Header
	BodyTemplate string
	Settings     Settings
}

// Choice is an integration a member can create a task with. It carries no
// setting of the integration but its icon.
type Choice struct {
	ID       int64
	Name     string
	Kind     Kind
	Icon     Icon
	Instance bool
}

type LinkState string

const (
	LinkPending LinkState = "pending"
	LinkLinked  LinkState = "linked"
)

// Link ties an issue to a task. Integration fields are zero for a task attached
// by its URL alone, and once the integration is deleted.
type Link struct {
	ID              int64
	IntegrationID   int64
	IntegrationName string
	Kind            Kind
	Icon            Icon
	ExternalID      string
	ExternalURL     string
	State           LinkState
	// Stale marks a pending link whose creation was interrupted, so the task
	// may exist without Faultline knowing it.
	Stale bool
	// Merged marks a link that came with a merged issue and leaves room for a
	// task of the issue's own in the same tracker.
	Merged    bool
	CreatedAt time.Time
}

// ExternalRef names a task in its tracker. URL is empty when the tracker gave
// none that can be opened.
type ExternalRef struct {
	ID  string
	URL string
}

// Reservation is a pending link holding the place of a task being created.
type Reservation struct {
	LinkID      int64
	Destination Destination
	ProjectName string
}

// LinkExistsError reports that the issue already has a task of the integration,
// or one with the same URL.
type LinkExistsError struct{ Link Link }

func (e *LinkExistsError) Error() string { return "the issue already has this task" }

// ValidationError is a rejected configuration. Message is written for the
// person filling the form.
type ValidationError struct{ Message string }

func (e *ValidationError) Error() string { return "invalid tracker integration: " + e.Message }

func (e *ValidationError) Unwrap() error { return ErrInvalidIntegration }

func invalid(message string) error { return &ValidationError{Message: message} }

// CreateError is a task the tracker did not confirm. Summary holds nothing the
// tracker wrote; Reason and Reply may, with the integration's secrets blanked.
type CreateError struct {
	Summary string
	Reason  string
	Reply   string
	// MayExist is set when the tracker may have created the task all the same.
	MayExist bool
	// OwnerOnly is set when Reason and Reply can repeat the integration's body
	// template, whose credentials nothing can tell from its other text.
	OwnerOnly bool
}

// ForMember is the failure as a user who may not read the integration sees it.
func (e *CreateError) ForMember() *CreateError {
	if !e.OwnerOnly {
		return e
	}
	return &CreateError{Summary: e.Summary, Reason: "an owner can see the tracker's answer", MayExist: e.MayExist}
}

func (e *CreateError) Error() string {
	if e.Reason == "" {
		return e.Summary
	}
	return e.Summary + ": " + e.Reason
}
