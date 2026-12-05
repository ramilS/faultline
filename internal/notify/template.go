package notify

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"text/template"
	"text/template/parse"
	"time"
)

const (
	maxTemplateLength = 8 << 10
	maxRenderedBytes  = 64 << 10
)

var errRenderedTooLarge = fmt.Errorf("rendered body exceeds %d bytes", maxRenderedBytes)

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

var templateFuncs = template.FuncMap{
	"json":     templateJSON,
	"truncate": templateTruncate,
}

func templateJSON(value any) (string, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

func templateTruncate(limit int, value string) string {
	if limit < 1 {
		return ""
	}
	return truncate(value, limit)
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

func parseBodyTemplate(text string) (*template.Template, error) {
	parsed, err := template.New("body").Funcs(templateFuncs).Parse(text)
	if err != nil {
		return nil, err
	}
	if parsed.Tree == nil {
		return parsed, nil
	}
	if len(parsed.Templates()) > 1 {
		return nil, errors.New("define and block are not supported")
	}
	if err := refuseLoops(parsed.Root); err != nil {
		return nil, err
	}
	return parsed, nil
}

// refuseLoops rejects range and template calls: the data has nothing to
// iterate, and {{range 1000000000}} would otherwise spin the sender.
func refuseLoops(node parse.Node) error {
	switch typed := node.(type) {
	case *parse.ListNode:
		if typed == nil {
			return nil
		}
		for _, child := range typed.Nodes {
			if err := refuseLoops(child); err != nil {
				return err
			}
		}
	case *parse.RangeNode:
		return errors.New("range is not supported")
	case *parse.TemplateNode:
		return errors.New("template calls are not supported")
	case *parse.IfNode:
		return refuseBranchLoops(&typed.BranchNode)
	case *parse.WithNode:
		return refuseBranchLoops(&typed.BranchNode)
	}
	return nil
}

func refuseBranchLoops(branch *parse.BranchNode) error {
	if err := refuseLoops(branch.List); err != nil {
		return err
	}
	return refuseLoops(branch.ElseList)
}

// RenderBodyTemplate executes text against n, capping the output so a
// template cannot build an unbounded body.
func RenderBodyTemplate(text string, n Notification, deliveryID int64, sentAt time.Time) ([]byte, error) {
	parsed, err := parseBodyTemplate(text)
	if err != nil {
		return nil, err
	}
	output := &cappedBuffer{limit: maxRenderedBytes}
	if err := parsed.Execute(output, newTemplateData(n, deliveryID, sentAt)); err != nil {
		if errors.Is(err, errRenderedTooLarge) {
			return nil, errRenderedTooLarge
		}
		return nil, err
	}
	return output.Bytes(), nil
}

type cappedBuffer struct {
	bytes.Buffer
	limit int
}

func (b *cappedBuffer) Write(chunk []byte) (int, error) {
	if b.Len()+len(chunk) > b.limit {
		return 0, errRenderedTooLarge
	}
	return b.Buffer.Write(chunk)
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
	if len(text) > maxTemplateLength {
		return invalid(fmt.Sprintf("body template must be at most %d bytes", maxTemplateLength))
	}
	rendered, err := RenderBodyTemplate(text, templateSample, 1, time.Unix(0, 0))
	if err != nil {
		return invalid("body template: " + strings.TrimPrefix(err.Error(), "template: "))
	}
	if sendsJSON && !json.Valid(rendered) {
		return invalid("body template does not render valid JSON for a sample issue; quote strings with {{json .Issue.Title}}, or set a Content-Type header for a non-JSON body")
	}
	return nil
}
