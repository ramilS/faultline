package notify

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/ramilS/faultline/internal/outbound"
)

func TestRenderBodyTemplateExposesTheDocumentedVariables(t *testing.T) {
	text := `{"event":{{json .Event}},"trigger":{{json .Trigger}},"headline":{{json .Headline}},"delivery":{{.DeliveryID}},"sent_at":{{json .SentAt}},` +
		`"project":[{{json .Project.Slug}},{{json .Project.Name}},{{json .Project.Emoji}}],` +
		`"issue":[{{.Issue.ID}},{{json .Issue.Title}},{{json .Issue.Culprit}},{{json .Issue.Level}},{{json .Issue.URL}}],` +
		`"environment":{{json .Environment}},"event_id":{{json .EventID}},"short":{{json (truncate 5 .Issue.Title)}},"text":{{json .Text}}}`

	rendered, err := RenderBodyTemplate(text, templateSample, 42, time.Date(2026, 10, 15, 9, 30, 0, 0, time.UTC))

	if err != nil {
		t.Fatalf("RenderBodyTemplate = %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(rendered, &got); err != nil {
		t.Fatalf("rendered %s: %v", rendered, err)
	}
	issue := got["issue"].([]any)
	if got["event"] != "issue.new" || got["trigger"] != "new" || got["headline"] != "New issue" || got["delivery"] != float64(42) ||
		got["sent_at"] != "2026-10-15T09:30:00Z" || got["environment"] != "production" || got["event_id"] != templateSample.EventID ||
		issue[1] != `TypeError: "x" is undefined` || issue[4] != templateSample.IssueURL || got["short"] != "Type…" ||
		got["text"] != PlainText(templateSample) {
		t.Fatalf("rendered %s", rendered)
	}
}

func TestRenderBodyTemplateExposesTheThreshold(t *testing.T) {
	n := templateSample
	n.Trigger = TriggerThreshold
	n.Threshold = &Threshold{Count: 100, WindowMinutes: 10}

	rendered, err := RenderBodyTemplate(`{{.Event}} {{.Threshold.Count}}/{{.Threshold.WindowMinutes}}`, n, 1, time.Unix(0, 0))

	if err != nil || string(rendered) != "issue.threshold 100/10" {
		t.Fatalf("RenderBodyTemplate = %q, %v", rendered, err)
	}
}

func TestBodyTemplateValidation(t *testing.T) {
	cases := map[string]struct {
		text      string
		sendsJSON bool
		message   string
	}{
		"syntax error":          {"{{.Issue.Title", true, "body template: "},
		"unknown field":         {`{{json .Issue.Secret}}`, true, "body template: "},
		"unknown function":      {`{{env "HOME"}}`, true, "body template: "},
		"range over an integer": {`{{range 1000000000}}{{end}}`, false, "body template: range is not supported"},
		"range inside an if":    {`{{if .Issue.ID}}{{range 3}}x{{end}}{{end}}`, false, "body template: range is not supported"},
		"define":                {`{{define "x"}}a{{end}}{{template "x"}}`, false, "body template: "},
		"oversized output":      {`{{printf "%099999d" 1}}`, false, "body template: rendered body exceeds"},
		"invalid JSON":          {`{"title": {{.Issue.Title}}}`, true, "body template does not render valid JSON"},
		"oversized template":    {strings.Repeat("a", outbound.MaxTemplateLength+1), false, "body template must be at most"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			err := validateBodyTemplate(tc.text, tc.sendsJSON)

			var invalid *ValidationError
			if !errors.As(err, &invalid) || !strings.HasPrefix(invalid.Message, tc.message) {
				t.Fatalf("validateBodyTemplate = %v, want a message starting %q", err, tc.message)
			}
		})
	}
	for _, valid := range []struct {
		text      string
		sendsJSON bool
	}{
		{`{"title": {{json .Issue.Title}}}`, true},
		{`{"title": "{{.Issue.Title}}"}`, false},
		{"{{if .Environment}}{{.Environment}}{{else}}none{{end}}", false},
	} {
		if err := validateBodyTemplate(valid.text, valid.sendsJSON); err != nil {
			t.Errorf("validateBodyTemplate(%q) = %v", valid.text, err)
		}
	}
}

func TestWebhookSendsTheTemplateWithCustomHeaders(t *testing.T) {
	server, captured := recordingServer(t, http.StatusOK, "", nil)
	now := time.Unix(1_760_000_000, 0)
	destination := Destination{
		Kind: KindWebhook, Target: server.URL + "/hook", Secret: "signing-key",
		BodyTemplate: `{"msg":{{json .Issue.Title}}}`,
		Headers:      []Header{{Name: "Authorization", Value: "Bearer s3cret"}, {Name: "Content-Type", Value: "application/vnd.alert+json"}},
	}

	_, err := loopbackSender(SenderOptions{Now: func() time.Time { return now }}).Send(t.Context(), destination, sampleNotification, 9)

	if err != nil {
		t.Fatalf("Send = %v", err)
	}
	if string(captured.body) != `{"msg":"boom"}` {
		t.Fatalf("body = %s", captured.body)
	}
	if captured.header.Get("Authorization") != "Bearer s3cret" || captured.header.Get("Content-Type") != "application/vnd.alert+json" ||
		captured.header.Get("X-Faultline-Delivery") != "9" ||
		captured.header.Get("X-Faultline-Signature") != "sha256="+WebhookSignature("signing-key", "1760000000", captured.body) {
		t.Fatalf("headers = %v", captured.header)
	}
}

func TestWebhookWithoutTemplateKeepsTheFixedPayload(t *testing.T) {
	server, captured := recordingServer(t, http.StatusOK, "", nil)
	now := time.Unix(1_760_000_000, 0)

	_, err := loopbackSender(SenderOptions{Now: func() time.Time { return now }}).Send(t.Context(), Destination{Kind: KindWebhook, Target: server.URL}, sampleNotification, 9)

	want, _ := WebhookBody(sampleNotification, 9, now)
	if err != nil || !bytes.Equal(captured.body, want) || captured.header.Get("Content-Type") != "application/json" {
		t.Fatalf("Send = %v, body = %s, Content-Type = %q", err, captured.body, captured.header.Get("Content-Type"))
	}
}
