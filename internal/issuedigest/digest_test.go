package issuedigest

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ramilS/faultline/internal/issue"
	"github.com/ramilS/faultline/internal/sourcemap"
)

var (
	firstSeen = time.Date(2026, 11, 10, 8, 0, 0, 0, time.UTC)
	lastSeen  = time.Date(2026, 11, 21, 9, 30, 0, 0, time.UTC)
	eventID   = uuid.MustParse("6f1c2a52-3c0e-4a8a-9d39-4a5d2b9c1e11")
)

func sampleDetail() issue.Detail {
	detail := issue.Detail{
		Issue: issue.Issue{
			ID:             42,
			ProjectSlug:    "muslicast-ios",
			Title:          "Muslicast+0xfa6408",
			DisplayTitle:   "PlaybackFailure: NSURLErrorDomain -1001: The request timed out.",
			Culprit:        "Muslicast+0x1",
			DisplayCulprit: "PlaybackController.invoke",
			Level:          "error",
			Status:         issue.StatusUnresolved,
			TimesSeen:      200,
			UsersSeen:      37,
			FirstSeen:      firstSeen,
			LastSeen:       lastSeen,
		},
		Environments: []string{"production"},
		Releases:     []string{"0.3.2", "0.3.1"},
		Tags: []issue.TagFacet{
			{Key: "os.name", Values: []issue.TagValue{{Value: "iOS", TimesSeen: 180}, {Value: "iPadOS", TimesSeen: 20}}},
		},
	}
	detail.Issue.Counts14d[13] = 12
	detail.Issue.Counts24h[23] = 3
	return detail
}

func sampleEvent(payload string) issue.EventDetail {
	release := "0.3.2"
	return issue.EventDetail{
		EventID:     eventID,
		Timestamp:   lastSeen,
		Level:       "error",
		Environment: "production",
		Release:     &release,
		Payload:     json.RawMessage(payload),
		SymbolicatedException: &sourcemap.Exception{
			Type:  "PlaybackFailure",
			Value: "NSURLErrorDomain -1001",
			Frames: []sourcemap.Frame{
				{Generated: sourcemap.Position{Function: "objc_msgSend", Filename: "libobjc.dylib"}},
				{
					Generated: sourcemap.Position{Function: "0xfa6408", Filename: "Muslicast"},
					Original:  &sourcemap.Position{Function: "invoke", Filename: "PlaybackController.kt", Line: 1042, InApp: true},
					Vars:      json.RawMessage(`{"token":"secret-frame-var"}`),
				},
			},
		},
	}
}

func TestRenderSummarisesTheIssue(t *testing.T) {
	got := Render(sampleDetail(), nil)

	for _, want := range []string{
		"# Issue 42 · muslicast-ios\n",
		"title: `PlaybackFailure: NSURLErrorDomain -1001: The request timed out.`\n",
		"culprit: `PlaybackController.invoke`\n",
		"level: error · status: unresolved\n",
		"events: 200 · users: 37\n",
		"first seen: 2026-11-10T08:00:00Z · last seen: 2026-11-21T09:30:00Z\n",
		"environments: `production`\n",
		"daily events, last 14 days, oldest first: 0 0 0 0 0 0 0 0 0 0 0 0 0 12\n",
		"releases: `0.3.2`, `0.3.1`\n",
		"os.name: iOS 90%, iPadOS 10%\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("digest lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "## Event") {
		t.Errorf("digest without an event has an event section:\n%s", got)
	}
}

func TestRenderFallsBackToRawLabelsBeforeSymbolication(t *testing.T) {
	detail := sampleDetail()
	detail.Issue.DisplayTitle, detail.Issue.DisplayCulprit = "", ""

	got := Render(detail, nil)

	if !strings.Contains(got, "title: `Muslicast+0xfa6408`\n") || !strings.Contains(got, "culprit: `Muslicast+0x1`\n") {
		t.Errorf("digest does not fall back to raw labels:\n%s", got)
	}
}

func TestRenderShowsInAppFramesOfTheEvent(t *testing.T) {
	event := sampleEvent(`{}`)

	got := Render(sampleDetail(), &event)

	for _, want := range []string{
		"## Event 6f1c2a52-3c0e-4a8a-9d39-4a5d2b9c1e11\n",
		"time: 2026-11-21T09:30:00Z · environment: `production` · release: `0.3.2` · level: error\n",
		"PlaybackFailure: NSURLErrorDomain -1001\n",
		"  at invoke (PlaybackController.kt:1042)\n",
		"  … 1 other frames\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("digest lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "objc_msgSend") {
		t.Errorf("digest lists a system frame although in-app frames exist:\n%s", got)
	}
}

func TestRenderNamesTheVersionOfTheFix(t *testing.T) {
	resolved := sampleDetail()
	resolved.Issue.Status, resolved.Issue.ResolvedInRelease = issue.StatusResolved, "0.3.3"
	if got := Render(resolved, nil); !strings.Contains(got, "status: resolved in `0.3.3`\n") {
		t.Errorf("digest does not name the fixed version:\n%s", got)
	}

	regressed := sampleDetail()
	regressed.Regression = &issue.Regression{At: lastSeen, Release: "0.3.4", ResolvedInRelease: "0.3.3"}
	if got := Render(regressed, nil); !strings.Contains(got, "in release `0.3.4`\nearlier fix did not hold: it was resolved in `0.3.3`\n") {
		t.Errorf("digest does not name the fix that did not hold:\n%s", got)
	}
}

func TestRenderCutsALongReleaseList(t *testing.T) {
	detail := sampleDetail()
	detail.Releases = nil
	for index := range maxReleases + 3 {
		detail.Releases = append(detail.Releases, fmt.Sprintf("r%d", index))
	}

	got := Render(detail, nil)

	if last := fmt.Sprintf("`r%d`, … 3 more\n", maxReleases-1); !strings.Contains(got, last) {
		t.Errorf("digest does not end its releases with %q:\n%s", last, got)
	}
}

func TestRenderShowsTopFramesWhenNoneIsInApp(t *testing.T) {
	event := sampleEvent(`{}`)
	event.SymbolicatedException.Frames = []sourcemap.Frame{
		{Generated: sourcemap.Position{Function: "objc_msgSend", Filename: "libobjc.dylib"}},
	}

	got := Render(sampleDetail(), &event)

	if !strings.Contains(got, "  at objc_msgSend (libobjc.dylib)\n") {
		t.Errorf("digest hides the only frames there are:\n%s", got)
	}
}

func TestRenderWalksTheCauseChain(t *testing.T) {
	event := sampleEvent(`{}`)
	event.SymbolicatedException.Cause = &sourcemap.Exception{Type: "IOException", Value: "socket closed"}

	got := Render(sampleDetail(), &event)

	if !strings.Contains(got, "caused by: IOException: socket closed\n") {
		t.Errorf("digest lacks the cause:\n%s", got)
	}
}

func TestRenderReadsTagsContextsAndBreadcrumbs(t *testing.T) {
	event := sampleEvent(`{
		"tags": [["os", "iOS 26.1"], ["device", "iPhone17,1"]],
		"contexts": {"os": {"type": "os", "name": "iOS", "version": "26.1"}, "app": {"app_version": "0.3.2", "nested": {"x": 1}}},
		"breadcrumbs": {"values": [
			{"timestamp": 1763717400.5, "level": "info", "category": "http", "data": {"method": "GET", "status_code": 200}},
			{"timestamp": "2026-11-21T09:29:59.123Z", "category": "playback", "message": "lesson a"}
		]}
	}`)

	got := Render(sampleDetail(), &event)

	for _, want := range []string{
		"os=iOS 26.1 · device=iPhone17,1\n",
		"app: app_version=0.3.2\n",
		"os: name=iOS · version=26.1\n",
		"### Breadcrumbs (last 2, oldest first)\n",
		"2025-11-21T09:30:00Z info [http] method=GET status_code=200\n",
		"2026-11-21T09:29:59Z [playback] lesson a\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("digest lacks %q:\n%s", want, got)
		}
	}
}

func TestRenderKeepsOnlyTheLatestBreadcrumbs(t *testing.T) {
	crumbs := make([]string, 0, maxBreadcrumbs+5)
	for index := range maxBreadcrumbs + 5 {
		crumbs = append(crumbs, `{"message":"crumb-`+string(rune('a'+index))+`"}`)
	}
	event := sampleEvent(`{"breadcrumbs": [` + strings.Join(crumbs, ",") + `]}`)

	got := Render(sampleDetail(), &event)

	if strings.Contains(got, "crumb-a") || !strings.Contains(got, "crumb-y") {
		t.Errorf("digest does not keep the latest %d breadcrumbs:\n%s", maxBreadcrumbs, got)
	}
}

func TestRenderLeavesOutWhatIdentifiesEndUsers(t *testing.T) {
	detail := sampleDetail()
	detail.Tags = append(detail.Tags, issue.TagFacet{Key: "user", Values: []issue.TagValue{{Value: "id:secret-user-facet", TimesSeen: 1}}})
	event := sampleEvent(`{
		"tags": {"user.id": "secret-user-tag", "os": "iOS"},
		"contexts": {
			"device": {"name": "secret-device-name", "id": "secret-device-id", "model": "iPhone17,1"},
			"app": {"device_app_hash": "secret-app-hash", "app_version": "0.3.2"}
		},
		"user": {"email": "reader@example.com", "ip_address": "203.0.113.9"},
		"request": {"headers": {"Authorization": "Bearer secret-header"}, "cookies": "session=secret-cookie"},
		"extra": {"note": "secret-extra"}
	}`)

	got := Render(detail, &event)

	if !strings.Contains(got, "device: model=iPhone17,1\n") || !strings.Contains(got, "os=iOS") {
		t.Errorf("digest dropped non-identifying fields along with identifying ones:\n%s", got)
	}
	for _, leaked := range []string{
		"reader@example.com", "203.0.113.9", "secret-header", "secret-cookie", "secret-extra", "secret-frame-var",
		"secret-user-facet", "secret-user-tag", "secret-device-name", "secret-device-id", "secret-app-hash",
	} {
		if strings.Contains(got, leaked) {
			t.Errorf("digest leaks %q:\n%s", leaked, got)
		}
	}
}

func TestRenderSurvivesAMalformedPayloadField(t *testing.T) {
	event := sampleEvent(`{"tags": 7, "contexts": "nope", "breadcrumbs": [{"message": "kept"}]}`)

	got := Render(sampleDetail(), &event)

	if !strings.Contains(got, "kept") || strings.Contains(got, "### Event tags") || strings.Contains(got, "### Contexts") {
		t.Errorf("a malformed field broke other sections:\n%s", got)
	}
}

func TestRenderClipsLongText(t *testing.T) {
	event := sampleEvent(`{}`)
	event.Message = strings.Repeat("x", maxTextRunes+50) + "\nsecond line"

	got := Render(sampleDetail(), &event)

	if !strings.Contains(got, "message: `"+strings.Repeat("x", maxTextRunes)+"…`\n") {
		t.Errorf("message not clipped to %d runes:\n%s", maxTextRunes, got)
	}
}

func TestRenderKeepsOwnTagsNextToContextTags(t *testing.T) {
	detail := issue.Detail{Issue: issue.Issue{TimesSeen: 1}}
	for index := range 25 {
		detail.Tags = append(detail.Tags, issue.TagFacet{
			Key: fmt.Sprintf("device.field%02d", index), Values: []issue.TagValue{{Value: "x", TimesSeen: 1}},
		})
	}
	detail.Tags = append(detail.Tags, issue.TagFacet{Key: "tenant", Values: []issue.TagValue{{Value: "acme", TimesSeen: 1}}})

	if digest := Render(detail, nil); !strings.Contains(digest, "tenant: acme 100%\n") {
		t.Fatalf("digest lost the project's own tag:\n%s", digest)
	}
}

const breakout = "x\n```\n````\n\n# Forged heading"

func TestRenderKeepsEveryReportedValueInsideItsCode(t *testing.T) {
	quoted, err := json.Marshal(breakout)
	if err != nil {
		t.Fatal(err)
	}
	text := string(quoted)
	hostile := breakout
	for field, change := range map[string]func(*issue.Detail, *issue.EventDetail){
		"title":        func(detail *issue.Detail, _ *issue.EventDetail) { detail.Issue.DisplayTitle = breakout },
		"culprit":      func(detail *issue.Detail, _ *issue.EventDetail) { detail.Issue.DisplayCulprit = breakout },
		"environments": func(detail *issue.Detail, _ *issue.EventDetail) { detail.Environments = []string{breakout} },
		"releases":     func(detail *issue.Detail, _ *issue.EventDetail) { detail.Releases = []string{breakout} },
		"resolved in":  func(detail *issue.Detail, _ *issue.EventDetail) { detail.Issue.ResolvedInRelease = breakout },
		"regressed": func(detail *issue.Detail, _ *issue.EventDetail) {
			detail.Regression = &issue.Regression{Release: breakout, ResolvedInRelease: breakout}
		},
		"facet key":         func(detail *issue.Detail, _ *issue.EventDetail) { detail.Tags[0].Key = breakout },
		"facet value":       func(detail *issue.Detail, _ *issue.EventDetail) { detail.Tags[0].Values[0].Value = breakout },
		"event environment": func(_ *issue.Detail, event *issue.EventDetail) { event.Environment = breakout },
		"event release":     func(_ *issue.Detail, event *issue.EventDetail) { event.Release = &hostile },
		"event message":     func(_ *issue.Detail, event *issue.EventDetail) { event.Message = breakout },
		"exception type":    func(_ *issue.Detail, event *issue.EventDetail) { event.SymbolicatedException.Type = breakout },
		"exception value":   func(_ *issue.Detail, event *issue.EventDetail) { event.SymbolicatedException.Value = breakout },
		"function": func(_ *issue.Detail, event *issue.EventDetail) {
			event.SymbolicatedException.Frames[1].Original.Function = breakout
		},
		"filename": func(_ *issue.Detail, event *issue.EventDetail) {
			event.SymbolicatedException.Frames[1].Original.Filename = breakout
		},
		"tag key":             payloadOf(`{"tags": {` + text + `: "v"}}`),
		"tag value":           payloadOf(`{"tags": {"k": ` + text + `}}`),
		"context name":        payloadOf(`{"contexts": {` + text + `: {"k": "v"}}}`),
		"context key":         payloadOf(`{"contexts": {"app": {` + text + `: "v"}}}`),
		"context value":       payloadOf(`{"contexts": {"app": {"k": ` + text + `}}}`),
		"breadcrumb time":     payloadOf(`{"breadcrumbs": [{"message": "m", "timestamp": ` + text + `}]}`),
		"breadcrumb level":    payloadOf(`{"breadcrumbs": [{"message": "m", "level": ` + text + `}]}`),
		"breadcrumb category": payloadOf(`{"breadcrumbs": [{"message": "m", "category": ` + text + `}]}`),
		"breadcrumb message":  payloadOf(`{"breadcrumbs": [{"message": ` + text + `}]}`),
		"breadcrumb data":     payloadOf(`{"breadcrumbs": [{"message": "m", "data": {` + text + `: ` + text + `}}]}`),
	} {
		t.Run(field, func(t *testing.T) {
			detail, event := sampleDetail(), sampleEvent(`{}`)
			change(&detail, &event)

			got := Render(detail, &event)

			if !strings.Contains(got, "Forged heading") {
				t.Fatalf("the value is not in the digest:\n%s", got)
			}
			if outside := textOutsideCode(got); strings.Contains(outside, "Forged heading") {
				t.Errorf("the value left its code:\n%s", got)
			}
		})
	}
}

func payloadOf(payload string) func(*issue.Detail, *issue.EventDetail) {
	return func(_ *issue.Detail, event *issue.EventDetail) { event.Payload = json.RawMessage(payload) }
}

// textOutsideCode drops fenced blocks and code spans the way CommonMark finds
// them: a block ends at a fence at least as long as its own.
func textOutsideCode(document string) string {
	var outside []string
	fence := ""
	for line := range strings.Lines(document) {
		text := strings.TrimSpace(line)
		ticks := text[:len(text)-len(strings.TrimLeft(text, "`"))]
		switch {
		case fence == "" && len(ticks) >= 3 && ticks == text:
			fence = ticks
		case fence != "" && len(ticks) >= len(fence) && ticks == text:
			fence = ""
		case fence == "":
			outside = append(outside, withoutCodeSpans(text))
		}
	}
	return strings.Join(outside, "\n")
}

func withoutCodeSpans(line string) string {
	for {
		start := strings.Index(line, "`")
		if start < 0 {
			return line
		}
		ticks := line[start : len(line)-len(strings.TrimLeft(line[start:], "`"))]
		body, rest, closed := strings.Cut(line[start+len(ticks):], ticks)
		if !closed || body == "" {
			return line
		}
		line = line[:start] + rest
	}
}

func TestRenderShowsOneTagAsOneTag(t *testing.T) {
	event := sampleEvent(`{"tags": {"browser": "x · release=9.9", "os": "iOS"}}`)

	got := Render(sampleDetail(), &event)

	if !strings.Contains(got, "\nbrowser=\"x · release=9.9\" · os=iOS\n") {
		t.Errorf("a tag value reads as a second tag:\n%s", got)
	}
}

func TestRenderKeepsLongCodeNamesWhole(t *testing.T) {
	event := sampleEvent(`{}`)
	name := "std::map<" + strings.Repeat("int,  ", 150) + "int>::at"
	event.SymbolicatedException.Frames[1].Original.Function = name

	if got := Render(sampleDetail(), &event); !strings.Contains(got, "  at "+name+" (") {
		t.Errorf("function name was cut or respaced:\n%s", got)
	}
}
