package inboundfilter

import "slices"

type Event struct {
	Message         string
	ExceptionTypes  []string
	ExceptionValues []string
	Release         string
	Environment     string
	UserAgent       string
	// HasStacktrace reports whether any exception or the throwing thread
	// carries at least one frame.
	HasStacktrace bool
	// ThrowingFrameURLs holds each exception's innermost frame's abs_path, or
	// its filename when abs_path is absent.
	ThrowingFrameURLs []string
}

type Filter struct {
	presets []PresetID
	rules   []compiledRule
}

func Compile(config Config) (*Filter, error) {
	if len(config.Presets) == 0 && len(config.Rules) == 0 {
		return nil, nil
	}
	if _, err := normalizePresets(config.Presets); err != nil {
		return nil, err
	}
	rules := make([]compiledRule, 0, len(config.Rules))
	for _, rule := range config.Rules {
		compiled, err := compileRule(rule)
		if err != nil {
			return nil, err
		}
		rules = append(rules, compiled)
	}
	return &Filter{presets: config.Presets, rules: rules}, nil
}

func (f *Filter) Match(event Event) (string, bool) {
	if f == nil {
		return "", false
	}
	for _, preset := range f.presets {
		if presetMatches(preset, event) {
			return PresetKey(preset), true
		}
	}
	for _, rule := range f.rules {
		if rule.matches(event) {
			return rule.key, true
		}
	}
	return "", false
}

func presetMatches(preset PresetID, event Event) bool {
	switch preset {
	case PresetScriptError:
		return !event.HasStacktrace && (isScriptError(event.Message) || slices.ContainsFunc(event.ExceptionValues, isScriptError))
	case PresetBrowserExtensions:
		return slices.ContainsFunc(event.ThrowingFrameURLs, isExtensionURL)
	case PresetCrawlers:
		return isCrawler(event.UserAgent)
	default:
		return false
	}
}

func (r compiledRule) matches(event Event) bool {
	switch r.kind {
	case KindErrorType:
		return r.matchesAny(event.ExceptionTypes)
	case KindMessage:
		return r.match(event.Message) || r.matchesAny(event.ExceptionValues)
	case KindRelease:
		return r.match(event.Release)
	case KindUserAgent:
		return r.match(event.UserAgent)
	case KindEnvironment:
		return r.match(event.Environment)
	default:
		return false
	}
}

func (r compiledRule) matchesAny(values []string) bool {
	return slices.ContainsFunc(values, r.match)
}
