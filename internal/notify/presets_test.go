package notify

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

var richNotification = Notification{
	Trigger: TriggerRegression, ProjectSlug: "shop", ProjectName: "Shop", ProjectEmoji: "🛒", IssueID: 7,
	Title: "TypeError: x is undefined", Culprit: "app.js in render", Level: "fatal", Environment: "production",
	IssueURL: "https://faultline.example/shop/issues/7?environment=production",
}

func decodeJSON(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var decoded map[string]any
	if err := json.Unmarshal(body, &decoded); err != nil {
		t.Fatalf("body %s: %v", body, err)
	}
	return decoded
}

func TestPresetsSendTheirServicesPayload(t *testing.T) {
	cases := []struct {
		kind     Kind
		path     string
		secret   string
		settings Settings
		check    func(t *testing.T, captured *capturedRequest)
	}{
		{kind: KindSlack, path: "/services/T/B/x", check: func(t *testing.T, captured *capturedRequest) {
			text, _ := decodeJSON(t, captured.body)["text"].(string)
			if !strings.Contains(text, "*🔁 Regression* · 🛒 Shop") || !strings.Contains(text, ">TypeError: x is undefined") ||
				!strings.Contains(text, "`fatal`") || !strings.Contains(text, "`production`") ||
				!strings.Contains(text, "<https://faultline.example/shop/issues/7?environment=production|Open in Faultline →>") {
				t.Fatalf("text = %q", text)
			}
		}},
		{kind: KindDiscord, path: "/api/webhooks/1/x", check: func(t *testing.T, captured *capturedRequest) {
			body := decodeJSON(t, captured.body)
			embed := body["embeds"].([]any)[0].(map[string]any)
			if embed["title"] != "🔁 Regression · 🛒 Shop" || embed["url"] != richNotification.IssueURL || embed["color"] != float64(0x8b0000) ||
				!strings.HasPrefix(embed["description"].(string), "TypeError: x is undefined") || len(embed["fields"].([]any)) != 2 {
				t.Fatalf("embed = %v", embed)
			}
		}},
		{kind: KindTeams, path: "/workflows/x", check: func(t *testing.T, captured *capturedRequest) {
			body := decodeJSON(t, captured.body)
			attachment := body["attachments"].([]any)[0].(map[string]any)
			card := attachment["content"].(map[string]any)
			action := card["actions"].([]any)[0].(map[string]any)
			if body["type"] != "message" || attachment["contentType"] != "application/vnd.microsoft.card.adaptive" ||
				card["type"] != "AdaptiveCard" || action["url"] != richNotification.IssueURL {
				t.Fatalf("body = %s", captured.body)
			}
		}},
		{kind: KindGoogleChat, path: "/v1/spaces/S/messages", check: func(t *testing.T, captured *capturedRequest) {
			text, _ := decodeJSON(t, captured.body)["text"].(string)
			if !strings.Contains(text, "TypeError: x is undefined") || !strings.Contains(text, "<"+richNotification.IssueURL+"|Open in Faultline →>") {
				t.Fatalf("text = %q", text)
			}
		}},
		{kind: KindNtfy, path: "/", secret: "tk_abc", check: func(t *testing.T, captured *capturedRequest) {
			body := decodeJSON(t, captured.body)
			if body["topic"] != "alerts" || body["title"] != "🔁 Regression · 🛒 Shop" || body["priority"] != float64(5) ||
				body["click"] != richNotification.IssueURL || !strings.HasPrefix(body["message"].(string), "TypeError: x is undefined\nLocation: app.js in render") {
				t.Fatalf("body = %s", captured.body)
			}
			if captured.header.Get("Authorization") != "Bearer tk_abc" {
				t.Fatalf("Authorization = %q", captured.header.Get("Authorization"))
			}
		}},
		{kind: KindGotify, path: "/message", secret: "AppToken", check: func(t *testing.T, captured *capturedRequest) {
			body := decodeJSON(t, captured.body)
			extras := body["extras"].(map[string]any)
			click := extras["client::notification"].(map[string]any)["click"].(map[string]any)
			if body["title"] != "🔁 Regression · 🛒 Shop" || body["priority"] != float64(10) || click["url"] != richNotification.IssueURL {
				t.Fatalf("body = %s", captured.body)
			}
			if captured.header.Get("X-Gotify-Key") != "AppToken" {
				t.Fatalf("X-Gotify-Key = %q", captured.header.Get("X-Gotify-Key"))
			}
		}},
		{kind: KindZulip, path: "/api/v1/messages", secret: "zulip-key", settings: Settings{BotEmail: "bot@zulip.example", Stream: "ops", Topic: "errors"}, check: func(t *testing.T, captured *capturedRequest) {
			form, err := url.ParseQuery(string(captured.body))
			if err != nil {
				t.Fatal(err)
			}
			if form.Get("type") != "stream" || form.Get("to") != `"ops"` || form.Get("topic") != "errors" ||
				!strings.Contains(form.Get("content"), "```text\nTypeError: x is undefined\nat app.js in render\n```") ||
				!strings.Contains(form.Get("content"), "[Open in Faultline →]("+richNotification.IssueURL+")") {
				t.Fatalf("form = %v", form)
			}
			want := "Basic " + base64.StdEncoding.EncodeToString([]byte("bot@zulip.example:zulip-key"))
			if captured.header.Get("Authorization") != want || captured.header.Get("Content-Type") != "application/x-www-form-urlencoded" {
				t.Fatalf("headers = %v", captured.header)
			}
		}},
	}
	for _, tc := range cases {
		t.Run(string(tc.kind), func(t *testing.T) {
			server, captured := recordingServer(t, http.StatusOK, "ok", nil)
			target := server.URL + tc.path
			if tc.kind == KindNtfy {
				target = server.URL + "/alerts"
			}
			if tc.kind == KindGotify || tc.kind == KindZulip {
				target = server.URL + "/"
			}

			_, err := loopbackSender(SenderOptions{}).Send(t.Context(), Destination{Kind: tc.kind, Target: target, Secret: tc.secret, Settings: tc.settings}, richNotification, 1)

			if err != nil {
				t.Fatalf("Send = %v", err)
			}
			if captured.path != tc.path {
				t.Fatalf("path = %q, want %q", captured.path, tc.path)
			}
			if tc.kind != KindZulip && captured.header.Get("Content-Type") != "application/json" {
				t.Fatalf("Content-Type = %q", captured.header.Get("Content-Type"))
			}
			tc.check(t, captured)
		})
	}
}

func TestPresetsKeepIssueTextFromMentioningEveryone(t *testing.T) {
	n := richNotification
	n.Title = "<!channel> <users/all> @everyone @**all** ``` boom"
	cases := map[Kind]func(t *testing.T, body []byte){
		KindSlack: func(t *testing.T, body []byte) {
			if text := decodeJSON(t, body)["text"].(string); strings.Contains(text, "<!channel>") || !strings.Contains(text, "&lt;!channel&gt;") {
				t.Fatalf("text = %q", text)
			}
		},
		KindDiscord: func(t *testing.T, body []byte) {
			mentions := decodeJSON(t, body)["allowed_mentions"].(map[string]any)
			if parse, ok := mentions["parse"].([]any); !ok || len(parse) != 0 {
				t.Fatalf("allowed_mentions = %v", mentions)
			}
		},
		KindGoogleChat: func(t *testing.T, body []byte) {
			if text := decodeJSON(t, body)["text"].(string); strings.Contains(text, "<users/all>") || !strings.Contains(text, "‹users/all›") {
				t.Fatalf("text = %q", text)
			}
		},
		KindZulip: func(t *testing.T, body []byte) {
			form, _ := url.ParseQuery(string(body))
			if content := form.Get("content"); !strings.Contains(content, "````text\n"+n.Title+"\n") {
				t.Fatalf("content = %q, want the title inside a four-backtick fence", content)
			}
		},
	}
	for kind, check := range cases {
		t.Run(string(kind), func(t *testing.T) {
			server, captured := recordingServer(t, http.StatusOK, "ok", nil)

			_, err := loopbackSender(SenderOptions{}).Send(t.Context(), Destination{Kind: kind, Target: server.URL + "/", Settings: Settings{Stream: "ops", Topic: "t"}}, n, 1)

			if err != nil {
				t.Fatalf("Send = %v", err)
			}
			check(t, captured.body)
		})
	}
}

func TestPresetsReportTheServicesReason(t *testing.T) {
	cases := []struct {
		name      string
		kind      Kind
		status    int
		reply     string
		message   string
		permanent bool
	}{
		{"zulip json msg", KindZulip, http.StatusBadRequest, `{"result":"error","msg":"Stream 'ops' does not exist","code":"STREAM_DOES_NOT_EXIST"}`, "zulip: HTTP 400: Stream 'ops' does not exist", true},
		{"slack plain text", KindSlack, http.StatusNotFound, "no_service", "slack: HTTP 404: no_service", true},
		{"discord json message", KindDiscord, http.StatusUnauthorized, `{"message": "Invalid Webhook Token", "code": 50027}`, "discord: HTTP 401: Invalid Webhook Token", true},
		{"gotify errorDescription", KindGotify, http.StatusUnauthorized, `{"error":"Unauthorized","errorCode":401,"errorDescription":"you need to provide a valid access token"}`, "gotify: HTTP 401: you need to provide a valid access token", true},
		{"teams nested error", KindTeams, http.StatusBadRequest, `{"error":{"code":"InvalidRequest","message":"bad card"}}`, "teams: HTTP 400: bad card", true},
		{"html page is not quoted", KindGoogleChat, http.StatusServiceUnavailable, "<html><body>down</body></html>", "googlechat: HTTP 503", false},
		{"rate limited", KindNtfy, http.StatusTooManyRequests, `{"code":42901,"http":429,"error":"limit reached"}`, "ntfy: HTTP 429: limit reached", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server, _ := recordingServer(t, tc.status, tc.reply, http.Header{"Retry-After": {"7"}})
			target := server.URL + "/topic"

			_, err := loopbackSender(SenderOptions{}).Send(t.Context(), Destination{Kind: tc.kind, Target: target, Secret: "s", Settings: Settings{Stream: "ops", Topic: "t"}}, sampleNotification, 1)

			failure, ok := errors.AsType[*SendError](err)
			if !ok || failure.Message != tc.message || failure.Permanent != tc.permanent || failure.RetryAfter != 7*time.Second {
				t.Fatalf("Send = %#v, want %q permanent=%v", err, tc.message, tc.permanent)
			}
		})
	}
}

func TestNtfyTopicSplitsServerRootFromTopic(t *testing.T) {
	cases := map[string][2]string{
		"https://ntfy.sh/alerts":                {"https://ntfy.sh/", "alerts"},
		"https://push.example.com/ntfy/alerts/": {"https://push.example.com/ntfy/", "alerts"},
		"http://10.0.0.5:8080/faultline-errors": {"http://10.0.0.5:8080/", "faultline-errors"},
	}
	for target, want := range cases {
		root, topic, err := ntfyTopic(target)
		if err != nil || root != want[0] || topic != want[1] {
			t.Errorf("ntfyTopic(%q) = %q, %q, %v; want %q, %q", target, root, topic, err, want[0], want[1])
		}
	}
	if _, _, err := ntfyTopic("https://ntfy.sh/"); err == nil {
		t.Error("ntfyTopic accepted a URL without a topic")
	}
}

func TestPlainTextLeavesOutEmptyParts(t *testing.T) {
	got := PlainText(Notification{Trigger: TriggerNew, ProjectName: "Shop", Title: "boom\n  at line 2", Level: "error"})

	if want := "🆕 New issue · 📁 Shop\nboom at line 2\nLevel: 🔴 error"; got != want {
		t.Fatalf("PlainText = %q, want %q", got, want)
	}
}

func TestPresetsStateTheFrequencyOfAThresholdAlert(t *testing.T) {
	n := richNotification
	n.Trigger = TriggerThreshold
	n.Threshold = &Threshold{Count: 100, WindowMinutes: 10}
	for _, kind := range []Kind{KindSlack, KindDiscord, KindTeams, KindGoogleChat, KindNtfy, KindGotify, KindZulip} {
		t.Run(string(kind), func(t *testing.T) {
			server, captured := recordingServer(t, http.StatusOK, "ok", nil)
			destination := Destination{Kind: kind, Target: server.URL + "/alerts", Secret: "token", Settings: Settings{BotEmail: "bot@zulip.example", Stream: "ops", Topic: "errors"}}

			if _, err := loopbackSender(SenderOptions{}).Send(t.Context(), destination, n, 1); err != nil {
				t.Fatalf("Send = %v", err)
			}

			body := string(captured.body)
			if kind == KindZulip {
				form, err := url.ParseQuery(body)
				if err != nil {
					t.Fatal(err)
				}
				body = form.Get("content")
			}
			if !strings.Contains(body, "Frequency") || !strings.Contains(body, "100 events in 10 minutes") || !strings.Contains(body, "Frequent issue") {
				t.Fatalf("body = %s", body)
			}
		})
	}
}

func TestPresetsNameTheReleaseOfANewRelease(t *testing.T) {
	n := richNotification
	n.Trigger = TriggerRelease
	n.Release = "shop@2.4.0"
	for _, kind := range []Kind{KindSlack, KindDiscord, KindTeams, KindGoogleChat, KindNtfy, KindGotify, KindZulip} {
		t.Run(string(kind), func(t *testing.T) {
			server, captured := recordingServer(t, http.StatusOK, "ok", nil)
			destination := Destination{Kind: kind, Target: server.URL + "/alerts", Secret: "token", Settings: Settings{BotEmail: "bot@zulip.example", Stream: "ops", Topic: "errors"}}

			if _, err := loopbackSender(SenderOptions{}).Send(t.Context(), destination, n, 1); err != nil {
				t.Fatalf("Send = %v", err)
			}

			body := string(captured.body)
			if kind == KindZulip {
				form, err := url.ParseQuery(body)
				if err != nil {
					t.Fatal(err)
				}
				body = form.Get("content")
			}
			if !strings.Contains(body, "Release") || !strings.Contains(body, "shop@2.4.0") || !strings.Contains(body, "New release") {
				t.Fatalf("body = %s", body)
			}
		})
	}
}
