package ingest

import (
	"maps"
	"strings"
	"testing"

	"github.com/ramilS/faultline/internal/scrub"
)

func TestMapSentryEventDerivesDeviceAndOSTagsFromContexts(t *testing.T) {
	payload := []byte(`{"event_id":"9ec79c33ec9942ab8353589fcb2e04dc",
		"contexts":{"device":{"model":"Pixel 7","family":"Pixel"},"os":{"name":"Android","version":"14","build":"UP1A.231005.007"}}}`)

	event, err := MapSentryEvent(payload, mapReceivedAt)

	if err != nil {
		t.Fatalf("map: %v", err)
	}
	if event.Tags["device"] != "Pixel 7" {
		t.Fatalf("device tag: got %q, want %q", event.Tags["device"], "Pixel 7")
	}
	if event.Tags["os"] != "Android 14" {
		t.Fatalf("os tag: got %q, want %q", event.Tags["os"], "Android 14")
	}
}

func TestMapSentryEventKeepsExplicitTagsOverContextTags(t *testing.T) {
	payload := []byte(`{"event_id":"9ec79c33ec9942ab8353589fcb2e04dc",
		"tags":{"device":"tablet","os":"custom"},
		"contexts":{"device":{"model":"Pixel 7"},"os":{"name":"Android","version":"14"}}}`)

	event, err := MapSentryEvent(payload, mapReceivedAt)

	if err != nil {
		t.Fatalf("map: %v", err)
	}
	if event.Tags["device"] != "tablet" || event.Tags["os"] != "custom" {
		t.Fatalf("got tags %v, want the event's own device and os tags", event.Tags)
	}
}

func TestMapSentryEventDerivesOSTagFromTheContextFields(t *testing.T) {
	cases := []struct {
		name     string
		contexts string
		want     string
	}{
		{"name only", `{"os":{"name":"linux"}}`, "linux"},
		{"precomputed os field wins", `{"os":{"os":"iOS 17.4.1","name":"iOS","version":"17.4"}}`, "iOS 17.4.1"},
		{"numeric version", `{"os":{"name":"Android","version":14}}`, "Android 14"},
		{"version without name", `{"os":{"version":"14"}}`, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			payload := []byte(`{"event_id":"9ec79c33ec9942ab8353589fcb2e04dc","contexts":` + tc.contexts + `}`)

			event, err := MapSentryEvent(payload, mapReceivedAt)

			if err != nil {
				t.Fatalf("map: %v", err)
			}
			got, present := event.Tags["os"]
			if tc.want == "" && present {
				t.Fatalf("os tag: got %q, want none", got)
			}
			if got != tc.want {
				t.Fatalf("os tag: got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestMapSentryEventIngestsMalformedDeviceAndOSContextsWithoutTags(t *testing.T) {
	cases := map[string]string{
		"contexts are strings": `{"device":"Pixel 7","os":"Android"}`,
		"fields are objects":   `{"device":{"model":{"x":1}},"os":{"name":["Android"]}}`,
		"fields are blank":     `{"device":{"model":"  "},"os":{"name":""}}`,
	}
	for name, contexts := range cases {
		t.Run(name, func(t *testing.T) {
			payload := []byte(`{"event_id":"9ec79c33ec9942ab8353589fcb2e04dc","contexts":` + contexts + `}`)

			event, err := MapSentryEvent(payload, mapReceivedAt)

			if err != nil {
				t.Fatalf("map: %v", err)
			}
			if len(event.Tags) != 0 {
				t.Fatalf("got tags %v, want none", event.Tags)
			}
		})
	}
}

const mobileEvent = `{"event_id":"9ec79c33ec9942ab8353589fcb2e04dc","contexts":{
	"device":{"name":"Jane's phone","id":"5b1e8a2c","model":"SM-S918B","family":"Galaxy","manufacturer":"samsung",
		"arch":"arm64-v8a","simulator":false,"orientation":"portrait","connection_type":"wifi","online":true,
		"low_memory":false,"locale":"en_US","battery_level":81.5,"free_memory":123456,"boot_time":"2026-11-01T00:00:00Z"},
	"os":{"name":"Android","version":"14","build":"UP1A","rooted":false},
	"app":{"app_version":"2.4.0","app_build":2040,"app_identifier":"com.acme.shop","build_type":"release",
		"in_foreground":true,"app_start_time":"2026-11-01T00:00:00Z","device_app_hash":"ab12"},
	"runtime":{"name":"hermes","version":"0.12"},
	"browser":{"name":"Chrome Mobile","version":"120.0"},
	"culture":{"locale":"de-DE","timezone":"Europe/Berlin"}}}`

func TestMapSentryEventDerivesTagsFromMobileContexts(t *testing.T) {
	event, err := MapSentryEvent([]byte(mobileEvent), mapReceivedAt)

	if err != nil {
		t.Fatalf("map: %v", err)
	}
	want := map[string]string{
		"device": "SM-S918B", "device.family": "Galaxy", "device.manufacturer": "samsung", "device.arch": "arm64-v8a",
		"device.simulator": "false", "device.orientation": "portrait", "device.connection_type": "wifi",
		"device.online": "true", "device.low_memory": "false",
		"os": "Android 14", "os.name": "Android", "os.rooted": "false",
		"app.version": "2.4.0", "app.build": "2040", "app.identifier": "com.acme.shop", "app.build_type": "release",
		"app.in_foreground": "true",
		"runtime":           "hermes 0.12", "runtime.name": "hermes",
		"browser": "Chrome Mobile 120.0", "browser.name": "Chrome Mobile",
		"locale": "de-DE",
	}
	if !maps.Equal(event.Tags, want) {
		t.Fatalf("tags = %v, want %v", event.Tags, want)
	}
}

func TestMapSentryEventReadsRuntimeAndLocaleVariants(t *testing.T) {
	cases := []struct {
		name, contexts, key, want string
	}{
		{"version repeating the name", `{"runtime":{"name":"go","version":"go1.25.14"}}`, "runtime", "go1.25.14"},
		{"locale from the device", `{"device":{"locale":"fr_FR"}}`, "locale", "fr_FR"},
		{"overlong value", `{"device":{"model":"` + strings.Repeat("x", maxContextTagBytes+1) + `"}}`, "device", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			event, err := MapSentryEvent([]byte(`{"event_id":"9ec79c33ec9942ab8353589fcb2e04dc","contexts":`+tc.contexts+`}`), mapReceivedAt)

			if err != nil {
				t.Fatalf("map: %v", err)
			}
			if got := event.Tags[tc.key]; got != tc.want {
				t.Fatalf("%s = %q, want %q", tc.key, got, tc.want)
			}
		})
	}
}

func TestDispatchEnvelopeKeepsScrubbedContextFieldsOutOfTags(t *testing.T) {
	event, err := MapSentryEvent([]byte(`{"event_id":"9ec79c33ec9942ab8353589fcb2e04dc",
		"tags":{"os.name":"explicit"},
		"contexts":{"device":{"model":"Pixel 7","manufacturer":"Google"},"os":{"name":"Android","version":"14"},
			"app":{"app_version":"2.4.0","app_identifier":"com.acme.shop"},"trace":{"trace_id":"abc"}}}`), mapReceivedAt)
	if err != nil {
		t.Fatalf("map: %v", err)
	}
	config := scrub.DefaultConfig()
	config.ExtraFields = []string{"model", "app_version", "trace"}
	config.Rules = []scrub.Rule{{Name: "Version", Pattern: `^14$`, Replacement: scrub.Filtered}}

	_, item, _ := dispatchWithSettings(t, event, fixedSettings(ProjectSettings{Scrub: config}))

	want := map[string]string{
		"device.manufacturer": "Google", "os": "Android", "os.name": "explicit", "app.identifier": "com.acme.shop",
	}
	if !maps.Equal(item.Tags, want) {
		t.Fatalf("tags = %v, want %v", item.Tags, want)
	}
	if event.Tags["device"] != "Pixel 7" {
		t.Fatalf("the event's own tag map was mutated: %v", event.Tags)
	}
}
