package ingest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ramilS/faultline/internal/inboundfilter"
)

const legacyCSPBody = `{"csp-report":{
	"document-uri":"https://shop.example.com/checkout?step=2",
	"referrer":"https://shop.example.com/cart",
	"violated-directive":"script-src-elem",
	"effective-directive":"script-src-elem",
	"original-policy":"script-src 'self'; report-uri /api/1/security/?sentry_key=k",
	"disposition":"enforce",
	"blocked-uri":"https://evil.example.net/x.js?session=abc",
	"status-code":200,
	"source-file":"https://shop.example.com/app.js",
	"line-number":"12",
	"column-number":7
}}`

const reportingAPIBody = `[
	{"type":"csp-violation","age":10,"url":"https://shop.example.com/a","user_agent":"Mozilla/5.0 Firefox/130.0",
	 "body":{"blockedURL":"https://cdn.example.org/lib.js","effectiveDirective":"script-src-elem","originalPolicy":"script-src 'self'",
	         "disposition":"report","statusCode":200,"sourceFile":"https://shop.example.com/a.js","lineNumber":3,"columnNumber":9,"sample":""}},
	{"type":"deprecation","url":"https://shop.example.com/a","body":{"id":"x"}},
	{"type":"csp-violation","url":"https://shop.example.com/b","body":{"documentURL":"https://shop.example.com/b","blockedURL":"inline","effectiveDirective":"style-src-elem"}}
]`

func newSecurityReportRequest(contentType, body string) *http.Request {
	request := httptest.NewRequest(http.MethodPost, "/api/1/security/?sentry_key="+testPublicKey+"&sentry_environment=staging&sentry_release=web%401.2.0", strings.NewReader(body))
	request.SetPathValue("project_id", "1")
	request.Header.Set("Content-Type", contentType)
	request.Header.Set("User-Agent", "Mozilla/5.0 Chrome/131.0")
	return request
}

func newSecurityHandler(dispatch Dispatcher, settings SettingsLookup, key KeyInfo) *Handler {
	return NewHandlerWithOptions(HandlerOptions{
		Store: &fakeKeyStore{info: key}, Now: (&testClock{now: cacheBase}).Now,
		Dispatch: dispatch, Settings: settings, ReportError: func(error) {},
	})
}

func serveSecurity(t *testing.T, handler *Handler, request *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	recorder := httptest.NewRecorder()
	handler.ServeSecurity(recorder, request)
	return recorder
}

func payloadObject(t *testing.T, payload []byte) map[string]any {
	t.Helper()
	var object map[string]any
	if err := json.Unmarshal(payload, &object); err != nil {
		t.Fatalf("decode payload %s: %v", payload, err)
	}
	return object
}

func TestServeSecurityTurnsAReportURIBodyIntoAnEvent(t *testing.T) {
	dispatched := &dispatchRecorder{}
	recorder := serveSecurity(t, newSecurityHandler(dispatched.dispatch, nil, generousKey()), newSecurityReportRequest("application/csp-report", legacyCSPBody))

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", recorder.Code, recorder.Body)
	}
	calls := dispatched.snapshot()
	if len(calls) != 1 {
		t.Fatalf("dispatch calls = %d, want 1", len(calls))
	}
	item := calls[0].item
	if item.Title != "Blocked 'script' from 'evil.example.net'" || item.Row.Environment != "staging" || item.Release != "web@1.2.0" {
		t.Fatalf("title/environment/release = %q/%q/%q", item.Title, item.Row.Environment, item.Release)
	}
	if item.Tags["effective-directive"] != "script-src-elem" || item.Tags["blocked-uri"] != "https://evil.example.net/x.js" || item.Tags["blocked-host"] != "evil.example.net" {
		t.Fatalf("tags = %v", item.Tags)
	}
	payload := payloadObject(t, item.Row.Payload)
	if payload["logger"] != "csp" {
		t.Fatalf("logger = %v", payload["logger"])
	}
	csp, _ := payload["csp"].(map[string]any)
	want := map[string]any{
		"effective_directive": "script-src-elem", "document_uri": "https://shop.example.com/checkout?step=2",
		"source_file": "https://shop.example.com/app.js", "line_number": float64(12), "column_number": float64(7),
		"status_code": float64(200), "disposition": "enforce", "violated_directive": "script-src-elem",
	}
	for key, value := range want {
		if csp[key] != value {
			t.Fatalf("csp[%q] = %v, want %v (csp = %v)", key, csp[key], value, csp)
		}
	}
	request, _ := payload["request"].(map[string]any)
	headers, _ := request["headers"].(map[string]any)
	if request["url"] != "https://shop.example.com/checkout?step=2" || headers["User-Agent"] != "Mozilla/5.0 Chrome/131.0" || headers["Referer"] != "https://shop.example.com/cart" {
		t.Fatalf("request = %v", request)
	}
}

func TestServeSecurityTurnsEveryCSPViolationOfAReportingAPIBatchIntoAnEvent(t *testing.T) {
	dispatched := &dispatchRecorder{}
	recorder := serveSecurity(t, newSecurityHandler(dispatched.dispatch, nil, generousKey()), newSecurityReportRequest("application/reports+json", reportingAPIBody))

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", recorder.Code, recorder.Body)
	}
	calls := dispatched.snapshot()
	if len(calls) != 2 {
		t.Fatalf("dispatch calls = %d, want 2 (the deprecation report is skipped)", len(calls))
	}
	if calls[0].item.Title != "Blocked 'script' from 'cdn.example.org'" || calls[1].item.Title != "Blocked 'style' or 'link' element" {
		t.Fatalf("titles = %q, %q", calls[0].item.Title, calls[1].item.Title)
	}
	first := payloadObject(t, calls[0].item.Row.Payload)
	csp, _ := first["csp"].(map[string]any)
	request, _ := first["request"].(map[string]any)
	headers, _ := request["headers"].(map[string]any)
	if csp["document_uri"] != "https://shop.example.com/a" || csp["line_number"] != float64(3) || csp["source_file"] != "https://shop.example.com/a.js" {
		t.Fatalf("csp = %v, want the report url as document_uri and the camelCase body fields", csp)
	}
	if headers["User-Agent"] != "Mozilla/5.0 Firefox/130.0" {
		t.Fatalf("user agent = %v, want the report's own user_agent", headers["User-Agent"])
	}
}

func TestServeSecurityRefusesWithoutAServerError(t *testing.T) {
	const unknownKey = "0000000000000000000000000000beef"
	for _, testCase := range []struct {
		name        string
		key         string
		contentType string
		body        string
		want        int
		rejection   Rejection
	}{
		{"unknown key", unknownKey, "application/csp-report", legacyCSPBody, http.StatusUnauthorized, RejectionAuth},
		{"no key", "", "application/csp-report", legacyCSPBody, http.StatusUnauthorized, RejectionAuth},
		{"body over the cap", testPublicKey, "application/csp-report", `{"csp-report":{"blocked-uri":"` + strings.Repeat("a", MaxSecurityReportBytes) + `"}}`, http.StatusRequestEntityTooLarge, RejectionSize},
		{"garbage", testPublicKey, "application/csp-report", "\x00not json{", http.StatusBadRequest, RejectionParse},
		{"empty body", testPublicKey, "application/csp-report", "", http.StatusBadRequest, RejectionParse},
		{"json that is no report", testPublicKey, "application/json", `{"hello":"world"}`, http.StatusBadRequest, RejectionParse},
		{"report without a known directive", testPublicKey, "application/csp-report", `{"csp-report":{"violated-directive":"made-up","blocked-uri":"https://a.example"}}`, http.StatusBadRequest, RejectionParse},
		{"wrong content type", testPublicKey, "text/plain", legacyCSPBody, http.StatusUnsupportedMediaType, RejectionParse},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			dispatched := &dispatchRecorder{}
			observer := &recordingObserver{}
			store := &fakeKeyStore{info: generousKey()}
			if testCase.key == unknownKey {
				store = &fakeKeyStore{err: ErrKeyNotFound}
			}
			handler := NewHandlerWithOptions(HandlerOptions{
				Store: store, Now: (&testClock{now: cacheBase}).Now,
				Dispatch: dispatched.dispatch, Observer: observer, ReportError: func(error) {},
			})
			request := httptest.NewRequest(http.MethodPost, "/api/1/security/?sentry_key="+testCase.key, strings.NewReader(testCase.body))
			request.SetPathValue("project_id", "1")
			request.Header.Set("Content-Type", testCase.contentType)

			recorder := serveSecurity(t, handler, request)

			if recorder.Code != testCase.want || len(dispatched.snapshot()) != 0 {
				t.Fatalf("status = %d, want %d; dispatched %d: %s", recorder.Code, testCase.want, len(dispatched.snapshot()), recorder.Body)
			}
			if len(observer.outcomes) != 1 || observer.outcomes[0].Rejection != testCase.rejection {
				t.Fatalf("observed = %+v, want rejection %q", observer.outcomes, testCase.rejection)
			}
		})
	}
}

func TestServeSecurityGroupsByDirectiveAndBlockedSource(t *testing.T) {
	report := func(directive, blocked, document string) string {
		return `{"csp-report":{"effective-directive":"` + directive + `","blocked-uri":"` + blocked + `","document-uri":"` + document + `"}}`
	}
	fingerprint := func(body string) string {
		t.Helper()
		dispatched := &dispatchRecorder{}
		recorder := serveSecurity(t, newSecurityHandler(dispatched.dispatch, nil, generousKey()), newSecurityReportRequest("application/csp-report", body))
		calls := dispatched.snapshot()
		if recorder.Code != http.StatusOK || len(calls) != 1 {
			t.Fatalf("status = %d, dispatched %d: %s", recorder.Code, len(calls), recorder.Body)
		}
		return calls[0].item.Row.Fingerprint
	}

	base := fingerprint(report("script-src-elem", "https://evil.example.net/a.js", "https://shop.example.com/"))
	for _, testCase := range []struct {
		name string
		body string
		same bool
	}{
		{"another path and page on the same host", report("script-src-elem", "https://evil.example.net/b.js?v=2", "https://shop.example.com/other"), true},
		{"another host", report("script-src-elem", "https://other.example.net/a.js", "https://shop.example.com/"), false},
		{"another directive", report("img-src", "https://evil.example.net/a.js", "https://shop.example.com/"), false},
		{"the same host on another port", report("script-src-elem", "https://evil.example.net:8443/a.js", "https://shop.example.com/"), false},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			if got := fingerprint(testCase.body); (got == base) != testCase.same {
				t.Fatalf("same group = %v, want %v", got == base, testCase.same)
			}
		})
	}

	inline := fingerprint(report("script-src", "inline", "https://shop.example.com/"))
	if inline == fingerprint(report("script-src", "eval", "https://shop.example.com/")) {
		t.Fatal("inline and eval script violations share a group")
	}
}

func TestServeSecurityDropsBrowserExtensionNoise(t *testing.T) {
	for _, testCase := range []struct {
		name     string
		body     string
		wantKept int
	}{
		{"chrome extension stripped to its scheme", `{"csp-report":{"effective-directive":"script-src","blocked-uri":"chrome-extension","document-uri":"https://shop.example.com/"}}`, 0},
		{"moz extension source file", `{"csp-report":{"effective-directive":"script-src","blocked-uri":"inline","source-file":"moz-extension://abc/content.js","document-uri":"https://shop.example.com/"}}`, 0},
		{"safari web extension url", `{"csp-report":{"effective-directive":"img-src","blocked-uri":"safari-web-extension://x/icon.png","document-uri":"https://shop.example.com/"}}`, 0},
		{"about page", `{"csp-report":{"effective-directive":"img-src","blocked-uri":"about","document-uri":"https://shop.example.com/"}}`, 0},
		{"a site resource", `{"csp-report":{"effective-directive":"script-src","blocked-uri":"https://evil.example.net/x.js","document-uri":"https://shop.example.com/"}}`, 1},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			dispatched := &dispatchRecorder{}
			recorder := serveSecurity(t, newSecurityHandler(dispatched.dispatch, nil, generousKey()), newSecurityReportRequest("application/csp-report", testCase.body))

			if recorder.Code != http.StatusOK || len(dispatched.snapshot()) != testCase.wantKept {
				t.Fatalf("status = %d, dispatched %d, want %d", recorder.Code, len(dispatched.snapshot()), testCase.wantKept)
			}
		})
	}
}

func TestServeSecurityAppliesTheProjectInboundFilters(t *testing.T) {
	for _, testCase := range []struct {
		name     string
		filters  inboundfilter.Config
		wantKept int
	}{
		{"an environment rule drops the report", inboundfilter.Config{Rules: []inboundfilter.Rule{{ID: "00000000000000a1", Kind: inboundfilter.KindEnvironment, Mode: inboundfilter.ModeGlob, Pattern: "staging"}}}, 0},
		{"a rule for another environment keeps it", inboundfilter.Config{Rules: []inboundfilter.Rule{{ID: "00000000000000a1", Kind: inboundfilter.KindEnvironment, Mode: inboundfilter.ModeGlob, Pattern: "production"}}}, 1},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			dispatched := &dispatchRecorder{}
			drops := map[string]int{}
			settings := func(context.Context, int64) (ProjectSettings, error) {
				return ProjectSettings{Filters: testCase.filters}, nil
			}
			handler := NewHandlerWithOptions(HandlerOptions{
				Store: &fakeKeyStore{info: generousKey()}, Now: (&testClock{now: cacheBase}).Now,
				Dispatch: dispatched.dispatch, Settings: settings, ReportError: func(error) {},
				Drops: func(_ int64, key string) { drops[key]++ },
			})

			recorder := serveSecurity(t, handler, newSecurityReportRequest("application/csp-report", legacyCSPBody))

			if recorder.Code != http.StatusOK || len(dispatched.snapshot()) != testCase.wantKept || len(drops) != 1-testCase.wantKept {
				t.Fatalf("status = %d, dispatched %d, drops %v", recorder.Code, len(dispatched.snapshot()), drops)
			}
		})
	}
}

func TestServeSecurityScrubsTheStoredReport(t *testing.T) {
	dispatched := &dispatchRecorder{}
	body := `{"csp-report":{"effective-directive":"script-src","blocked-uri":"inline","document-uri":"https://shop.example.com/","script-sample":"pay(4111 1111 1111 1111)"}}`

	serveSecurity(t, newSecurityHandler(dispatched.dispatch, nil, generousKey()), newSecurityReportRequest("application/csp-report", body))

	calls := dispatched.snapshot()
	if len(calls) != 1 {
		t.Fatalf("dispatch calls = %d, want 1", len(calls))
	}
	if payload := string(calls[0].item.Row.Payload); strings.Contains(payload, "4111") || !strings.Contains(payload, "[Filtered]") {
		t.Fatalf("payload = %s, want the card number filtered", payload)
	}
}

func TestServeSecurityChargesEveryViolationAgainstTheRateLimit(t *testing.T) {
	for _, testCase := range []struct {
		name  string
		burst int
		want  int
	}{
		{"two violations over a burst of one", 1, http.StatusTooManyRequests},
		{"two violations within a burst of two", 2, http.StatusOK},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			key := KeyInfo{ProjectID: 1, PublicKey: testPublicKey, RateLimitRPS: 1, RateLimitBurst: testCase.burst}
			recorder := serveSecurity(t, newSecurityHandler(nil, nil, key), newSecurityReportRequest("application/reports+json", reportingAPIBody))

			if recorder.Code != testCase.want {
				t.Fatalf("status = %d, want %d: %s", recorder.Code, testCase.want, recorder.Body)
			}
		})
	}
}

func TestCSPMessageMatchesRelayWording(t *testing.T) {
	for _, testCase := range []struct {
		directive string
		blocked   string
		want      string
	}{
		{"script-src", "inline", "Blocked unsafe inline 'script'"},
		{"script-src", "eval", "Blocked unsafe eval() 'script'"},
		{"script-src", "", "Blocked unsafe (eval() or inline) 'script'"},
		{"style-src", "self", "Blocked inline 'style'"},
		{"style-src-attr", "'self'", "Blocked style attribute"},
		{"style-src-elem", "inline", "Blocked 'style' or 'link' element"},
		{"frame-ancestors", "", "Blocked inline 'frame-ancestors'"},
		{"img-src", "https://google.com/a.png", "Blocked 'image' from 'google.com'"},
		{"script-src", "data", "Blocked 'script' from 'data:'"},
		{"style-src", "http://notlocalhost:8000/lol.css", "Blocked 'style' from 'notlocalhost:8000'"},
		{"form-action", "https://pay.example/submit", "Blocked 'form' action to 'pay.example'"},
		{"script-src-attr", "https://a.example/x", "Blocked inline script attribute from 'a.example'"},
		{"style-src-attr", "https://a.example/x", "Blocked style attribute from 'a.example'"},
		{"frame-src", "https://ads.example/f", "Blocked 'frame-src' from 'ads.example'"},
		{"connect-src", "wss://live.example/socket", "Blocked 'connect' from 'wss://live.example'"},
	} {
		t.Run(testCase.directive+" "+testCase.blocked, func(t *testing.T) {
			if got := cspMessage(sentryCSP{EffectiveDirective: testCase.directive, BlockedURI: testCase.blocked}); got != testCase.want {
				t.Fatalf("message = %q, want %q", got, testCase.want)
			}
		})
	}
}

func TestEffectiveDirectiveFallsBackToTheViolatedDirective(t *testing.T) {
	for _, testCase := range []struct {
		effective, violated, want string
		ok                        bool
	}{
		{"script-src-elem", "script-src", "script-src-elem", true},
		{"", "style-src 'self' fonts.example", "style-src", true},
		{"not-a-directive", "img-src", "img-src", true},
		{"script-src 'unsafe-eval'", "", "script-src", true},
		{"", "", "", false},
	} {
		got, ok := effectiveDirective(testCase.effective, testCase.violated)
		if got != testCase.want || ok != testCase.ok {
			t.Fatalf("effectiveDirective(%q, %q) = %q, %v; want %q, %v", testCase.effective, testCase.violated, got, ok, testCase.want, testCase.ok)
		}
	}
}
