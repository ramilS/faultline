package issuedigest

import (
	"strings"
	"testing"
)

func TestDescribeSplitsTheEventIntoSections(t *testing.T) {
	event := sampleEvent(`{
		"tags": {"browser": "Chrome 131", "user.email": "a@example.com"},
		"request": {"method": "post", "url": "https://shop.example.com/cart/checkout?token=secret#pay", "headers": {"Cookie": "sid=1"}},
		"breadcrumbs": {"values": [{"timestamp": 1763717400, "category": "ui.click", "message": "button#pay"}]}
	}`)
	event.Message = "checkout failed"

	got := Describe(sampleDetail(), &event)

	want := Sections{
		Title:       "PlaybackFailure: NSURLErrorDomain -1001: The request timed out.",
		Culprit:     "PlaybackController.invoke",
		Level:       "error",
		Message:     "checkout failed",
		StackTrace:  "PlaybackFailure: NSURLErrorDomain -1001\n  at invoke (PlaybackController.kt:1042)\n  … 1 other frames",
		Tags:        "browser=Chrome 131",
		Release:     "0.3.2",
		Environment: "production",
		Request:     "POST https://shop.example.com/cart/checkout",
		Breadcrumbs: "2025-11-21T09:30:00Z [ui.click] button#pay",
	}
	if got != want {
		t.Fatalf("Describe =\n%#v\nwant\n%#v", got, want)
	}
}

func TestDescribeWithoutAnEventKeepsTheIssueLabels(t *testing.T) {
	got := Describe(sampleDetail(), nil)

	if got.Title == "" || got.Culprit != "PlaybackController.invoke" || got.StackTrace != "" || got.Request != "" {
		t.Fatalf("Describe = %#v", got)
	}
}

func TestRenderStillWrapsTheExceptionInAFence(t *testing.T) {
	event := sampleEvent(`{}`)

	got := Render(sampleDetail(), &event)

	if !strings.Contains(got, "### Exception (error site first)\n\n```\nPlaybackFailure: NSURLErrorDomain -1001\n") || !strings.Contains(got, "frames\n```\n") {
		t.Fatalf("exception section lost its fence:\n%s", got)
	}
}
