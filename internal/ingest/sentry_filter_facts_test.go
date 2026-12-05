package ingest

import (
	"slices"
	"testing"
)

func TestMapSentryEventReadsInboundFilterFacts(t *testing.T) {
	payload := []byte(`{
		"event_id":"9ec79c33ec9942ab8353589fcb2e04dc",
		"release":"web@1.2.3",
		"environment":"staging",
		"request":{"headers":{"user-agent":" Mozilla/5.0 HeadlessChrome/120.0 "}},
		"exception":{"values":[
			{"type":"TypeError","value":"inner","stacktrace":{"frames":[
				{"filename":"app.js","abs_path":"https://app.example.com/app.js"},
				{"filename":"content.js","abs_path":"chrome-extension://abc/content.js"}
			]}},
			{"type":"ChunkLoadError","value":"outer","stacktrace":{"frames":[{"filename":"main.js"}]}}
		]}
	}`)
	event, err := MapSentryEvent(payload, mapReceivedAt)
	if err != nil {
		t.Fatal(err)
	}
	facts := event.inboundFilterEvent()
	if facts.UserAgent != "Mozilla/5.0 HeadlessChrome/120.0" || facts.Release != "web@1.2.3" || facts.Environment != "staging" {
		t.Fatalf("facts = %+v", facts)
	}
	if !slices.Equal(facts.ExceptionTypes, []string{"TypeError", "ChunkLoadError"}) ||
		!slices.Equal(facts.ExceptionValues, []string{"inner", "outer"}) {
		t.Fatalf("exceptions = %v %v", facts.ExceptionTypes, facts.ExceptionValues)
	}
	if !facts.HasStacktrace || !slices.Equal(facts.ThrowingFrameURLs, []string{"chrome-extension://abc/content.js", "main.js"}) {
		t.Fatalf("frames = %v %v", facts.HasStacktrace, facts.ThrowingFrameURLs)
	}
}

func TestMapSentryEventReadsUserAgentFromHeaderPairs(t *testing.T) {
	payload := []byte(`{
		"event_id":"9ec79c33ec9942ab8353589fcb2e04dc",
		"message":"Script error.",
		"request":{"headers":[["Accept","*/*"],["User-Agent","Googlebot/2.1"]]}
	}`)
	event, err := MapSentryEvent(payload, mapReceivedAt)
	if err != nil {
		t.Fatal(err)
	}
	facts := event.inboundFilterEvent()
	if facts.UserAgent != "Googlebot/2.1" || facts.HasStacktrace || facts.Message != "Script error." {
		t.Fatalf("facts = %+v", facts)
	}
}

func TestMapSentryEventIgnoresMalformedHeaders(t *testing.T) {
	for _, headers := range []string{`"User-Agent: x"`, `{"User-Agent":42}`, `[["User-Agent"]]`, `null`} {
		payload := []byte(`{"event_id":"9ec79c33ec9942ab8353589fcb2e04dc","request":{"headers":` + headers + `}}`)
		event, err := MapSentryEvent(payload, mapReceivedAt)
		if err != nil {
			t.Fatalf("%s: %v", headers, err)
		}
		if agent := event.inboundFilterEvent().UserAgent; agent != "" {
			t.Fatalf("%s: user agent = %q", headers, agent)
		}
	}
}
