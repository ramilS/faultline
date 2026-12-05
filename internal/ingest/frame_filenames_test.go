package ingest

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ramilS/faultline/internal/grouping"
)

func TestFrameFilenamesListsDistinctNamesNewlineSeparated(t *testing.T) {
	exception := &grouping.Exception{Frames: []grouping.Frame{
		{Filename: "src/cart.js"},
		{Filename: ""},
		{Filename: " src/api.js "},
		{Filename: "src/cart.js"},
		{Filename: "evil\nname.js"},
		{Filename: strings.Repeat("a", maxFrameFilenameLength+1)},
	}}

	if got := frameFilenames(exception); got != "src/cart.js\nsrc/api.js" {
		t.Fatalf("frameFilenames = %q", got)
	}
}

func TestFrameFilenamesCapsTheList(t *testing.T) {
	exception := &grouping.Exception{}
	for index := range maxFrameFilenames + 10 {
		exception.Frames = append(exception.Frames, grouping.Frame{Filename: fmt.Sprintf("f%d.js", index)})
	}

	if got := strings.Count(frameFilenames(exception), "\n") + 1; got != maxFrameFilenames {
		t.Fatalf("kept %d names, want %d", got, maxFrameFilenames)
	}
	if frameFilenames(nil) != "" {
		t.Fatal("no exception must give no filenames")
	}
}

func TestMapSentryEventKeepsFrameFilenamesFallingBackToAbsPath(t *testing.T) {
	payload := []byte(`{
		"event_id":"9ec79c33ec9942ab8353589fcb2e04dc",
		"exception":{"values":[{"type":"TypeError","value":"x","stacktrace":{"frames":[
			{"function":"main","abs_path":"https://cdn.example.com/app.min.js"},
			{"function":"render","filename":"src/cart.js","abs_path":"https://cdn.example.com/src/cart.js","in_app":true}
		]}}]}
	}`)

	event, err := MapSentryEvent(payload, mapReceivedAt)

	if err != nil {
		t.Fatalf("map: %v", err)
	}
	if got := frameFilenames(event.Exception); got != "src/cart.js\nhttps://cdn.example.com/app.min.js" {
		t.Fatalf("frameFilenames = %q", got)
	}
}
