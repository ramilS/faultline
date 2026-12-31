package notify

import (
	"strings"
	"testing"
	"time"
)

func spikeNotification(baseline *int64) Notification {
	return Notification{Trigger: TriggerSpike, ProjectSlug: "shop", ProjectName: "Shop"}.
		WithSpike(Spike{LimitPerHour: 870, BaselinePerHour: baseline})
}

func TestWebhookBodyReportsASpikeWithoutAnIssue(t *testing.T) {
	baseline := int64(87)
	n := spikeNotification(&baseline)
	n.IssueURL = n.link("https://faultline.example")
	body, err := WebhookBody(n, 5, time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}

	want := `{"event":"project.spike","delivery_id":5,"sent_at":"1970-01-01T00:00:00Z",` +
		`"project":{"slug":"shop","name":"Shop"},"issue":null,"environment":"","event_id":null,"threshold":null,"release":null,` +
		`"spike":{"limit_per_hour":870,"baseline_per_hour":87,"url":"https://faultline.example/shop/settings/filters#spike-protection"}}`
	if string(body) != want {
		t.Fatalf("body =\n%s\nwant\n%s", body, want)
	}
}

func TestTelegramTextStatesTheSpikeLimitAndUsualRate(t *testing.T) {
	baseline := int64(87)
	cases := []struct {
		name     string
		baseline *int64
		want     string
	}{
		{name: "known", baseline: &baseline, want: "<b>Usual rate:</b> 87 events an hour"},
		{name: "unknown", baseline: nil, want: "<b>Usual rate:</b> not known yet, less than a day of history"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			text := TelegramText(spikeNotification(tc.baseline))
			for _, part := range []string{"🌊 Event spike", "Dropping error events above 870 events an hour", "<b>Limit:</b> 870 events an hour", tc.want} {
				if !strings.Contains(text, part) {
					t.Fatalf("text = %q, want it to contain %q", text, part)
				}
			}
		})
	}
}

func TestSpikeNotificationIsNeverMuted(t *testing.T) {
	rules := []MuteRule{{Field: MuteTitle, Pattern: "Dropping"}}

	if Muted(rules, spikeNotification(nil)) {
		t.Fatal("a mute rule matching the spike title muted the spike notification")
	}
	if !Muted(rules, Notification{Trigger: TriggerNew, Title: "Dropping connection"}) {
		t.Fatal("the same rule did not mute an issue with that title")
	}
}
