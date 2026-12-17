package notify

import (
	"encoding/json"
	"time"

	"github.com/ramilS/faultline/internal/outbound"
)

// TemplateData is everything a webhook body template can read. It holds only
// strings and numbers, so a template cannot reach a method or the secret.
type TemplateData struct {
	Event       string
	Trigger     string
	Headline    string
	DeliveryID  int64
	SentAt      string
	Project     TemplateProject
	Issue       TemplateIssue
	Environment string
	EventID     string
	// Threshold is the rule an issue.threshold event crossed; zero for
	// every other event.
	Threshold TemplateThreshold
	// Release is the new release a release.new event announces; empty for
	// every other event.
	Release string
	Spike   TemplateSpike
	Text    string
}

type TemplateSpike struct {
	LimitPerHour    int64
	BaselinePerHour int64
}

type TemplateThreshold struct {
	Count         int
	WindowMinutes int
}

type TemplateProject struct {
	Slug  string
	Name  string
	Emoji string
}

type TemplateIssue struct {
	ID      int64
	Title   string
	Culprit string
	Level   string
	URL     string
}

func newTemplateData(n Notification, deliveryID int64, sentAt time.Time) TemplateData {
	return TemplateData{
		Event:      WebhookEvent(n.Trigger),
		Trigger:    string(n.Trigger),
		Headline:   headline(n.Trigger),
		DeliveryID: deliveryID,
		SentAt:     sentAt.UTC().Format(time.RFC3339),
		Project:    TemplateProject{Slug: n.ProjectSlug, Name: n.ProjectName, Emoji: n.ProjectEmoji},
		Issue: TemplateIssue{
			ID: n.IssueID, Title: n.ShownTitle(), Culprit: n.ShownCulprit(), Level: n.Level, URL: n.IssueURL,
		},
		Environment: n.Environment,
		EventID:     n.EventID,
		Threshold:   templateThreshold(n.Threshold),
		Release:     n.Release,
		Spike:       templateSpike(n.Spike),
		Text:        PlainText(n),
	}
}

func templateSpike(spike *Spike) TemplateSpike {
	if spike == nil {
		return TemplateSpike{}
	}
	return TemplateSpike{LimitPerHour: spike.LimitPerHour, BaselinePerHour: valueOrZero(spike.BaselinePerHour)}
}

func valueOrZero(value *int64) int64 {
	if value == nil {
		return 0
	}
	return *value
}

func templateThreshold(threshold *Threshold) TemplateThreshold {
	if threshold == nil {
		return TemplateThreshold{}
	}
	return TemplateThreshold(*threshold)
}

func RenderBodyTemplate(text string, n Notification, deliveryID int64, sentAt time.Time) ([]byte, error) {
	return outbound.RenderTemplate(text, newTemplateData(n, deliveryID, sentAt))
}

var templateSample = Notification{
	Trigger:      TriggerNew,
	ProjectSlug:  "shop",
	ProjectName:  "Shop",
	ProjectEmoji: "🛒",
	IssueID:      7,
	Title:        `TypeError: "x" is undefined`,
	Culprit:      "app.js in render",
	Level:        "error",
	Environment:  "production",
	EventID:      "0b7e3a52-8c5e-4c43-9a4e-6f0a3f0f2b11",
	IssueURL:     "https://faultline.example.com/shop/issues/7",
}

// validateBodyTemplate parses text and renders it for a sample issue, so a
// template that fails on a field name or a function call is refused when it
// is saved. A body sent as JSON must also render to valid JSON.
func validateBodyTemplate(text string, sendsJSON bool) error {
	rendered, err := outbound.ValidateTemplate("body template", text, newTemplateData(templateSample, 1, time.Unix(0, 0)))
	if err != nil {
		return invalid(err.Error())
	}
	if sendsJSON && !json.Valid(rendered) {
		return invalid("body template does not render valid JSON for a sample issue; quote strings with {{json .Issue.Title}}, or set a Content-Type header for a non-JSON body")
	}
	return nil
}
