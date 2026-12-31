package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/notify"
	"github.com/ramilS/faultline/internal/project"
)

type stubNotificationService struct {
	NotificationService
	channels  []notify.Channel
	err       error
	created   *notify.ChannelInput
	updated   *notify.ChannelInput
	testedFor notify.ProjectRef
	muteRules []notify.MuteRule
	attempts  []notify.Attempt
	projectID int64
}

func (s *stubNotificationService) List(context.Context, int64) ([]notify.Channel, error) {
	return s.channels, s.err
}

func (s *stubNotificationService) Create(_ context.Context, projectID int64, input notify.ChannelInput) (notify.Channel, error) {
	s.created = &input
	s.projectID = projectID
	if s.err != nil {
		return notify.Channel{}, s.err
	}
	return notify.Channel{ID: 1, Name: input.Name, Kind: input.Kind, Target: input.Target, Environments: input.Environments}, nil
}

func (s *stubNotificationService) Update(_ context.Context, _, channelID int64, input notify.ChannelInput) (notify.Channel, error) {
	s.updated = &input
	return notify.Channel{ID: channelID, Name: input.Name}, s.err
}

func (s *stubNotificationService) Delete(context.Context, int64, int64) error { return s.err }

func (s *stubNotificationService) SendTest(_ context.Context, projectID, _ int64, ref notify.ProjectRef) error {
	s.testedFor = ref
	s.projectID = projectID
	return s.err
}

func (s *stubNotificationService) Attempts(context.Context, int64, int64) ([]notify.Attempt, error) {
	return s.attempts, s.err
}

func (s *stubNotificationService) ProjectMuteRules(context.Context, int64) ([]notify.MuteRule, error) {
	return s.muteRules, s.err
}

func (s *stubNotificationService) SetProjectMuteRules(_ context.Context, _ int64, rules []notify.MuteRule) ([]notify.MuteRule, error) {
	if s.err != nil {
		return nil, s.err
	}
	s.muteRules = rules
	return rules, nil
}

func notificationRequest(method, path, body string) *http.Request {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.SetPathValue("slug", "shop")
	request.SetPathValue("id", "3")
	return request.WithContext(access.ContextWithScope(request.Context(), access.Unrestricted()))
}

// reportedError records the last error a handler reported as a server fault.
type reportedError struct {
	last error
}

func newNotificationHandler(service NotificationService) (*NotificationHandler, *reportedError) {
	projects := &stubGroupingRuleProjects{project: project.Project{ID: 5, Slug: "shop", Name: "Shop", IconEmoji: "🛒"}}
	reported := &reportedError{}
	return NewNotificationHandler(service, projects, Options{ReportError: func(err error) { reported.last = err }}), reported
}

const completeChannelBody = `{"name":"Ops","kind":"telegram","target":"-100","secret":"123:abc","enabled":true,"notify_new":true,"notify_regression":false,"environments":["production"],"min_level":"error"}`

func TestListNotificationChannelsWireShape(t *testing.T) {
	successAt := time.Date(2026, 10, 15, 9, 0, 0, 0, time.UTC)
	errorAt := successAt.Add(time.Hour)
	service := &stubNotificationService{channels: []notify.Channel{{
		ID: 3, Name: "Ops", Kind: notify.KindTelegram, Target: "-100", HasSecret: true, Proxy: "socks5://bot:xxxxx@proxy.example.com:1080", Enabled: true,
		NotifyNew: true, NotifyRegression: false, NotifyResolved: true, NotifyRelease: true, NotifySpike: true, Threshold: &notify.Threshold{Count: 100, WindowMinutes: 10}, MinLevel: "error", TelegramButtons: true,
		MuteRules:     []notify.MuteRule{{Field: notify.MuteCulprit, Pattern: "^vendor/"}},
		TagFilters:    []notify.TagFilter{{Key: "customer", Value: "acme-*"}},
		LastSuccessAt: &successAt, LastError: "telegram: HTTP 403: Forbidden", LastErrorAt: &errorAt, CreatedAt: successAt,
	}}}
	recorder := httptest.NewRecorder()

	handler, _ := newNotificationHandler(service)
	handler.List(recorder, notificationRequest(http.MethodGet, "/", ""))

	want := `{"channels":[{"id":3,"name":"Ops","kind":"telegram","target":"-100","has_secret":true,` +
		`"proxy":"socks5://bot:xxxxx@proxy.example.com:1080","body_template":"","header_names":[],"settings":{},"enabled":true,` +
		`"notify_new":true,"notify_regression":false,"notify_resolved":true,"notify_ignored":false,"notify_unresolved":false,"notify_release":true,"notify_spike":true,"threshold":{"count":100,"window_minutes":10},"environments":[],"min_level":"error","telegram_buttons":true,` +
		`"mute_rules":[{"field":"culprit","pattern":"^vendor/"}],"tag_filters":[{"key":"customer","value":"acme-*"}],"all_projects":false,"projects":[],` +
		`"last_success_at":"2026-10-15T09:00:00Z","last_error":"telegram: HTTP 403: Forbidden","last_error_at":"2026-10-15T10:00:00Z",` +
		`"created_at":"2026-10-15T09:00:00Z"}]}`
	if recorder.Code != http.StatusOK || strings.TrimSpace(recorder.Body.String()) != want {
		t.Fatalf("response = %d %s\nwant %s", recorder.Code, recorder.Body.String(), want)
	}
}

func TestListNotificationChannelsSendsNullForNoError(t *testing.T) {
	service := &stubNotificationService{channels: []notify.Channel{{ID: 3, Kind: notify.KindWebhook}}}
	recorder := httptest.NewRecorder()

	handler, _ := newNotificationHandler(service)
	handler.List(recorder, notificationRequest(http.MethodGet, "/", ""))

	if body := recorder.Body.String(); !strings.Contains(body, `"last_error":null`) || !strings.Contains(body, `"last_success_at":null`) ||
		!strings.Contains(body, `"proxy":null`) || !strings.Contains(body, `"threshold":null`) {
		t.Fatalf("body = %s, want null last_error, last_success_at, proxy and threshold", body)
	}
}

func TestCreateNotificationChannelPassesEveryField(t *testing.T) {
	service := &stubNotificationService{}
	recorder := httptest.NewRecorder()

	handler, _ := newNotificationHandler(service)
	handler.Create(recorder, notificationRequest(http.MethodPost, "/", completeChannelBody))

	if recorder.Code != http.StatusCreated {
		t.Fatalf("status = %d %s", recorder.Code, recorder.Body.String())
	}
	got := service.created
	if got.Name != "Ops" || got.Kind != notify.KindTelegram || got.Target != "-100" || got.Secret == nil || *got.Secret != "123:abc" ||
		!got.Enabled || !got.NotifyNew || got.NotifyRegression || got.MinLevel != "error" || len(got.Environments) != 1 {
		t.Fatalf("service got %+v", got)
	}
	if strings.Contains(recorder.Body.String(), "123:abc") {
		t.Fatalf("response echoes the secret: %s", recorder.Body.String())
	}
}

func TestCreateNotificationChannelPassesTemplateHeadersAndSettings(t *testing.T) {
	body := `{"name":"Hook","kind":"webhook","target":"https://hooks.example/x","enabled":true,"notify_new":true,"notify_regression":true,` +
		`"environments":[],"min_level":"error","body_template":"{\"t\":{{json .Issue.Title}}}",` +
		`"headers":[{"name":"Authorization","value":"Bearer s3cret"},{"name":"X-Kept","value":null}],` +
		`"settings":{"bot_email":"bot@zulip.example","stream":"ops","topic":"alerts"}}`
	service := &stubNotificationService{}
	recorder := httptest.NewRecorder()

	handler, _ := newNotificationHandler(service)
	handler.Create(recorder, notificationRequest(http.MethodPost, "/", body))

	got := service.created
	if got == nil || got.BodyTemplate != `{"t":{{json .Issue.Title}}}` || len(got.Headers) != 2 ||
		got.Headers[0].Name != "Authorization" || got.Headers[0].Value == nil || *got.Headers[0].Value != "Bearer s3cret" ||
		got.Headers[1].Value != nil || got.Settings != (notify.Settings{BotEmail: "bot@zulip.example", Stream: "ops", Topic: "alerts"}) {
		t.Fatalf("service got %+v", got)
	}
}

func TestNotificationChannelHeadersOmittedOrEmpty(t *testing.T) {
	for name, tc := range map[string]struct {
		headers string
		keep    bool
	}{
		"omitted keeps the stored headers": {"", true},
		"an empty list removes them":       {`,"headers":[]`, false},
	} {
		t.Run(name, func(t *testing.T) {
			body := strings.TrimSuffix(completeChannelBody, "}") + tc.headers + "}"
			service := &stubNotificationService{}

			handler, _ := newNotificationHandler(service)
			handler.Update(httptest.NewRecorder(), notificationRequest(http.MethodPut, "/", body))

			if service.updated == nil || (service.updated.Headers == nil) != tc.keep {
				t.Fatalf("headers = %#v, want nil = %v", service.updated, tc.keep)
			}
		})
	}
}

func TestNotificationChannelResponseNamesHeadersWithoutValues(t *testing.T) {
	service := &stubNotificationService{channels: []notify.Channel{{
		ID: 3, Kind: notify.KindWebhook, BodyTemplate: "{{json .Text}}", HeaderNames: []string{"Authorization"},
	}}}
	recorder := httptest.NewRecorder()

	handler, _ := newNotificationHandler(service)
	handler.List(recorder, notificationRequest(http.MethodGet, "/", ""))

	if body := recorder.Body.String(); !strings.Contains(body, `"header_names":["Authorization"]`) || !strings.Contains(body, `"body_template":"{{json .Text}}"`) ||
		strings.Contains(body, `"headers"`) {
		t.Fatalf("body = %s", body)
	}
}

func TestCreateNotificationChannelRefusesAPartialBody(t *testing.T) {
	for _, field := range []string{"enabled", "notify_new", "notify_regression", "environments"} {
		var body map[string]any
		_ = json.Unmarshal([]byte(completeChannelBody), &body)
		delete(body, field)
		encoded, _ := json.Marshal(body)
		service := &stubNotificationService{}
		recorder := httptest.NewRecorder()

		handler, _ := newNotificationHandler(service)
		handler.Create(recorder, notificationRequest(http.MethodPost, "/", string(encoded)))

		if recorder.Code != http.StatusBadRequest || service.created != nil {
			t.Errorf("without %s: status = %d, service called = %v", field, recorder.Code, service.created != nil)
		}
	}
}

func TestUpdateNotificationChannelWithoutSecretPassesNil(t *testing.T) {
	service := &stubNotificationService{}
	body := strings.Replace(completeChannelBody, `"secret":"123:abc",`, "", 1)
	recorder := httptest.NewRecorder()

	handler, _ := newNotificationHandler(service)
	handler.Update(recorder, notificationRequest(http.MethodPut, "/", body))

	if recorder.Code != http.StatusOK || service.updated == nil || service.updated.Secret != nil {
		t.Fatalf("status = %d, update input = %+v, want a nil secret", recorder.Code, service.updated)
	}
}

func TestNotificationChannelRequestProxy(t *testing.T) {
	cases := map[string]struct {
		field string
		want  *string
	}{
		"omitted keeps the stored proxy": {field: "", want: nil},
		"empty removes it":               {field: `"proxy":"",`, want: new("")},
		"a URL sets it":                  {field: `"proxy":"socks5://bot:pw@proxy.example.com:1080",`, want: new("socks5://bot:pw@proxy.example.com:1080")},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			service := &stubNotificationService{}
			body := strings.Replace(completeChannelBody, `"secret":"123:abc",`, tc.field, 1)
			recorder := httptest.NewRecorder()

			handler, _ := newNotificationHandler(service)
			handler.Update(recorder, notificationRequest(http.MethodPut, "/", body))

			got := service.updated
			if recorder.Code != http.StatusOK || got == nil {
				t.Fatalf("status = %d %s", recorder.Code, recorder.Body.String())
			}
			if (got.Proxy == nil) != (tc.want == nil) || (got.Proxy != nil && *got.Proxy != *tc.want) {
				t.Fatalf("proxy = %v, want %v", got.Proxy, tc.want)
			}
		})
	}
}

func TestNotificationChannelErrorMapping(t *testing.T) {
	cases := map[string]struct {
		err        error
		wantStatus int
		wantBody   string
		reported   bool
	}{
		"validation":     {&notify.ValidationError{Message: "bot token is required"}, http.StatusBadRequest, `{"error":"bot token is required"}`, false},
		"cap":            {notify.ErrTooManyChannels, http.StatusBadRequest, `{"error":"a project can have at most 20 notification channels"}`, false},
		"not found":      {notify.ErrChannelNotFound, http.StatusNotFound, `{"error":"notification channel not found"}`, false},
		"project gone":   {project.ErrNotFound, http.StatusNotFound, `{"error":"project not found"}`, false},
		"storage failed": {context.DeadlineExceeded, http.StatusInternalServerError, `{"error":"internal server error"}`, true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			recorder := httptest.NewRecorder()

			handler, reported := newNotificationHandler(&stubNotificationService{err: tc.err})
			handler.Create(recorder, notificationRequest(http.MethodPost, "/", completeChannelBody))

			if recorder.Code != tc.wantStatus || strings.TrimSpace(recorder.Body.String()) != tc.wantBody || (reported.last != nil) != tc.reported {
				t.Fatalf("response = %d %s reported=%v", recorder.Code, recorder.Body.String(), reported.last)
			}
		})
	}
}

func TestSendTestNotificationReturnsTheDestinationsRefusalAs502(t *testing.T) {
	service := &stubNotificationService{err: &notify.SendError{Message: "telegram: HTTP 400: Bad Request: chat not found", Permanent: true}}
	recorder := httptest.NewRecorder()

	handler, reported := newNotificationHandler(service)
	handler.SendTest(recorder, notificationRequest(http.MethodPost, "/", ""))

	if recorder.Code != http.StatusBadGateway || strings.TrimSpace(recorder.Body.String()) != `{"error":"telegram: HTTP 400: Bad Request: chat not found"}` {
		t.Fatalf("response = %d %s", recorder.Code, recorder.Body.String())
	}
	if reported.last != nil {
		t.Fatalf("a destination's refusal was reported as a server error: %v", reported.last)
	}
}

type unloggedTestChannels struct {
	notify.ChannelRepository
	logErr error
}

func (unloggedTestChannels) Get(context.Context, int64, int64) (notify.Channel, notify.Destination, error) {
	return notify.Channel{}, notify.Destination{}, nil
}

func (u unloggedTestChannels) RecordAttempt(context.Context, notify.Attempt) error { return u.logErr }

type refusingTransport struct{ err error }

func (r refusingTransport) Send(context.Context, notify.Destination, notify.Notification, int64) (notify.Reply, error) {
	return notify.Reply{}, r.err
}

func TestSendTestNotificationReportsThatItsRefusalWasNotLogged(t *testing.T) {
	logErr := errors.New("connection reset")
	refusal := &notify.SendError{Message: "slack: HTTP 404: no_service", Permanent: true}
	service := notify.NewService(unloggedTestChannels{logErr: logErr}, refusingTransport{err: refusal}, notify.ServiceOptions{})
	recorder := httptest.NewRecorder()
	var reported []error

	NewInstanceNotificationHandler(service, Options{ReportError: func(err error) { reported = append(reported, err) }}).
		SendTest(recorder, notificationRequest(http.MethodPost, "/", ""))

	if recorder.Code != http.StatusBadGateway || strings.TrimSpace(recorder.Body.String()) != `{"error":"slack: HTTP 404: no_service"}` {
		t.Fatalf("response = %d %s, want the destination's reason", recorder.Code, recorder.Body.String())
	}
	if len(reported) != 1 || !errors.Is(reported[0], logErr) {
		t.Fatalf("reported = %v, want the log failure", reported)
	}
}

func TestSendTestNotificationNamesTheProject(t *testing.T) {
	service := &stubNotificationService{}
	recorder := httptest.NewRecorder()

	handler, _ := newNotificationHandler(service)
	handler.SendTest(recorder, notificationRequest(http.MethodPost, "/", ""))

	if recorder.Code != http.StatusNoContent || service.testedFor != (notify.ProjectRef{Slug: "shop", Name: "Shop", IconEmoji: "🛒"}) {
		t.Fatalf("status = %d, tested for %+v", recorder.Code, service.testedFor)
	}
}

func TestNotificationChannelRejectsABadID(t *testing.T) {
	request := notificationRequest(http.MethodDelete, "/", "")
	request.SetPathValue("id", "abc")
	recorder := httptest.NewRecorder()

	handler, _ := newNotificationHandler(&stubNotificationService{err: errors.New("must not be called")})
	handler.Delete(recorder, request)

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", recorder.Code)
	}
}

func TestCreateNotificationChannelReadsTelegramButtons(t *testing.T) {
	service := &stubNotificationService{}
	recorder := httptest.NewRecorder()
	body := strings.TrimSuffix(completeChannelBody, "}") + `,"telegram_buttons":true}`

	handler, _ := newNotificationHandler(service)
	handler.Create(recorder, notificationRequest(http.MethodPost, "/", body))

	if recorder.Code != http.StatusCreated || service.created == nil || !service.created.TelegramButtons {
		t.Fatalf("response = %d %s, service got %+v", recorder.Code, recorder.Body.String(), service.created)
	}
}

func TestNotificationChannelRequestThreshold(t *testing.T) {
	cases := map[string]struct {
		body string
		want *notify.Threshold
	}{
		"a threshold is passed through": {
			strings.Replace(completeChannelBody, `"min_level"`, `"threshold":{"count":100,"window_minutes":10},"min_level"`, 1),
			&notify.Threshold{Count: 100, WindowMinutes: 10},
		},
		"a null threshold turns it off":     {strings.Replace(completeChannelBody, `"min_level"`, `"threshold":null,"min_level"`, 1), nil},
		"an omitted threshold turns it off": {completeChannelBody, nil},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			service := &stubNotificationService{}
			recorder := httptest.NewRecorder()

			handler, _ := newNotificationHandler(service)
			handler.Create(recorder, notificationRequest(http.MethodPost, "/", tc.body))

			if recorder.Code != http.StatusCreated || service.created == nil || !reflect.DeepEqual(service.created.Threshold, tc.want) {
				t.Fatalf("status %d, service got %+v, want threshold %+v", recorder.Code, service.created, tc.want)
			}
		})
	}
}

func TestProjectMuteRulesRoundTripOnTheWire(t *testing.T) {
	service := &stubNotificationService{}
	handler, _ := newNotificationHandler(service)

	put := httptest.NewRecorder()
	handler.SetProjectMuteRules(put, notificationRequest(http.MethodPut, "/", `{"rules":[{"field":"exception_type","pattern":"^ChunkLoadError$"}]}`))

	want := `{"rules":[{"field":"exception_type","pattern":"^ChunkLoadError$"}]}`
	if put.Code != http.StatusOK || strings.TrimSpace(put.Body.String()) != want {
		t.Fatalf("PUT = %d %s, want %s", put.Code, put.Body.String(), want)
	}
	if len(service.muteRules) != 1 || service.muteRules[0] != (notify.MuteRule{Field: notify.MuteExceptionType, Pattern: "^ChunkLoadError$"}) {
		t.Fatalf("service got %+v", service.muteRules)
	}
	get := httptest.NewRecorder()
	handler.ProjectMuteRules(get, notificationRequest(http.MethodGet, "/", ""))
	if get.Code != http.StatusOK || strings.TrimSpace(get.Body.String()) != want {
		t.Fatalf("GET = %d %s, want %s", get.Code, get.Body.String(), want)
	}
}

func TestSetProjectMuteRulesRejections(t *testing.T) {
	cases := map[string]struct {
		body   string
		err    error
		status int
		reason string
	}{
		"rules missing":   {`{}`, nil, http.StatusBadRequest, "invalid request"},
		"invalid pattern": {`{"rules":[]}`, &notify.ValidationError{Message: "mute pattern \"(\" is not a valid regular expression"}, http.StatusBadRequest, "mute pattern"},
		"unknown project": {`{"rules":[]}`, project.ErrNotFound, http.StatusNotFound, "project not found"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			handler, _ := newNotificationHandler(&stubNotificationService{err: tc.err})

			handler.SetProjectMuteRules(recorder, notificationRequest(http.MethodPut, "/", tc.body))

			if recorder.Code != tc.status || !strings.Contains(recorder.Body.String(), tc.reason) {
				t.Fatalf("response = %d %s, want %d containing %q", recorder.Code, recorder.Body.String(), tc.status, tc.reason)
			}
		})
	}
}

func TestCreateNotificationChannelReadsMuteRulesTagFiltersAndEvents(t *testing.T) {
	body := strings.TrimSuffix(completeChannelBody, "}") +
		`,"mute_rules":[{"field":"title","pattern":"^Timeout"}],"tag_filters":[{"key":"customer","value":"acme"}],"notify_ignored":true,"notify_release":true}`
	service := &stubNotificationService{}
	recorder := httptest.NewRecorder()

	handler, _ := newNotificationHandler(service)
	handler.Create(recorder, notificationRequest(http.MethodPost, "/", body))

	got := service.created
	if got == nil || !reflect.DeepEqual(got.MuteRules, []notify.MuteRule{{Field: notify.MuteTitle, Pattern: "^Timeout"}}) ||
		!reflect.DeepEqual(got.TagFilters, []notify.TagFilter{{Key: "customer", Value: "acme"}}) ||
		got.NotifyResolved || !got.NotifyIgnored || got.NotifyUnresolved || !got.NotifyRelease {
		t.Fatalf("service got %+v", got)
	}
}

func TestCreateNotificationChannelReadsNotifySpike(t *testing.T) {
	cases := map[string]struct {
		field string
		want  bool
	}{
		"omitted": {field: "", want: true},
		"false":   {field: `,"notify_spike":false`, want: false},
		"true":    {field: `,"notify_spike":true`, want: true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			service := &stubNotificationService{}
			handler, _ := newNotificationHandler(service)
			body := strings.TrimSuffix(completeChannelBody, "}") + tc.field + "}"

			handler.Create(httptest.NewRecorder(), notificationRequest(http.MethodPost, "/", body))

			if service.created == nil || service.created.NotifySpike != tc.want {
				t.Fatalf("service got %+v, want NotifySpike %v", service.created, tc.want)
			}
		})
	}
}

func TestNotificationAttemptsWireShape(t *testing.T) {
	at := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	service := &stubNotificationService{attempts: []notify.Attempt{
		{ID: 9, ChannelID: 3, IssueID: 7, Trigger: notify.TriggerResolved, Number: 2, At: at, StatusCode: 502, ResponseBody: "bad gateway", Error: "webhook: HTTP 502", Outcome: notify.AttemptRetried},
		{ID: 8, ChannelID: 3, Trigger: notify.TriggerTest, Number: 1, At: at, Error: "webhook: dial tcp: timeout", Outcome: notify.AttemptTestFailed},
		{ID: 7, ChannelID: 3, IssueID: 7, Trigger: notify.TriggerRelease, Number: 1, At: at, StatusCode: 204, Outcome: notify.AttemptSent},
	}}
	recorder := httptest.NewRecorder()

	handler, _ := newNotificationHandler(service)
	handler.Attempts(recorder, notificationRequest(http.MethodGet, "/", ""))

	want := `{"attempts":[` +
		`{"id":9,"attempted_at":"2026-12-05T09:00:00Z","event":"issue.resolved","issue_id":7,"attempt":2,"status_code":502,"response_body":"bad gateway","error":"webhook: HTTP 502","outcome":"retried"},` +
		`{"id":8,"attempted_at":"2026-12-05T09:00:00Z","event":"issue.test","issue_id":null,"attempt":1,"status_code":null,"response_body":"","error":"webhook: dial tcp: timeout","outcome":"test_failed"},` +
		`{"id":7,"attempted_at":"2026-12-05T09:00:00Z","event":"release.new","issue_id":7,"attempt":1,"status_code":204,"response_body":"","error":null,"outcome":"sent"}]}`
	if recorder.Code != http.StatusOK || strings.TrimSpace(recorder.Body.String()) != want {
		t.Fatalf("response = %d %s\nwant %s", recorder.Code, recorder.Body.String(), want)
	}
}

func TestNotificationAttemptsOfAnUnknownChannelAre404(t *testing.T) {
	recorder := httptest.NewRecorder()

	handler, _ := newNotificationHandler(&stubNotificationService{err: notify.ErrChannelNotFound})
	handler.Attempts(recorder, notificationRequest(http.MethodGet, "/", ""))

	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", recorder.Code)
	}
}

func newInstanceNotificationHandler(service NotificationService) *NotificationHandler {
	return NewInstanceNotificationHandler(service, Options{})
}

func TestInstanceNotificationChannelCreateReadsItsProjects(t *testing.T) {
	service := &stubNotificationService{projectID: -1}
	body := strings.Replace(completeChannelBody, `"min_level":"error"`, `"min_level":"error","all_projects":false,"projects":["shop","billing"]`, 1)
	recorder := httptest.NewRecorder()

	newInstanceNotificationHandler(service).Create(recorder, notificationRequest(http.MethodPost, "/", body))

	if recorder.Code != http.StatusCreated || service.projectID != notify.InstanceScope {
		t.Fatalf("response = %d %s, project id %d", recorder.Code, recorder.Body.String(), service.projectID)
	}
	if service.created.AllProjects || !reflect.DeepEqual(service.created.Projects, []string{"shop", "billing"}) {
		t.Fatalf("input = %+v", service.created)
	}
}

func TestInstanceNotificationChannelWireShape(t *testing.T) {
	service := &stubNotificationService{channels: []notify.Channel{
		{ID: 1, Name: "All", Kind: notify.KindWebhook, AllProjects: true},
		{ID: 2, Name: "Shop", Kind: notify.KindWebhook, Projects: []string{"shop"}},
	}}
	recorder := httptest.NewRecorder()

	newInstanceNotificationHandler(service).List(recorder, notificationRequest(http.MethodGet, "/", ""))

	var body struct {
		Channels []map[string]any `json:"channels"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil || len(body.Channels) != 2 {
		t.Fatalf("response = %d %s", recorder.Code, recorder.Body.String())
	}
	all, listed := body.Channels[0], body.Channels[1]
	if all["all_projects"] != true || !reflect.DeepEqual(all["projects"], []any{}) {
		t.Fatalf("all-projects channel = %v", all)
	}
	if listed["all_projects"] != false || !reflect.DeepEqual(listed["projects"], []any{"shop"}) {
		t.Fatalf("listed channel = %v", listed)
	}
}

func TestInstanceNotificationChannelErrorMapping(t *testing.T) {
	cases := map[string]struct {
		err      error
		wantBody string
	}{
		"cap":             {notify.ErrTooManyChannels, `{"error":"there can be at most 20 notification channels for all projects"}`},
		"unknown project": {notify.ErrUnknownProject, `{"error":"projects lists a project that does not exist"}`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			recorder := httptest.NewRecorder()

			newInstanceNotificationHandler(&stubNotificationService{err: tc.err}).Create(recorder, notificationRequest(http.MethodPost, "/", completeChannelBody))

			if recorder.Code != http.StatusBadRequest || strings.TrimSpace(recorder.Body.String()) != tc.wantBody {
				t.Fatalf("response = %d %s", recorder.Code, recorder.Body.String())
			}
		})
	}
}

func TestInstanceTestNotificationNamesFaultline(t *testing.T) {
	service := &stubNotificationService{projectID: -1}
	recorder := httptest.NewRecorder()

	newInstanceNotificationHandler(service).SendTest(recorder, notificationRequest(http.MethodPost, "/", ""))

	if recorder.Code != http.StatusNoContent || service.projectID != notify.InstanceScope || service.testedFor != (notify.ProjectRef{Name: "Faultline"}) {
		t.Fatalf("status = %d, project id %d, tested for %+v", recorder.Code, service.projectID, service.testedFor)
	}
}
