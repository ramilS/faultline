package ingest

import (
	"encoding/json"
	"strings"

	"github.com/ramilS/faultline/internal/grouping"
)

func sentryFilterFacts(raw sentryEvent, exception *grouping.Exception) eventFilterFacts {
	facts := eventFilterFacts{
		userAgent:     requestUserAgent(raw.Request.Headers),
		hasStacktrace: exception != nil && len(exception.Frames) > 0,
	}
	if raw.Exception == nil {
		return facts
	}
	for _, value := range raw.Exception.Values {
		if value.Type != "" {
			facts.exceptionTypes = append(facts.exceptionTypes, value.Type)
		}
		if value.Value != "" {
			facts.exceptionValues = append(facts.exceptionValues, value.Value)
		}
		if value.Stacktrace == nil || len(value.Stacktrace.Frames) == 0 {
			continue
		}
		facts.hasStacktrace = true
		innermost := value.Stacktrace.Frames[len(value.Stacktrace.Frames)-1]
		url := innermost.AbsPath
		if url == "" {
			url = innermost.Filename
		}
		if url != "" {
			facts.throwingFrameURLs = append(facts.throwingFrameURLs, url)
		}
	}
	return facts
}

// requestUserAgent reads User-Agent from request.headers, which the Sentry
// protocol allows as an object or as a list of [name, value] pairs. Header
// names are case-insensitive.
func requestUserAgent(raw json.RawMessage) string {
	var object map[string]json.RawMessage
	if json.Unmarshal(raw, &object) == nil {
		for name, value := range object {
			if strings.EqualFold(name, "User-Agent") {
				return headerText(value)
			}
		}
		return ""
	}
	var pairs [][]json.RawMessage
	if json.Unmarshal(raw, &pairs) != nil {
		return ""
	}
	for _, pair := range pairs {
		if len(pair) == 2 && strings.EqualFold(headerText(pair[0]), "User-Agent") {
			return headerText(pair[1])
		}
	}
	return ""
}

func headerText(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) != nil {
		return ""
	}
	return strings.TrimSpace(text)
}
