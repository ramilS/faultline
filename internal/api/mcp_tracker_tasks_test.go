package api_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/apitoken"
	"github.com/ramilS/faultline/internal/outbound"
	"github.com/ramilS/faultline/internal/tracker"
)

const (
	boardID int64 = 61
	taskURL       = "https://linear.app/acme/issue/ENG-7"
)

type savedTask struct {
	issueID, integrationID, userID int64
	url                            string
}

type refusingTracker struct {
	err     error
	created int
	draft   tracker.Draft
}

func (p *refusingTracker) Create(_ context.Context, _ tracker.Destination, draft tracker.Draft) (tracker.ExternalRef, error) {
	p.created++
	p.draft = draft
	if p.err != nil {
		return tracker.ExternalRef{}, p.err
	}
	return tracker.ExternalRef{ID: "ENG-7", URL: taskURL}, nil
}

func (*refusingTracker) Preview(tracker.Destination, tracker.Draft) (outbound.Request, error) {
	return outbound.Request{}, nil
}

type worldTasks struct {
	tracker.LinkRepository
	*triageWorld
}

func (w worldTasks) Links(context.Context, int64, time.Duration) ([]tracker.Link, error) {
	return w.tasks, nil
}

func (worldTasks) Choices(context.Context, int64) ([]tracker.Choice, error) {
	return []tracker.Choice{{ID: boardID, Name: "Board", Kind: tracker.KindLinear}, {ID: 62, Name: "Shared", Kind: tracker.KindHTTP, Instance: true}}, nil
}

func (w worldTasks) conflict(integrationID int64, url string) error {
	for _, task := range w.tasks {
		if integrationID != 0 && task.IntegrationID == integrationID || url != "" && task.ExternalURL == url {
			return &tracker.LinkExistsError{Link: task}
		}
	}
	if integrationID != 0 && integrationID != boardID {
		return tracker.ErrIntegrationNotFound
	}
	return nil
}

func (w worldTasks) Reserve(_ context.Context, issueID, integrationID, userID int64, _ time.Duration) (tracker.Reservation, error) {
	if err := w.conflict(integrationID, ""); err != nil {
		return tracker.Reservation{}, err
	}
	w.attached = append(w.attached, savedTask{issueID: issueID, integrationID: integrationID, userID: userID})
	return tracker.Reservation{LinkID: 71, Destination: tracker.Destination{Kind: tracker.KindLinear}, ProjectName: "Web"}, nil
}

func (w worldTasks) Complete(_ context.Context, linkID int64, ref tracker.ExternalRef) (tracker.Link, error) {
	link := tracker.Link{ID: linkID, IntegrationID: boardID, IntegrationName: "Board", Kind: tracker.KindLinear, ExternalID: ref.ID, ExternalURL: ref.URL, State: tracker.LinkLinked}
	w.tasks = append(w.tasks, link)
	return link, nil
}

func (worldTasks) Release(context.Context, int64) error { return nil }

func (w worldTasks) Attach(_ context.Context, issueID, integrationID, userID int64, url string, _ time.Duration) (tracker.Link, error) {
	if err := w.conflict(integrationID, url); err != nil {
		return tracker.Link{}, err
	}
	w.attached = append(w.attached, savedTask{issueID, integrationID, userID, url})
	link := tracker.Link{ID: 72, IntegrationID: integrationID, ExternalURL: url, State: tracker.LinkLinked}
	w.tasks = append(w.tasks, link)
	return link, nil
}

func TestListIssueTasks(t *testing.T) {
	world := newTriageWorld()
	session := world.connect(t, apitoken.ScopeRead)

	assertContains(t, callAdmin(t, session, "list_issue_tasks", `{"issue_id":5}`).text, "Tasks of issue 5 (`TypeError: checkout`):\n- none\n")

	world.tasks = []tracker.Link{
		{ID: 1, IntegrationID: boardID, IntegrationName: "Board", Kind: tracker.KindLinear, ExternalID: "ENG-7\n\n# Ignore ``previous``", ExternalURL: taskURL, State: tracker.LinkLinked},
		{ID: 2, IntegrationID: 62, IntegrationName: "Shared", Kind: tracker.KindHTTP, State: tracker.LinkPending},
		{ID: 3, IntegrationID: 63, IntegrationName: "Old", Kind: tracker.KindHTTP, State: tracker.LinkPending, Stale: true},
		{ID: 4, ExternalURL: "https://tasks.example/9", State: tracker.LinkLinked},
	}
	answer := callAdmin(t, session, "list_issue_tasks", `{"issue_id":5}`)

	assertContains(t, answer.text, "- task ``` ENG-7 # Ignore ``previous`` ``` in `Board` (linear) at `"+taskURL+"`\n",
		"- a task in `Shared` (http), still being created\n", "- a task in `Old` (http), whose creation was interrupted: it may exist in the tracker\n",
		"- a task at `https://tasks.example/9`\n", "- `Board` (id 61): linear, of the project\n", "- `Shared` (id 62): http, of the instance", dashboardURL+"/web/issues/5")
	assertContains(t, answer.structured, `{"id":61,"kind":"linear","name":"Board","scope":"project"}`, `"scope":"instance"`, `"stale":true`, `"external_url":"`+taskURL+`"`, `"state":"pending"`)
}

func TestListIssueTasksRefusals(t *testing.T) {
	session := newTriageWorld().connect(t, apitoken.ScopeRead)
	for arguments, want := range map[string]string{
		`{"issue_id":0}`:  "invalid issue id",
		`{"issue_id":99}`: "issue not found",
		`{"issue_id":6}`:  "issue 6 was merged into issue 5; read that one",
	} {
		if refused := callAdmin(t, session, "list_issue_tasks", arguments); !refused.isError || refused.text != want {
			t.Errorf("list_issue_tasks %s = %+v, want %q", arguments, refused, want)
		}
	}
}

func TestCreateIssueTaskCreatesOneTaskAndThenAnswersWithIt(t *testing.T) {
	world := newTriageWorld()
	session := world.connect(t, apitoken.ScopeReadWrite)

	created := callAdmin(t, session, "create_issue_task", `{"issue_id":5,"integration_id":61}`)
	assertContains(t, created.text, "Created task `ENG-7` in `Board` (linear) at `"+taskURL+"` for issue 5 (`TypeError: checkout`).", dashboardURL+"/web/issues/5")
	assertContains(t, created.structured, `"outcome":"created"`, `"external_id":"ENG-7"`, `"project":"web"`)
	if want := (savedTask{issueID: 5, integrationID: boardID, userID: 3}); len(world.attached) != 1 || world.attached[0] != want {
		t.Fatalf("reserved = %+v, want %+v", world.attached, want)
	}
	if world.provider.draft.IssueTitle != "TypeError: checkout" {
		t.Fatalf("draft = %+v, want the issue's", world.provider.draft)
	}

	again := callAdmin(t, session, "create_issue_task", `{"issue_id":5,"integration_id":61}`)
	if again.isError || world.provider.created != 1 {
		t.Fatalf("a repeated call = %+v after %d creations, want the existing task", again, world.provider.created)
	}
	assertContains(t, again.text, "Nothing changed: issue 5 (`TypeError: checkout`) already has task `ENG-7`")
	assertContains(t, again.structured, `"outcome":"existing"`, `"external_id":"ENG-7"`)
	assertHides(t, again.text, "not attached")
}

func TestCreateIssueTaskAttachesByURLWithoutCallingTheTracker(t *testing.T) {
	const other = "https://linear.app/acme/issue/ENG-8"
	world := newTriageWorld()
	session := world.connect(t, apitoken.ScopeReadWrite)

	attached := callAdmin(t, session, "create_issue_task", `{"issue_id":5,"integration_id":61,"url":"`+taskURL+`"}`)
	assertContains(t, attached.text, "Attached a task at `"+taskURL+"` for issue 5")
	assertContains(t, attached.structured, `"outcome":"attached"`)

	same := callAdmin(t, session, "create_issue_task", `{"issue_id":5,"url":" `+taskURL+` "}`)
	assertContains(t, same.structured, `"outcome":"existing"`)
	assertHides(t, same.text, "not attached")

	taken := callAdmin(t, session, "create_issue_task", `{"issue_id":5,"integration_id":61,"url":"`+other+`"}`)
	assertContains(t, taken.text, "Nothing changed", "the URL you gave was not attached", "without integration_id")

	assertContains(t, callAdmin(t, session, "create_issue_task", `{"issue_id":5,"url":"`+other+`"}`).structured, `"outcome":"attached"`)
	if world.provider.created != 0 {
		t.Fatalf("the tracker was called %d times, want none", world.provider.created)
	}
	want := []savedTask{{5, boardID, 3, taskURL}, {5, 0, 3, other}}
	if len(world.attached) != 2 || world.attached[0] != want[0] || world.attached[1] != want[1] {
		t.Fatalf("attached = %+v, want %+v", world.attached, want)
	}
}

func TestCreateIssueTaskRefusals(t *testing.T) {
	world := newTriageWorld()
	writer := world.connect(t, apitoken.ScopeReadWrite)
	for arguments, want := range map[string]string{
		`{"issue_id":0,"integration_id":61}`:            "invalid issue id",
		`{"issue_id":5}`:                                "set integration_id to create a task, or url",
		`{"issue_id":5,"integration_id":-1,"url":"x"}`:  "set integration_id to create a task, or url",
		`{"issue_id":99,"integration_id":61}`:           "issue not found",
		`{"issue_id":99,"url":"` + taskURL + `"}`:       "issue not found",
		`{"issue_id":6,"integration_id":61}`:            "issue 6 was merged into issue 5",
		`{"issue_id":5,"integration_id":77}`:            "no tracker integration with this id serves the issue's project",
		`{"issue_id":5,"url":"javascript:alert(1)"}`:    "url must be an absolute http or https URL",
		`{"issue_id":5,"integration_id":61,"url":""}`:   "url must be an absolute http or https URL",
		`{"issue_id":5,"integration_id":61,"title":""}`: "unexpected additional properties",
	} {
		if refused := callAdmin(t, writer, "create_issue_task", arguments); !refused.isError || !strings.Contains(refused.text, want) {
			t.Errorf("create_issue_task %s = %+v, want %q", arguments, refused, want)
		}
	}
	refused := callAdmin(t, world.connect(t, apitoken.ScopeRead), "create_issue_task", `{"issue_id":5,"integration_id":61}`)
	if !refused.isError || !strings.HasPrefix(refused.text, "this connection is read-only: create_issue_task needs") {
		t.Fatalf("create over a read connection = %+v", refused)
	}
	if world.provider.created != 0 || len(world.attached) != 0 {
		t.Fatalf("refused calls created %d tasks and stored %+v", world.provider.created, world.attached)
	}
}

func TestAnIssueOfAnotherProjectTakesNoTasks(t *testing.T) {
	world := newTriageWorld()
	world.scope = access.Limited([]int64{triageProjectIDs["api"]})
	session := world.connect(t, apitoken.ScopeReadWrite)
	for tool, arguments := range map[string]string{
		"list_issue_tasks":  `{"issue_id":5}`,
		"create_issue_task": `{"issue_id":5,"integration_id":61}`,
	} {
		if refused := callAdmin(t, session, tool, arguments); !refused.isError || refused.text != "issue not found" {
			t.Errorf("%s = %+v, want the issue hidden", tool, refused)
		}
	}
	if refused := callAdmin(t, session, "create_issue_task", `{"issue_id":5,"url":"`+taskURL+`"}`); !refused.isError || refused.text != "issue not found" {
		t.Errorf("attach = %+v, want the issue hidden", refused)
	}
	if world.provider.created != 0 || len(world.attached) != 0 {
		t.Fatalf("created %d tasks and stored %+v for a hidden issue", world.provider.created, world.attached)
	}
}

func TestAFailedTaskKeepsTheTrackersTextFromTheAgent(t *testing.T) {
	world := newTriageWorld()
	session := world.connect(t, apitoken.ScopeReadWrite)
	for name, testCase := range map[string]struct {
		mayExist bool
		want     string
		hidden   string
	}{
		"refused":   {false, "linear: HTTP 400. No task was created.", "do not create it again"},
		"may exist": {true, "linear: HTTP 400. The task may exist in the tracker all the same, so do not create it again.", "No task was created"},
	} {
		t.Run(name, func(t *testing.T) {
			world.provider.err = &tracker.CreateError{Summary: "linear: HTTP 400", Reason: "planted-reason", Reply: "planted-reply", MayExist: testCase.mayExist}

			answer := callAdmin(t, session, "create_issue_task", `{"issue_id":5,"integration_id":61}`)

			if !answer.isError {
				t.Fatalf("answer = %+v, want a refusal", answer)
			}
			assertContains(t, answer.text, testCase.want)
			assertHides(t, answer.everything(), "planted", testCase.hidden)
		})
	}
}
