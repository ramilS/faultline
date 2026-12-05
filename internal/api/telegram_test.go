package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/auth"
	"github.com/ramilS/faultline/internal/project"
	"github.com/ramilS/faultline/internal/telegrambot"
)

type stubTelegramLinks struct {
	status        telegrambot.Status
	codeErr       error
	preferenceErr error
	savedProjects []int64
	savedAssigned *bool
}

func (s *stubTelegramLinks) Status(context.Context, int64) (telegrambot.Status, error) {
	return s.status, nil
}

func (s *stubTelegramLinks) IssueCode(context.Context, int64) (telegrambot.Code, error) {
	return telegrambot.Code{Code: "abc", ExpiresAt: time.Date(2026, 12, 5, 10, 10, 0, 0, time.UTC)}, s.codeErr
}

func (s *stubTelegramLinks) Unlink(context.Context, int64) error { return nil }

func (s *stubTelegramLinks) SetPreferences(_ context.Context, _ int64, notifyAssigned bool, projectIDs []int64) error {
	s.savedAssigned, s.savedProjects = &notifyAssigned, projectIDs
	return s.preferenceErr
}

// telegramProjectList lists the projects of a Limited scope, as the project
// service does.
type telegramProjectList []project.Project

func (p telegramProjectList) ListProjects(_ context.Context, scope access.Scope) ([]project.Project, error) {
	var reachable []project.Project
	for _, current := range p {
		if scope.IsUnrestricted() || slices.Contains(scope.ProjectIDs(), current.ID) {
			reachable = append(reachable, current)
		}
	}
	return reachable, nil
}

var telegramProjects = telegramProjectList{{ID: 10, Slug: "shop"}, {ID: 20, Slug: "billing"}, {ID: 30, Slug: "docs"}}

func telegramRequest(method, body string) *http.Request {
	request := httptest.NewRequest(method, "/api/v1/auth/telegram/preferences", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	ctx := access.ContextWithScope(ContextWithUser(request.Context(), auth.User{ID: 7}), access.Limited([]int64{10, 30}))
	return request.WithContext(ctx)
}

func TestTelegramPreferencesTakeOnlyProjectsTheCallerReaches(t *testing.T) {
	cases := map[string]struct {
		body       string
		wantStatus int
		wantSaved  []int64
	}{
		"a reachable project":         {`{"notify_assigned":false,"projects":["shop"]}`, http.StatusOK, []int64{10}},
		"no projects":                 {`{"notify_assigned":true,"projects":[]}`, http.StatusOK, []int64{}},
		"a project outside the scope": {`{"notify_assigned":true,"projects":["billing"]}`, http.StatusBadRequest, nil},
		"an unknown project":          {`{"notify_assigned":true,"projects":["nope"]}`, http.StatusBadRequest, nil},
		"projects missing":            {`{"notify_assigned":true}`, http.StatusBadRequest, nil},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			links := &stubTelegramLinks{status: telegrambot.Status{Available: true, Link: &telegrambot.Link{ProjectIDs: []int64{10}}}}
			recorder := httptest.NewRecorder()

			NewTelegramHandler(links, telegramProjects, Options{}).SetPreferences(recorder, telegramRequest(http.MethodPut, testCase.body))

			if recorder.Code != testCase.wantStatus {
				t.Fatalf("status = %d, want %d: %s", recorder.Code, testCase.wantStatus, recorder.Body)
			}
			if !slices.Equal(links.savedProjects, testCase.wantSaved) {
				t.Fatalf("saved projects = %v, want %v", links.savedProjects, testCase.wantSaved)
			}
		})
	}
}

func TestTelegramPreferencesBeforeLinkingAreAConflict(t *testing.T) {
	links := &stubTelegramLinks{preferenceErr: telegrambot.ErrNotLinked}
	recorder := httptest.NewRecorder()

	NewTelegramHandler(links, telegramProjects, Options{}).SetPreferences(recorder, telegramRequest(http.MethodPut, `{"notify_assigned":true,"projects":[]}`))

	if recorder.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409", recorder.Code)
	}
}

func TestTelegramStatusNamesOnlyReachableSubscriptions(t *testing.T) {
	links := &stubTelegramLinks{status: telegrambot.Status{Available: true, BotUsername: "fl_bot", Link: &telegrambot.Link{
		Account: telegrambot.Account{ID: 501, Username: "ann", Name: "Ann"}, NotifyAssigned: true, ProjectIDs: []int64{10, 20},
		LinkedAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
	}}}
	recorder := httptest.NewRecorder()

	NewTelegramHandler(links, telegramProjects, Options{}).Status(recorder, telegramRequest(http.MethodGet, ""))

	var body map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("body %s: %v", recorder.Body, err)
	}
	link, _ := body["link"].(map[string]any)
	if body["available"] != true || body["bot_username"] != "fl_bot" || link == nil {
		t.Fatalf("body = %s", recorder.Body)
	}
	if link["telegram_user_id"] != float64(501) || link["username"] != "ann" || link["notify_assigned"] != true {
		t.Fatalf("link = %v", link)
	}
	if projects, _ := json.Marshal(link["projects"]); string(projects) != `["shop"]` {
		t.Fatalf("projects = %s, want only shop: subscribed and reachable", projects)
	}
}

func TestTelegramCodeWithoutABotIsAConflict(t *testing.T) {
	cases := map[string]struct {
		err        error
		wantStatus int
		wantKey    string
	}{
		"a bot is polled": {nil, http.StatusCreated, `"code":"abc"`},
		"no bot":          {telegrambot.ErrUnavailable, http.StatusConflict, `"error":"no Telegram instance bot is configured on this server"`},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			recorder := httptest.NewRecorder()

			NewTelegramHandler(&stubTelegramLinks{codeErr: testCase.err}, telegramProjects, Options{}).IssueCode(recorder, telegramRequest(http.MethodPost, ""))

			if recorder.Code != testCase.wantStatus || !strings.Contains(recorder.Body.String(), testCase.wantKey) {
				t.Fatalf("response = %d %s", recorder.Code, recorder.Body)
			}
		})
	}
}
