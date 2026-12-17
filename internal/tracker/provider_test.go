package tracker

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/ramilS/faultline/internal/outbound"
	"github.com/ramilS/faultline/internal/platform/netguard"
)

const testToken = "tok-5e1f9c2ab7d4"

type reply struct {
	status int
	body   string
}

type exchanged struct {
	method string
	uri    string
	header http.Header
	body   []byte
}

func trackerServer(t *testing.T, replies ...reply) (string, *[]exchanged) {
	t.Helper()
	seen := &[]exchanged{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		index := len(*seen)
		*seen = append(*seen, exchanged{method: r.Method, uri: r.RequestURI, header: r.Header.Clone(), body: body})
		if index >= len(replies) {
			w.WriteHeader(http.StatusTeapot)
			return
		}
		w.WriteHeader(replies[index].status)
		_, _ = io.WriteString(w, replies[index].body)
	}))
	t.Cleanup(server.Close)
	return server.URL, seen
}

// loopbackProvider reaches an httptest server, whose loopback address the
// production client refuses.
func loopbackProvider() *HTTPProvider {
	return NewHTTPProvider(netguard.NewClient(http.DefaultTransport, RequestTimeout))
}

func decoded(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var value map[string]any
	if err := json.Unmarshal(body, &value); err != nil {
		t.Fatalf("body %s: %v", body, err)
	}
	return value
}

func TestPresetsCreateTasksInTheirTrackersOwnShape(t *testing.T) {
	draft := sampleDraft(sampleIssueURL)
	const teamID = "9cfb482a-81e3-4154-b5b9-2c805e70a02d"
	const labelID = "1cfb482a-81e3-4154-b5b9-2c805e70a02d"
	for name, test := range map[string]struct {
		kind     Kind
		settings Settings
		reply    string
		uri      string
		header   [2]string
		payload  map[string]any
		want     func(base string) ExternalRef
	}{
		"linear": {
			kind: KindLinear, settings: Settings{Team: teamID, Labels: []string{labelID}},
			reply:  `{"data":{"issueCreate":{"success":true,"issue":{"identifier":"ENG-7","url":"https://linear.app/acme/issue/ENG-7"}}}}`,
			uri:    "/",
			header: [2]string{"Authorization", testToken},
			payload: map[string]any{"query": linearCreateIssue, "variables": map[string]any{"input": map[string]any{
				"teamId": teamID, "title": draft.title(), "description": draft.markdown(), "labelIds": []any{labelID},
			}}},
			want: func(string) ExternalRef {
				return ExternalRef{ID: "ENG-7", URL: "https://linear.app/acme/issue/ENG-7"}
			},
		},
		"github": {
			kind: KindGitHub, settings: Settings{Repository: "acme/shop", Labels: []string{"bug"}},
			reply: `{"number":42,"html_url":"https://github.com/acme/shop/issues/42"}`, uri: "/repos/acme/shop/issues",
			header:  [2]string{"Authorization", "Bearer " + testToken},
			payload: map[string]any{"title": draft.title(), "body": draft.markdown(), "labels": []any{"bug"}},
			want: func(string) ExternalRef {
				return ExternalRef{ID: "42", URL: "https://github.com/acme/shop/issues/42"}
			},
		},
		"gitlab": {
			kind: KindGitLab, settings: Settings{Project: "acme/web/shop", Labels: []string{"bug", "prod"}},
			reply: `{"id":900,"iid":5,"web_url":"https://gitlab.com/acme/web/shop/-/issues/5"}`, uri: "/api/v4/projects/acme%2Fweb%2Fshop/issues",
			header:  [2]string{"PRIVATE-TOKEN", testToken},
			payload: map[string]any{"title": draft.title(), "description": draft.markdown(), "labels": "bug,prod"},
			want: func(string) ExternalRef {
				return ExternalRef{ID: "5", URL: "https://gitlab.com/acme/web/shop/-/issues/5"}
			},
		},
		"youtrack": {
			kind: KindYouTrack, settings: Settings{Project: "0-12"},
			reply: `{"idReadable":"SHOP-9","$type":"Issue"}`, uri: "/api/issues?fields=idReadable",
			header:  [2]string{"Authorization", "Bearer " + testToken},
			payload: map[string]any{"project": map[string]any{"id": "0-12"}, "summary": draft.title(), "description": draft.markdown()},
			want:    func(base string) ExternalRef { return ExternalRef{ID: "SHOP-9", URL: base + "/issue/SHOP-9"} },
		},
	} {
		t.Run(name, func(t *testing.T) {
			base, seen := trackerServer(t, reply{http.StatusCreated, test.reply})
			ref, err := loopbackProvider().Create(t.Context(), Destination{Kind: test.kind, Target: base, Secret: testToken, Settings: test.settings}, draft)
			if err != nil {
				t.Fatalf("Create = %v", err)
			}
			if want := test.want(base); ref != want {
				t.Errorf("ref = %+v, want %+v", ref, want)
			}
			if len(*seen) != 1 {
				t.Fatalf("requests = %d, want 1", len(*seen))
			}
			sent := (*seen)[0]
			if sent.method != http.MethodPost || sent.uri != test.uri {
				t.Errorf("request = %s %s, want POST %s", sent.method, sent.uri, test.uri)
			}
			if got := sent.header.Get(test.header[0]); got != test.header[1] {
				t.Errorf("%s = %q, want %q", test.header[0], got, test.header[1])
			}
			if got := decoded(t, sent.body); !reflect.DeepEqual(got, test.payload) {
				t.Errorf("payload = %v, want %v", got, test.payload)
			}
		})
	}
}

func TestJiraTakesAnAtlassianDocumentAndLinksToTheIssuePage(t *testing.T) {
	base, seen := trackerServer(t, reply{http.StatusCreated, `{"id":"10000","key":"SHOP-24","self":"https://acme.atlassian.net/rest/api/3/issue/10000"}`})
	draft := sampleDraft(sampleIssueURL)

	ref, err := loopbackProvider().Create(t.Context(), Destination{
		Kind: KindJira, Target: base, Secret: testToken,
		Settings: Settings{Project: "SHOP", Email: "dev@example.com", IssueType: "Bug", Labels: []string{"prod"}},
	}, draft)

	if err != nil || ref != (ExternalRef{ID: "SHOP-24", URL: base + "/browse/SHOP-24"}) {
		t.Fatalf("Create = %+v, %v", ref, err)
	}
	sent := (*seen)[0]
	user, password, ok := (&http.Request{Header: sent.header}).BasicAuth()
	if sent.uri != "/rest/api/3/issue" || !ok || user != "dev@example.com" || password != testToken {
		t.Fatalf("request = %s with user %q", sent.uri, user)
	}
	fields, _ := decoded(t, sent.body)["fields"].(map[string]any)
	if fields["summary"] != draft.title() || !reflect.DeepEqual(fields["project"], map[string]any{"key": "SHOP"}) ||
		!reflect.DeepEqual(fields["issuetype"], map[string]any{"name": "Bug"}) || !reflect.DeepEqual(fields["labels"], []any{"prod"}) {
		t.Fatalf("fields = %v", fields)
	}
	document, _ := fields["description"].(map[string]any)
	if document["type"] != "doc" || document["version"] != float64(1) {
		t.Fatalf("description = %v", document)
	}
	if text := string(sent.body); !strings.Contains(text, `"type":"codeBlock"`) || !strings.Contains(text, `"href":"`+sampleIssueURL+`"`) {
		t.Fatalf("description lacks the stack trace or the link back: %s", text)
	}
}

func TestKeysAreResolvedToTheIdsTheTrackersTake(t *testing.T) {
	for name, test := range map[string]struct {
		kind     Kind
		settings Settings
		found    string
		created  string
		lookup   string
		want     string
	}{
		"linear":   {KindLinear, Settings{Team: "ENG"}, `{"data":{"teams":{"nodes":[{"id":"team-uuid"}]}}}`, `{"data":{"issueCreate":{"issue":{"identifier":"ENG-1","url":"https://linear.app/i"}}}}`, "/", `"teamId":"team-uuid"`},
		"youtrack": {KindYouTrack, Settings{Project: "SHOP"}, `{"id":"0-3"}`, `{"idReadable":"SHOP-1"}`, "/api/admin/projects/SHOP?fields=id", `"project":{"id":"0-3"}`},
	} {
		t.Run(name, func(t *testing.T) {
			base, seen := trackerServer(t, reply{http.StatusOK, test.found}, reply{http.StatusOK, test.created})
			_, err := loopbackProvider().Create(t.Context(), Destination{Kind: test.kind, Target: base, Secret: testToken, Settings: test.settings}, sampleDraft(""))
			if err != nil || len(*seen) != 2 {
				t.Fatalf("Create = %v after %d requests", err, len(*seen))
			}
			if (*seen)[0].uri != test.lookup || !strings.Contains(string((*seen)[1].body), test.want) {
				t.Fatalf("lookup %s, then %s; want %s", (*seen)[0].uri, (*seen)[1].body, test.want)
			}
		})
	}
}

func TestAnUnknownKeyCreatesNothing(t *testing.T) {
	for name, test := range map[string]struct {
		kind     Kind
		settings Settings
		reply    reply
	}{
		"linear team":         {KindLinear, Settings{Team: "NOPE"}, reply{http.StatusOK, `{"data":{"teams":{"nodes":[]}}}`}},
		"youtrack project":    {KindYouTrack, Settings{Project: "NOPE"}, reply{http.StatusOK, `{}`}},
		"linear server error": {KindLinear, Settings{Team: "ENG"}, reply{http.StatusBadGateway, ``}},
		"lookup server error": {KindYouTrack, Settings{Project: "SHOP"}, reply{http.StatusBadGateway, ``}},
	} {
		t.Run(name, func(t *testing.T) {
			base, seen := trackerServer(t, test.reply)
			_, err := loopbackProvider().Create(t.Context(), Destination{Kind: test.kind, Target: base, Secret: testToken, Settings: test.settings}, sampleDraft(""))
			failure, ok := errors.AsType[*CreateError](err)
			if !ok || failure.MayExist || len(*seen) != 1 {
				t.Fatalf("Create = %v after %d requests, want a certain failure after the lookup", err, len(*seen))
			}
		})
	}
}

func TestACustomTrackerGetsTheTemplateHeadersAndMethod(t *testing.T) {
	base, seen := trackerServer(t, reply{http.StatusOK, `{"data":{"key":"NT/7"}}`})
	ref, err := loopbackProvider().Create(t.Context(), Destination{
		Kind: KindHTTP, Target: base + "/tasks?board=3", Secret: testToken,
		Headers:      []outbound.Header{{Name: "X-Board", Value: "core"}},
		BodyTemplate: `{"name":{{json .Title}},"seen":{{.TimesSeen}}}`,
		Settings:     Settings{Method: http.MethodPut, IDPointer: "/data/key", URLPointer: "/url", URLTemplate: "https://next.example/issue/{{.ID}}"},
	}, sampleDraft(sampleIssueURL))
	if err != nil || ref != (ExternalRef{ID: "NT/7", URL: "https://next.example/issue/NT%2F7"}) {
		t.Fatalf("Create = %+v, %v", ref, err)
	}
	sent := (*seen)[0]
	if sent.method != http.MethodPut || sent.uri != "/tasks?board=3" || sent.header.Get("X-Board") != "core" || sent.header.Get("Authorization") != "Bearer "+testToken {
		t.Fatalf("request = %+v", sent)
	}
	if got := decoded(t, sent.body); got["name"] != sampleDraft("").title() || got["seen"] != float64(128) {
		t.Fatalf("payload = %v", got)
	}
}

func TestACustomHeaderReplacesTheBearerToken(t *testing.T) {
	base, seen := trackerServer(t, reply{http.StatusOK, `{"id":1}`})
	_, err := loopbackProvider().Create(t.Context(), Destination{
		Kind: KindHTTP, Target: base, Secret: testToken, Headers: []outbound.Header{{Name: "Authorization", Value: "Token abc"}},
		Settings: Settings{Method: http.MethodPost, IDPointer: "/id", URLPointer: "/url"},
	}, sampleDraft(""))
	if err != nil || !reflect.DeepEqual((*seen)[0].header["Authorization"], []string{"Token abc"}) {
		t.Fatalf("Create = %v, Authorization = %v", err, (*seen)[0].header["Authorization"])
	}
}

func TestOnlyAWebAddressBecomesATaskLink(t *testing.T) {
	base, _ := trackerServer(t, reply{http.StatusOK, `{"id":1,"url":"javascript:alert(1)"}`})
	ref, err := loopbackProvider().Create(t.Context(), Destination{
		Kind: KindHTTP, Target: base, Settings: Settings{Method: http.MethodPost, IDPointer: "/id", URLPointer: "/url"},
	}, sampleDraft(""))
	if err != nil || ref != (ExternalRef{ID: "1"}) {
		t.Fatalf("Create = %+v, %v; want the id without a link", ref, err)
	}
}

func TestRefusalsSayWhetherTheTaskMayExist(t *testing.T) {
	github := Destination{Kind: KindGitHub, Secret: testToken, Settings: Settings{Repository: "acme/shop"}}
	linear := Destination{Kind: KindLinear, Secret: testToken, Settings: Settings{Team: "9cfb482a-81e3-4154-b5b9-2c805e70a02d"}}
	for name, test := range map[string]struct {
		destination Destination
		reply       reply
		summary     string
		reason      string
		mayExist    bool
	}{
		"refused token":      {github, reply{http.StatusUnauthorized, `{"message":"Bad credentials"}`}, "github: HTTP 401", "Bad credentials", false},
		"field errors":       {github, reply{http.StatusUnprocessableEntity, `{"errors":{"issuetype":"is required"}}`}, "github: HTTP 422", "issuetype: is required", false},
		"server error":       {github, reply{http.StatusBadGateway, `<html>`}, "github: HTTP 502", "", true},
		"unreadable success": {github, reply{http.StatusOK, `<html>login</html>`}, "github: HTTP 200, but the answer names no task", "", true},
		"graphql error":      {linear, reply{http.StatusOK, `{"errors":[{"message":"Entity not found"}],"data":null}`}, "linear: the request was refused", "Entity not found", false},
		"redirect":           {github, reply{http.StatusFound, ``}, "github: HTTP 302", "", false},
	} {
		t.Run(name, func(t *testing.T) {
			base, _ := trackerServer(t, test.reply)
			test.destination.Target = base
			_, err := loopbackProvider().Create(t.Context(), test.destination, sampleDraft(""))
			failure, ok := errors.AsType[*CreateError](err)
			if !ok {
				t.Fatalf("Create = %v, want a CreateError", err)
			}
			if failure.Summary != test.summary || failure.Reason != test.reason || failure.MayExist != test.mayExist {
				t.Fatalf("failure = %+v", failure)
			}
		})
	}
}

func TestARefusalNeverRepeatsACredential(t *testing.T) {
	const headerValue = "hdr-77aa88bb99cc"
	jira := Destination{Kind: KindJira, Secret: testToken, Settings: Settings{Project: "SHOP", Email: "dev@example.com", IssueType: "Task"}}
	custom := Destination{
		Kind: KindHTTP, Secret: testToken, Headers: []outbound.Header{{Name: "X-Key", Value: headerValue}},
		Settings: Settings{Method: http.MethodPost, IDPointer: "/id", URLPointer: "/url"},
	}
	for name, destination := range map[string]Destination{"jira": jira, "custom": custom} {
		t.Run(name, func(t *testing.T) {
			echo := `{"message":"denied ` + testToken + ` ` + headerValue + ` ` + jiraCredentials(jira) + `"}`
			base, _ := trackerServer(t, reply{http.StatusForbidden, echo})
			destination.Target = base
			_, err := loopbackProvider().Create(t.Context(), destination, sampleDraft(""))
			failure, ok := errors.AsType[*CreateError](err)
			if !ok || failure.Reply == "" {
				t.Fatalf("Create = %v, want a CreateError with the reply", err)
			}
			secrets := []string{testToken}
			if destination.Kind == KindJira {
				secrets = append(secrets, jiraCredentials(jira))
			} else {
				secrets = append(secrets, headerValue)
			}
			for _, secret := range secrets {
				if strings.Contains(failure.Error()+failure.Reply, secret) {
					t.Errorf("failure repeats %q: %+v", secret, failure)
				}
			}
		})
	}
}

func TestAnAddressTheNetworkForbidsIsRefusedWithoutARequest(t *testing.T) {
	base, seen := trackerServer(t, reply{http.StatusOK, `{"id":1}`})
	guarded := NewHTTPProvider(netguard.NewClient(netguard.Transport(netguard.Policy{}), RequestTimeout))
	_, err := guarded.Create(t.Context(), Destination{
		Kind: KindHTTP, Target: base, Settings: Settings{Method: http.MethodPost, IDPointer: "/id", URLPointer: "/url"},
	}, sampleDraft(""))
	failure, ok := errors.AsType[*CreateError](err)
	if !ok || failure.MayExist || len(*seen) != 0 {
		t.Fatalf("Create = %v after %d requests, want a certain failure and no request", err, len(*seen))
	}
}
