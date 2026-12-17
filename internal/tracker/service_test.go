package tracker

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ramilS/faultline/internal/issue"
	"github.com/ramilS/faultline/internal/outbound"
)

type stubIntegrations struct {
	IntegrationRepository
	integration Integration
	destination Destination
	written     *IntegrationInput
}

func (s *stubIntegrations) Get(context.Context, int64, int64) (Integration, Destination, error) {
	return s.integration, s.destination, nil
}

func (s *stubIntegrations) Edit(_ context.Context, _, _ int64, edit func(Integration, Destination) (*IntegrationInput, error)) (before, after Integration, err error) {
	s.written, err = edit(s.integration, s.destination)
	return s.integration, s.integration, err
}

type stubLinks struct {
	LinkRepository
	reserveErr  error
	completeErr error
	template    string
	released    []int64
	completed   ExternalRef
}

func (s *stubLinks) Reserve(context.Context, int64, int64, int64, time.Duration) (Reservation, error) {
	return Reservation{LinkID: 3, ProjectName: "Shop", Destination: Destination{Kind: KindGitHub, BodyTemplate: s.template}}, s.reserveErr
}

func (s *stubLinks) Complete(_ context.Context, linkID int64, ref ExternalRef) (Link, error) {
	s.completed = ref
	return Link{ID: linkID, ExternalID: ref.ID}, s.completeErr
}

func (s *stubLinks) Release(_ context.Context, linkID int64) error {
	s.released = append(s.released, linkID)
	return nil
}

type stubProvider struct {
	ref    ExternalRef
	err    error
	calls  int
	draft  Draft
	ctxErr error
}

func (s *stubProvider) Create(ctx context.Context, _ Destination, draft Draft) (ExternalRef, error) {
	s.calls++
	s.draft, s.ctxErr = draft, ctx.Err()
	return s.ref, s.err
}

func (s *stubProvider) Preview(destination Destination, draft Draft) (outbound.Request, error) {
	return (&HTTPProvider{}).Preview(destination, draft)
}

type observation struct {
	kind    Kind
	outcome Outcome
}

func createWith(t *testing.T, links *stubLinks, provider *stubProvider) (Link, []observation, []string, error) {
	t.Helper()
	var observed []observation
	var reported []string
	service := NewService(nil, links, provider, Options{
		PublicURL: "https://faultline.example/",
		Observe: func(kind Kind, outcome Outcome, _ time.Duration) {
			observed = append(observed, observation{kind, outcome})
		},
		ReportFailure: func(err error) { reported = append(reported, err.Error()) },
	})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	detail := issue.Detail{Issue: issue.Issue{ID: 7, ProjectSlug: "shop", Title: "boom"}}
	link, err := service.CreateTask(ctx, detail, nil, 9, 1)
	return link, observed, reported, err
}

func TestCreateTaskLinksTheTaskEvenWhenTheClientLeaves(t *testing.T) {
	links, provider := &stubLinks{}, &stubProvider{ref: ExternalRef{ID: "42", URL: "https://github.com/a/b/issues/42"}}
	link, observed, _, err := createWith(t, links, provider)
	if err != nil || link.ID != 3 || links.completed != provider.ref || len(links.released) != 0 {
		t.Fatalf("CreateTask = %+v, %v; completed %+v, released %v", link, err, links.completed, links.released)
	}
	if provider.ctxErr != nil {
		t.Errorf("the tracker was called with a cancelled context")
	}
	if provider.draft.IssueURL != "https://faultline.example/shop/issues/7" || provider.draft.ProjectName != "Shop" {
		t.Errorf("draft = %+v", provider.draft)
	}
	if !reflect.DeepEqual(observed, []observation{{KindGitHub, OutcomeLinked}}) {
		t.Errorf("observed = %v", observed)
	}
}

func TestAFailedCreationReleasesTheReservationAndReportsNoTrackerText(t *testing.T) {
	failure := &CreateError{Summary: "github: HTTP 422", Reason: "from the tracker", Reply: "from the tracker"}
	links := &stubLinks{}
	_, observed, reported, err := createWith(t, links, &stubProvider{err: failure})
	if !errors.Is(err, failure) || !reflect.DeepEqual(links.released, []int64{3}) {
		t.Fatalf("CreateTask = %v, released %v", err, links.released)
	}
	if !reflect.DeepEqual(observed, []observation{{KindGitHub, OutcomeFailed}}) {
		t.Errorf("observed = %v", observed)
	}
	if len(reported) != 1 || !strings.Contains(reported[0], "HTTP 422") || strings.Contains(reported[0], "from the tracker") {
		t.Errorf("reported = %q", reported)
	}
}

func TestAnExistingTaskIsNotCreatedAgain(t *testing.T) {
	provider := &stubProvider{}
	_, observed, _, err := createWith(t, &stubLinks{reserveErr: &LinkExistsError{Link: Link{ID: 5, Kind: KindJira}}}, provider)
	existing, ok := errors.AsType[*LinkExistsError](err)
	if !ok || existing.Link.ID != 5 || provider.calls != 0 {
		t.Fatalf("CreateTask = %v after %d calls", err, provider.calls)
	}
	if !reflect.DeepEqual(observed, []observation{{KindJira, OutcomeConflict}}) {
		t.Errorf("observed = %v", observed)
	}
}

func TestACreatedTaskThatCannotBeLinkedIsNamed(t *testing.T) {
	links := &stubLinks{completeErr: errors.New("connection lost")}
	_, _, reported, err := createWith(t, links, &stubProvider{ref: ExternalRef{ID: "42", URL: "https://github.com/a/b/issues/42"}})
	failure, ok := errors.AsType[*CreateError](err)
	if !ok || !failure.MayExist || failure.Reason != "42 https://github.com/a/b/issues/42" {
		t.Fatalf("CreateTask = %v", err)
	}
	if len(links.released) != 0 || len(reported) != 1 || !strings.Contains(reported[0], "connection lost") {
		t.Fatalf("released %v, reported %q", links.released, reported)
	}
}

func githubIntegration() *stubIntegrations {
	return &stubIntegrations{
		integration: Integration{ID: 1, Name: "GH", Kind: KindGitHub, Target: defaultGitHubAPI, HasSecret: true, Enabled: true, Settings: Settings{Repository: "a/b", Labels: []string{"bug"}}},
		destination: Destination{Kind: KindGitHub, Target: defaultGitHubAPI, Secret: testToken, Settings: Settings{Repository: "a/b", Labels: []string{"bug"}}},
	}
}

func TestEditIntegrationChangesOnlyTheNamedFields(t *testing.T) {
	integrations := githubIntegration()
	repository := "a/c"
	service := NewService(integrations, nil, nil, Options{})
	_, _, err := service.EditIntegration(t.Context(), 1, 1, IntegrationEdit{Settings: SettingsEdit{Repository: &repository, AddLabels: []string{"prod"}}})
	if err != nil || integrations.written == nil {
		t.Fatalf("EditIntegration = %v, wrote %+v", err, integrations.written)
	}
	got := *integrations.written
	if got.Name != "GH" || got.Secret != nil || !got.Enabled || !reflect.DeepEqual(got.Settings, Settings{Repository: "a/c", Labels: []string{"bug", "prod"}}) {
		t.Fatalf("written = %+v", got)
	}
}

func TestAnEditWithoutAChangeWritesNothing(t *testing.T) {
	integrations := githubIntegration()
	enabled := true
	if _, _, err := NewService(integrations, nil, nil, Options{}).EditIntegration(t.Context(), 1, 1, IntegrationEdit{Enabled: &enabled}); err != nil || integrations.written != nil {
		t.Fatalf("EditIntegration = %v, wrote %+v", err, integrations.written)
	}
}

func TestTheKindOfAnIntegrationIsFixed(t *testing.T) {
	_, err := NewService(githubIntegration(), nil, nil, Options{}).Update(t.Context(), 1, 1, withToken(IntegrationInput{Kind: KindLinear, Settings: Settings{Team: "ENG"}}))
	if !errors.Is(err, ErrInvalidIntegration) {
		t.Fatalf("Update = %v, want a refusal", err)
	}
}

func TestPreviewShowsTheRequestWithoutCredentials(t *testing.T) {
	integrations := &stubIntegrations{destination: Destination{
		Kind: KindHTTP, Target: "https://next.example/tasks?board=production", Secret: testToken,
		BodyTemplate: `{"token":"` + testToken + `","title":{{json .Title}},"env":{{json .Environment}}}`, Settings: Settings{Method: http.MethodPut},
	}}
	preview, err := NewService(integrations, nil, &stubProvider{}, Options{}).Preview(t.Context(), 1, 1)
	if err != nil || preview.Method != http.MethodPut || preview.URL != "https://next.example/tasks?board=production" {
		t.Fatalf("Preview = %+v, %v", preview, err)
	}
	if strings.Contains(preview.Body, testToken) || !strings.Contains(preview.Body, "[Shop] TypeError") || !strings.Contains(preview.Body, `"env":"production"`) {
		t.Fatalf("body = %s", preview.Body)
	}
}

func TestAnAnswerThatCanRepeatTheTemplateIsForOwners(t *testing.T) {
	failure := &CreateError{Summary: "http: HTTP 400", Reason: "bad routing_key", Reply: `{"routing_key":"key"}`, MayExist: true}
	_, _, _, err := createWith(t, &stubLinks{template: `{"routing_key":"key"}`}, &stubProvider{err: failure})
	restricted, ok := errors.AsType[*CreateError](err)
	if !ok || !restricted.OwnerOnly || restricted.Reply != failure.Reply {
		t.Fatalf("CreateTask = %+v", err)
	}
	shown := restricted.ForMember()
	if shown.Reply != "" || strings.Contains(shown.Error(), "routing_key") || !shown.MayExist || !strings.HasPrefix(shown.Error(), "http: HTTP 400") {
		t.Fatalf("member sees %+v", shown)
	}
	_, _, _, err = createWith(t, &stubLinks{}, &stubProvider{err: failure})
	if plain, ok := errors.AsType[*CreateError](err); !ok || plain.ForMember().Reply != failure.Reply {
		t.Fatalf("without a template CreateTask = %+v", err)
	}
}

func TestAnEditCannotSendAStoredTemplateToAnotherAddress(t *testing.T) {
	integrations := &stubIntegrations{
		integration: Integration{ID: 1, Name: "Next", Kind: KindHTTP, Target: "https://next.example", BodyTemplate: `{"key":"k"}`, Enabled: true},
		destination: Destination{Kind: KindHTTP, Target: "https://next.example", BodyTemplate: `{"key":"k"}`},
	}
	service := NewService(integrations, nil, nil, Options{})
	elsewhere, template := "https://elsewhere.example", `{"key":"other"}`
	if _, _, err := service.EditIntegration(t.Context(), 1, 1, IntegrationEdit{Target: &elsewhere}); !errors.Is(err, ErrInvalidIntegration) {
		t.Fatalf("EditIntegration = %v, want a refusal", err)
	}
	if _, _, err := service.EditIntegration(t.Context(), 1, 1, IntegrationEdit{Target: &elsewhere, BodyTemplate: &template}); err != nil {
		t.Fatalf("EditIntegration with the template again = %v", err)
	}
}
