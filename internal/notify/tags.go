package notify

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	MaxTagFilters      = 10
	maxTagFilterRunes  = 200
	tagWildcard        = "*"
	environmentTagName = "environment"
	releaseTagName     = "release"
)

// TagFilter accepts an event whose tag Key has a value matching Value, where
// * stands for any run of characters. A channel with several filters needs
// every one of them to match.
type TagFilter struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// NormalizeTagFilters trims and validates filters, returning a non-nil slice.
func NormalizeTagFilters(filters []TagFilter) ([]TagFilter, error) {
	if len(filters) > MaxTagFilters {
		return nil, invalid(fmt.Sprintf("at most %d tag filters", MaxTagFilters))
	}
	normalized := make([]TagFilter, 0, len(filters))
	for _, filter := range filters {
		filter = TagFilter{Key: strings.TrimSpace(filter.Key), Value: strings.TrimSpace(filter.Value)}
		if filter.Key == "" || utf8.RuneCountInString(filter.Key) > maxTagFilterRunes ||
			filter.Value == "" || utf8.RuneCountInString(filter.Value) > maxTagFilterRunes {
			return nil, invalid(fmt.Sprintf("each tag filter needs a key and a value of 1 to %d characters", maxTagFilterRunes))
		}
		normalized = append(normalized, filter)
	}
	return normalized, nil
}

// EventTags are an event's tags as a filter sees them: the SDK's tags, with
// environment and release taken from the event itself, as the issue page
// shows them.
func EventTags(tags map[string]string, environment, release string) map[string]string {
	merged := make(map[string]string, len(tags)+2)
	for key, value := range tags {
		if key != environmentTagName && key != releaseTagName {
			merged[key] = value
		}
	}
	if environment != "" {
		merged[environmentTagName] = environment
	}
	if release != "" {
		merged[releaseTagName] = release
	}
	return merged
}

func tagsMatch(filters []TagFilter, tags map[string]string) bool {
	for _, filter := range filters {
		value, ok := tags[filter.Key]
		if !ok || !globMatch(filter.Value, value) {
			return false
		}
	}
	return true
}

// globMatch matches value against pattern, where * stands for any run of
// characters, including none, and every other character for itself.
func globMatch(pattern, value string) bool {
	parts := strings.Split(pattern, tagWildcard)
	if len(parts) == 1 {
		return pattern == value
	}
	if !strings.HasPrefix(value, parts[0]) {
		return false
	}
	value = value[len(parts[0]):]
	last := parts[len(parts)-1]
	for _, part := range parts[1 : len(parts)-1] {
		index := strings.Index(value, part)
		if index < 0 {
			return false
		}
		value = value[index+len(part):]
	}
	return len(value) >= len(last) && strings.HasSuffix(value, last)
}

// PayloadTags reads the tags of a stored event payload's "tags" member, which
// Sentry SDKs send as an object or as a list of [key, value] pairs. Values
// that are not strings, numbers or booleans are skipped.
func PayloadTags(raw []byte) map[string]string {
	tags := make(map[string]string)
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err == nil {
		for key, value := range object {
			if text, ok := scalarTag(value); ok && key != "" {
				tags[key] = text
			}
		}
		return tags
	}
	var pairs [][]json.RawMessage
	if err := json.Unmarshal(raw, &pairs); err != nil {
		return tags
	}
	for _, pair := range pairs {
		if len(pair) != 2 {
			continue
		}
		key, keyOK := scalarTag(pair[0])
		value, valueOK := scalarTag(pair[1])
		if keyOK && valueOK && key != "" {
			tags[key] = value
		}
	}
	return tags
}

func scalarTag(raw json.RawMessage) (string, bool) {
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", false
	}
	switch typed := value.(type) {
	case string:
		return typed, true
	case float64, bool:
		return strings.TrimSpace(string(raw)), true
	}
	return "", false
}
