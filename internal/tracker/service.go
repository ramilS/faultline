package tracker

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"strings"
	"time"

	"github.com/ramilS/faultline/internal/issue"
	"github.com/ramilS/faultline/internal/platform/netguard"
)

const (
	// RequestTimeout bounds one request to a tracker.
	RequestTimeout = 10 * time.Second
	// createTimeout covers the two requests some trackers need and storing the
	// result. It stays below pendingTTL, so a running creation is never stale.
	createTimeout = 30 * time.Second
	pendingTTL    = time.Minute
)

// IntegrationRepository persists integrations. Every method is scoped by
// projectID, so an id from another project behaves as not found; InstanceScope
// addresses the instance-wide ones.
type IntegrationRepository interface {
	List(ctx context.Context, projectID int64) ([]Integration, error)
	Get(ctx context.Context, projectID, integrationID int64) (Integration, Destination, error)
	// Create enforces MaxIntegrations atomically with the insert.
	Create(ctx context.Context, projectID int64, input IntegrationInput) (Integration, error)
	// Edit stores what edit makes of the integration while holding its row; a
	// nil input leaves it untouched. An error from edit stores nothing and is
	// returned as is.
	Edit(ctx context.Context, projectID, integrationID int64, edit func(Integration, Destination) (*IntegrationInput, error)) (before, after Integration, err error)
	Delete(ctx context.Context, projectID, integrationID int64) error
}

// LinkRepository persists the tasks of issues. A pending link older than
// pendingTTL counts as abandoned and gives way to a new one.
type LinkRepository interface {
	Links(ctx context.Context, issueID int64, pendingTTL time.Duration) ([]Link, error)
	// Choices are the enabled integrations that serve the issue's project.
	Choices(ctx context.Context, issueID int64) ([]Choice, error)
	// Reserve makes a pending link, or returns *LinkExistsError. An integration
	// that does not serve the issue's project gives ErrIntegrationNotFound.
	Reserve(ctx context.Context, issueID, integrationID, userID int64, pendingTTL time.Duration) (Reservation, error)
	// Complete turns the reserved link into a linked one. When the issue
	// already has the task's URL, it drops the reservation and returns that link.
	Complete(ctx context.Context, linkID int64, ref ExternalRef) (Link, error)
	Release(ctx context.Context, linkID int64) error
	// Attach links a task by URL; integrationID 0 names no integration.
	Attach(ctx context.Context, issueID, integrationID, userID int64, taskURL string, pendingTTL time.Duration) (Link, error)
	Unlink(ctx context.Context, issueID, linkID int64, pendingTTL time.Duration) error
}

type Outcome string

const (
	OutcomeLinked   Outcome = "linked"
	OutcomeConflict Outcome = "conflict"
	OutcomeFailed   Outcome = "failed"
)

var Outcomes = []Outcome{OutcomeLinked, OutcomeConflict, OutcomeFailed}

type Options struct {
	// PublicURL is the dashboard's external base URL, linked from a task;
	// empty means no link.
	PublicURL string
	// Network must match the provider's client, so an address the client would
	// refuse is rejected when it is saved.
	Network netguard.Policy
	// ReportFailure receives a task that was not created, without anything the
	// tracker wrote.
	ReportFailure func(error)
	// Observe receives the outcome and duration of each creation.
	Observe func(Kind, Outcome, time.Duration)
	Now     func() time.Time
}

type Service struct {
	integrations IntegrationRepository
	links        LinkRepository
	provider     Provider
	options      Options
}

func NewService(integrations IntegrationRepository, links LinkRepository, provider Provider, options Options) *Service {
	if options.ReportFailure == nil {
		options.ReportFailure = func(error) {}
	}
	if options.Observe == nil {
		options.Observe = func(Kind, Outcome, time.Duration) {}
	}
	if options.Now == nil {
		options.Now = time.Now
	}
	return &Service{integrations: integrations, links: links, provider: provider, options: options}
}

func (s *Service) List(ctx context.Context, projectID int64) ([]Integration, error) {
	integrations, err := s.integrations.List(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("list tracker integrations: %w", err)
	}
	return integrations, nil
}

func (s *Service) Create(ctx context.Context, projectID int64, input IntegrationInput) (Integration, error) {
	normalized, err := s.normalize(projectID, input, nil)
	if err != nil {
		return Integration{}, err
	}
	created, err := s.integrations.Create(ctx, projectID, normalized)
	if err != nil {
		return Integration{}, fmt.Errorf("create tracker integration: %w", err)
	}
	return created, nil
}

// Update replaces every field of an integration but its kind: the tokens of two
// trackers are different secrets.
func (s *Service) Update(ctx context.Context, projectID, integrationID int64, input IntegrationInput) (Integration, error) {
	_, after, err := s.edit(ctx, projectID, integrationID, func(existing Integration) (IntegrationInput, error) {
		if input.Kind == "" {
			input.Kind = existing.Kind
		}
		return input, nil
	})
	return after, err
}

// EditIntegration changes only the fields edit names, and returns the
// integration before and after it.
func (s *Service) EditIntegration(ctx context.Context, projectID, integrationID int64, edit IntegrationEdit) (before, after Integration, err error) {
	return s.edit(ctx, projectID, integrationID, edit.applyTo)
}

func (s *Service) edit(ctx context.Context, projectID, integrationID int64, change func(Integration) (IntegrationInput, error)) (before, after Integration, err error) {
	before, after, err = s.integrations.Edit(ctx, projectID, integrationID, func(existing Integration, stored Destination) (*IntegrationInput, error) {
		draft, err := change(existing)
		if err != nil {
			return nil, err
		}
		if draft.Kind != existing.Kind {
			return nil, invalid("kind cannot be changed")
		}
		normalized, err := s.normalize(projectID, draft, &stored)
		if err != nil {
			return nil, err
		}
		if normalized.Secret == nil && normalized.Headers == nil && sameSettings(inputOf(existing), normalized) {
			return nil, nil
		}
		return &normalized, nil
	})
	if err != nil {
		return Integration{}, Integration{}, fmt.Errorf("edit tracker integration: %w", err)
	}
	return before, after, nil
}

func (s *Service) normalize(projectID int64, input IntegrationInput, stored *Destination) (IntegrationInput, error) {
	normalized, err := normalize(input, stored, s.options.Network)
	if err != nil {
		return IntegrationInput{}, err
	}
	return normalizeScope(projectID, normalized)
}

func sameSettings(one, other IntegrationInput) bool {
	one.Projects = append([]string{}, one.Projects...)
	other.Projects = append([]string{}, other.Projects...)
	return reflect.DeepEqual(one, other)
}

func (s *Service) Delete(ctx context.Context, projectID, integrationID int64) error {
	if err := s.integrations.Delete(ctx, projectID, integrationID); err != nil {
		return fmt.Errorf("delete tracker integration: %w", err)
	}
	return nil
}

// Preview is a request as the integration would send it for a sample issue,
// with its credentials blanked.
type Preview struct {
	Method string
	URL    string
	Body   string
}

func (s *Service) Preview(ctx context.Context, projectID, integrationID int64) (Preview, error) {
	_, destination, err := s.integrations.Get(ctx, projectID, integrationID)
	if err != nil {
		return Preview{}, fmt.Errorf("preview tracker integration: %w", err)
	}
	request, err := s.provider.Preview(destination, sampleDraft(s.issueURL("shop", 7)))
	if err != nil {
		return Preview{}, invalid(blank(err.Error(), destination))
	}
	return Preview{Method: request.Method, URL: request.URL, Body: blank(string(request.Body), destination)}, nil
}

func (s *Service) Links(ctx context.Context, issueID int64) ([]Link, []Choice, error) {
	links, err := s.links.Links(ctx, issueID, pendingTTL)
	if err != nil {
		return nil, nil, fmt.Errorf("list tracker links: %w", err)
	}
	choices, err := s.links.Choices(ctx, issueID)
	if err != nil {
		return nil, nil, fmt.Errorf("list trackers of issue: %w", err)
	}
	return links, choices, nil
}

// CreateTask creates a task for the issue detail describes and links it. The
// caller has checked that the user can read the issue. It runs to its end even
// when ctx is cancelled: the tracker may have created the task by then.
func (s *Service) CreateTask(ctx context.Context, detail issue.Detail, event *issue.EventDetail, integrationID, userID int64) (Link, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), createTimeout)
	defer cancel()
	started := s.options.Now()
	reservation, err := s.links.Reserve(ctx, detail.Issue.ID, integrationID, userID, pendingTTL)
	if existing, ok := errors.AsType[*LinkExistsError](err); ok {
		s.options.Observe(existing.Link.Kind, OutcomeConflict, s.options.Now().Sub(started))
		return Link{}, existing
	}
	if err != nil {
		return Link{}, fmt.Errorf("reserve tracker link: %w", err)
	}
	kind := reservation.Destination.Kind
	draft := newDraft(detail, event, reservation.ProjectName, s.issueURL(detail.Issue.ProjectSlug, detail.Issue.ID))
	ref, err := s.provider.Create(ctx, reservation.Destination, draft)
	s.options.Observe(kind, outcomeOf(err), s.options.Now().Sub(started))
	if err != nil {
		s.reportFailure(integrationID, err)
		if releaseErr := s.links.Release(ctx, reservation.LinkID); releaseErr != nil {
			s.options.ReportFailure(fmt.Errorf("release tracker link %d: %w", reservation.LinkID, releaseErr))
		}
		return Link{}, ownerOnlyWithTemplate(err, reservation.Destination)
	}
	link, err := s.links.Complete(ctx, reservation.LinkID, ref)
	if err != nil {
		s.options.ReportFailure(fmt.Errorf("link a task created with integration %d: %w", integrationID, err))
		return Link{}, &CreateError{
			Summary: string(kind) + ": the task was created but could not be linked",
			Reason:  strings.TrimSpace(ref.ID + " " + ref.URL), MayExist: true,
		}
	}
	return link, nil
}

func ownerOnlyWithTemplate(err error, destination Destination) error {
	failure, ok := errors.AsType[*CreateError](err)
	if !ok || destination.BodyTemplate == "" {
		return err
	}
	restricted := *failure
	restricted.OwnerOnly = true
	return &restricted
}

func outcomeOf(err error) Outcome {
	if err != nil {
		return OutcomeFailed
	}
	return OutcomeLinked
}

func (s *Service) reportFailure(integrationID int64, err error) {
	if failure, ok := errors.AsType[*CreateError](err); ok {
		s.options.ReportFailure(fmt.Errorf("create a task with integration %d: %s", integrationID, failure.Summary))
	}
}

// AttachTask links an existing task by its URL. integrationID may be 0.
func (s *Service) AttachTask(ctx context.Context, issueID, integrationID, userID int64, taskURL string) (Link, error) {
	normalized, err := NormalizeTaskURL(taskURL)
	if err != nil {
		return Link{}, err
	}
	link, err := s.links.Attach(ctx, issueID, integrationID, userID, normalized, pendingTTL)
	if err != nil {
		return Link{}, fmt.Errorf("attach task: %w", err)
	}
	return link, nil
}

func (s *Service) Unlink(ctx context.Context, issueID, linkID int64) error {
	if err := s.links.Unlink(ctx, issueID, linkID, pendingTTL); err != nil {
		return fmt.Errorf("unlink task: %w", err)
	}
	return nil
}

func (s *Service) issueURL(slug string, issueID int64) string {
	if s.options.PublicURL == "" {
		return ""
	}
	return fmt.Sprintf("%s/%s/issues/%d", strings.TrimRight(s.options.PublicURL, "/"), url.PathEscape(slug), issueID)
}

func inputOf(integration Integration) IntegrationInput {
	return IntegrationInput{
		Name: integration.Name, Kind: integration.Kind, Target: integration.Target, BodyTemplate: integration.BodyTemplate,
		Settings: integration.Settings, Enabled: integration.Enabled, AllProjects: integration.AllProjects, Projects: integration.Projects,
	}
}
