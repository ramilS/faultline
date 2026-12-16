package ingest

import (
	"encoding/json"
	"maps"
	"strings"

	"github.com/ramilS/faultline/internal/scrub"
)

// maxContextTagBytes is Sentry's limit on a tag value.
const maxContextTagBytes = 200

type filterableContexts struct {
	Device  json.RawMessage `json:"device"`
	OS      json.RawMessage `json:"os"`
	App     json.RawMessage `json:"app"`
	Runtime json.RawMessage `json:"runtime"`
	Browser json.RawMessage `json:"browser"`
	Culture json.RawMessage `json:"culture"`
}

// tags keeps Sentry's own names where Sentry has a tag or search property for
// the field, so filters written against Sentry carry over. The dashboard labels
// these keys in web/src/features/issues/filterFields.ts.
func (c filterableContexts) tags() map[string]string {
	device := readContext(c.Device)
	os := readContext(c.OS)
	app := readContext(c.App)
	runtime := readContext(c.Runtime)
	browser := readContext(c.Browser)

	locale := readContext(c.Culture).field("locale")
	if locale == "" {
		locale = device.field("locale")
	}

	tags := map[string]string{
		"device":                 device.field("model"),
		"device.family":          device.field("family"),
		"device.manufacturer":    device.field("manufacturer"),
		"device.arch":            device.field("arch"),
		"device.simulator":       device.field("simulator"),
		"device.orientation":     device.field("orientation"),
		"device.connection_type": device.field("connection_type"),
		"device.online":          device.field("online"),
		"device.low_memory":      device.field("low_memory"),
		"os":                     os.nameWithVersion("os"),
		"os.name":                os.field("name"),
		"os.rooted":              os.field("rooted"),
		"app.version":            app.field("app_version"),
		"app.build":              app.field("app_build"),
		"app.identifier":         app.field("app_identifier"),
		"app.build_type":         app.field("build_type"),
		"app.in_foreground":      app.field("in_foreground"),
		"runtime":                runtime.nameWithVersion("runtime"),
		"runtime.name":           runtime.field("name"),
		"browser":                browser.nameWithVersion("browser"),
		"browser.name":           browser.field("name"),
		"locale":                 locale,
	}
	maps.DeleteFunc(tags, func(_, value string) bool { return value == "" })
	return tags
}

func withContextTags(tags, contextTags map[string]string) (map[string]string, []string) {
	merged := maps.Clone(tags)
	var added []string
	for key, value := range contextTags {
		if _, explicit := tags[key]; explicit {
			continue
		}
		if merged == nil {
			merged = make(map[string]string, len(contextTags))
		}
		merged[key] = value
		added = append(added, key)
	}
	return merged, added
}

func AddContextTags(tags map[string]string, contexts json.RawMessage) map[string]string {
	var stored filterableContexts
	if json.Unmarshal(contexts, &stored) != nil {
		return tags
	}
	merged, _ := withContextTags(tags, stored.tags())
	return merged
}

func withStoredContextTags(tags map[string]string, contextTagKeys []string, payload json.RawMessage) map[string]string {
	if len(contextTagKeys) == 0 {
		return tags
	}
	var stored struct {
		Contexts filterableContexts `json:"contexts"`
	}
	var storedTags map[string]string
	if json.Unmarshal(payload, &stored) == nil {
		storedTags = stored.Contexts.tags()
	}
	replaced := maps.Clone(tags)
	for _, key := range contextTagKeys {
		if value, ok := storedTags[key]; ok {
			replaced[key] = value
		} else {
			delete(replaced, key)
		}
	}
	return replaced
}

type contextFields map[string]json.RawMessage

func readContext(raw json.RawMessage) contextFields {
	var fields contextFields
	if json.Unmarshal(raw, &fields) != nil {
		return nil
	}
	return fields
}

func (c contextFields) field(name string) string {
	value, ok := scalarTagValue(c[name])
	if !ok {
		return ""
	}
	value = strings.TrimSpace(value)
	if value == scrub.Filtered || len(value) > maxContextTagBytes {
		return ""
	}
	return value
}

// nameWithVersion follows Relay's normalisation: a precomputed field (such as
// contexts.os.os) wins, otherwise "name version", or the name alone. Some SDKs
// repeat the name in the version ("go" and "go1.25.14"), which is then enough.
func (c contextFields) nameWithVersion(precomputed string) string {
	if value := c.field(precomputed); value != "" {
		return value
	}
	name, version := c.field("name"), c.field("version")
	switch {
	case name == "" || version == "":
		return name
	case strings.HasPrefix(strings.ToLower(version), strings.ToLower(name)):
		return version
	default:
		return name + " " + version
	}
}
