//go:build integration

package app

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/ramilS/faultline/internal/platform/netguard"
)

var loopbackNetwork = netguard.Policy{Networks: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}}

const trackerToken = "tok-5e1f9c2ab7d4"

type fakeTracker struct {
	server  *httptest.Server
	created atomic.Int64
	status  atomic.Int64
	last    atomic.Pointer[string]
}

func startFakeTracker(t *testing.T) *fakeTracker {
	t.Helper()
	fake := &fakeTracker{}
	fake.status.Store(http.StatusCreated)
	fake.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		text := string(body)
		fake.last.Store(&text)
		w.WriteHeader(int(fake.status.Load()))
		if fake.status.Load() != http.StatusCreated {
			_, _ = fmt.Fprintf(w, `{"message":"refused for %s"}`, r.Header.Get("Authorization"))
			return
		}
		_, _ = fmt.Fprintf(w, `{"id":"NT-%d"}`, fake.created.Add(1))
	}))
	t.Cleanup(fake.server.Close)
	return fake
}

func (f *memberFixture) as(cookie *http.Cookie) *memberFixture {
	other := *f
	other.cookie = cookie
	return &other
}

func (f *memberFixture) call(t *testing.T, server *httptest.Server, method, target, body string, status int, into any) string {
	t.Helper()
	response := f.do(t, server, accessCase{method: method, target: target, body: body})
	if response.StatusCode != status {
		t.Fatalf("%s %s = %d, want %d (body %s)", method, target, response.StatusCode, status, response.body)
	}
	if into != nil {
		if err := json.Unmarshal([]byte(response.body), into); err != nil {
			t.Fatalf("%s %s body %s: %v", method, target, response.body, err)
		}
	}
	return response.body
}

func customTrackerBody(name, target, scope string) string {
	return fmt.Sprintf(`{"name":%q,"kind":"http","target":%q,"secret":%q,"enabled":true,
		"settings":{"url_template":"https://next.example/issue/{{.ID}}"}%s}`, name, target, trackerToken, scope)
}

type taskLink struct {
	ID          int64  `json:"id"`
	ExternalID  string `json:"external_id"`
	ExternalURL string `json:"external_url"`
	State       string `json:"state"`
}

func TestAMemberCreatesATaskWithTheTrackersOfTheProject(t *testing.T) {
	server, member := startMemberServer(t, memberServerOptions{trackerNetwork: loopbackNetwork})
	owner := member.as(member.addOwner(t, server).cookie)
	fake := startFakeTracker(t)
	links := fmt.Sprintf("/api/v1/issues/%d/tracker-links", member.localIssue)

	var own, board, foreign struct {
		ID int64 `json:"id"`
	}
	created := owner.call(t, server, http.MethodPost, "/api/v1/projects/web/tracker-integrations", customTrackerBody("Next", fake.server.URL, ""), http.StatusCreated, &own)
	if strings.Contains(created, trackerToken) || !strings.Contains(created, `"has_secret":true`) {
		t.Fatalf("created integration = %s", created)
	}
	owner.call(t, server, http.MethodPost, "/api/v1/tracker-integrations", customTrackerBody("Board", fake.server.URL, `,"all_projects":true`), http.StatusCreated, &board)
	owner.call(t, server, http.MethodPost, "/api/v1/projects/secret/tracker-integrations", customTrackerBody("Hidden", fake.server.URL, ""), http.StatusCreated, &foreign)

	offered := member.call(t, server, http.MethodGet, links, "", http.StatusOK, nil)
	if !strings.Contains(offered, `"name":"Next"`) || !strings.Contains(offered, `"scope":"instance"`) || strings.Contains(offered, "Hidden") || strings.Contains(offered, fake.server.URL) {
		t.Fatalf("offered = %s, want Next and Board without their addresses", offered)
	}

	var task taskLink
	member.call(t, server, http.MethodPost, links, fmt.Sprintf(`{"integration_id":%d}`, own.ID), http.StatusCreated, &task)
	if task.ExternalID != "NT-1" || task.ExternalURL != "https://next.example/issue/NT-1" || task.State != "linked" {
		t.Fatalf("task = %+v", task)
	}
	if sent := *fake.last.Load(); !strings.Contains(sent, fmt.Sprintf("%s/web/issues/%d", settingsPublicURL, member.localIssue)) {
		t.Fatalf("request lacks the link back: %s", sent)
	}

	var conflict struct {
		Link taskLink `json:"link"`
	}
	member.call(t, server, http.MethodPost, links, fmt.Sprintf(`{"integration_id":%d}`, own.ID), http.StatusConflict, &conflict)
	if conflict.Link != task || fake.created.Load() != 1 {
		t.Fatalf("conflict = %+v after %d tasks", conflict, fake.created.Load())
	}
	member.call(t, server, http.MethodPost, links, fmt.Sprintf(`{"integration_id":%d}`, board.ID), http.StatusCreated, nil)
	member.call(t, server, http.MethodPost, links, fmt.Sprintf(`{"integration_id":%d}`, foreign.ID), http.StatusNotFound, nil)

	member.call(t, server, http.MethodDelete, fmt.Sprintf("%s/%d", links, task.ID), "", http.StatusNoContent, nil)
	member.call(t, server, http.MethodPost, links+"/attach", fmt.Sprintf(`{"url":"https://next.example/issue/NT-1","integration_id":%d}`, own.ID), http.StatusCreated, &task)
	if task.ExternalURL != "https://next.example/issue/NT-1" || fake.created.Load() != 2 {
		t.Fatalf("attached = %+v after %d tasks", task, fake.created.Load())
	}
}

func TestARefusedTaskLeavesTheIssueFreeForAnotherTry(t *testing.T) {
	server, member := startMemberServer(t, memberServerOptions{trackerNetwork: loopbackNetwork})
	owner := member.as(member.addOwner(t, server).cookie)
	fake := startFakeTracker(t)
	links := fmt.Sprintf("/api/v1/issues/%d/tracker-links", member.localIssue)
	var own struct {
		ID int64 `json:"id"`
	}
	owner.call(t, server, http.MethodPost, "/api/v1/projects/web/tracker-integrations", customTrackerBody("Next", fake.server.URL, ""), http.StatusCreated, &own)
	body := fmt.Sprintf(`{"integration_id":%d}`, own.ID)

	fake.status.Store(http.StatusForbidden)
	var failure struct {
		Error    string `json:"error"`
		Reply    string `json:"reply"`
		MayExist bool   `json:"may_exist"`
	}
	answer := member.call(t, server, http.MethodPost, links, body, http.StatusBadGateway, &failure)
	if !strings.HasPrefix(failure.Error, "http: HTTP 403: refused") || failure.Reply == "" || failure.MayExist || strings.Contains(answer, trackerToken) {
		t.Fatalf("failure = %s", answer)
	}
	fake.status.Store(http.StatusCreated)
	member.call(t, server, http.MethodPost, links, body, http.StatusCreated, nil)
}

func TestTrackerIntegrationsAreTheOwnersAlone(t *testing.T) {
	server, member := startMemberServer(t, memberServerOptions{})
	for _, path := range []string{"/api/v1/projects/web/tracker-integrations", "/api/v1/tracker-integrations"} {
		member.call(t, server, http.MethodGet, path, "", http.StatusForbidden, nil)
		member.call(t, server, http.MethodPost, path, customTrackerBody("Next", "https://next.example", ""), http.StatusForbidden, nil)
		member.call(t, server, http.MethodPut, path+"/1", customTrackerBody("Next", "https://next.example", ""), http.StatusForbidden, nil)
		member.call(t, server, http.MethodDelete, path+"/1", "", http.StatusForbidden, nil)
		member.call(t, server, http.MethodPost, path+"/1/preview", "", http.StatusForbidden, nil)
	}
	owner := member.as(member.addOwner(t, server).cookie)
	private := owner.call(t, server, http.MethodPost, "/api/v1/projects/web/tracker-integrations", customTrackerBody("Next", "http://127.0.0.1/tasks", ""), http.StatusBadRequest, nil)
	if !strings.Contains(private, "url") {
		t.Fatalf("private address = %s", private)
	}
}

func TestMCPCreatesATaskOnceAndOnlyForReachableIssues(t *testing.T) {
	server, member := startMemberServer(t, memberServerOptions{trackerNetwork: loopbackNetwork})
	owner := member.as(member.addOwner(t, server).cookie)
	fake := startFakeTracker(t)
	var own struct {
		ID int64 `json:"id"`
	}
	owner.call(t, server, http.MethodPost, "/api/v1/projects/web/tracker-integrations", customTrackerBody("Next", fake.server.URL, ""), http.StatusCreated, &own)
	session := connectMCP(t, server, createScopedAPIToken(t, server, member.cookie, writeTokenBody, "read_write").raw)

	create := map[string]any{"issue_id": member.localIssue, "integration_id": own.ID}
	fake.status.Store(http.StatusForbidden)
	if text, isError := callToolText(t, session, "create_issue_task", create); !isError || !strings.Contains(text, "HTTP 403") || strings.Contains(text, "refused for") {
		t.Fatalf("refused creation = %t %s", isError, text)
	}
	fake.status.Store(http.StatusCreated)
	assertAnswers(t, session, "create_issue_task", create, "NT-1")
	assertAnswers(t, session, "create_issue_task", create, "Nothing changed", "NT-1")
	assertAnswers(t, session, "list_issue_tasks", map[string]any{"issue_id": member.localIssue}, "NT-1", "Next")

	for tool, arguments := range map[string]map[string]any{
		"create_issue_task": {"issue_id": member.foreignIssue, "integration_id": own.ID},
		"list_issue_tasks":  {"issue_id": member.foreignIssue},
	} {
		if text, isError := callToolText(t, session, tool, arguments); !isError || !strings.Contains(text, "not found") {
			t.Errorf("%s on a foreign issue = %t %s", tool, isError, text)
		}
	}
	if fake.created.Load() != 1 {
		t.Errorf("created %d tasks, want 1", fake.created.Load())
	}
}
