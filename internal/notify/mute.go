package notify

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	MaxMuteRules          = 20
	maxMutePatternRunes   = 500
	exceptionTitleDivider = ": "
)

// MuteField is the part of an issue a MuteRule matches.
type MuteField string

const (
	MuteTitle         MuteField = "title"
	MuteCulprit       MuteField = "culprit"
	MuteExceptionType MuteField = "exception_type"
)

// MuteRule silences every notification about an issue whose Field matches
// Pattern, a Go (RE2) regular expression searched anywhere in the value.
type MuteRule struct {
	Field   MuteField `json:"field"`
	Pattern string    `json:"pattern"`
}

// NormalizeMuteRules trims and validates rules, returning a non-nil slice.
func NormalizeMuteRules(rules []MuteRule) ([]MuteRule, error) {
	if len(rules) > MaxMuteRules {
		return nil, invalid(fmt.Sprintf("at most %d mute rules", MaxMuteRules))
	}
	normalized := make([]MuteRule, 0, len(rules))
	for _, rule := range rules {
		rule.Pattern = strings.TrimSpace(rule.Pattern)
		switch rule.Field {
		case MuteTitle, MuteCulprit, MuteExceptionType:
		default:
			return nil, invalid("each mute rule must match title, culprit or exception_type")
		}
		if rule.Pattern == "" || utf8.RuneCountInString(rule.Pattern) > maxMutePatternRunes {
			return nil, invalid(fmt.Sprintf("each mute pattern must be 1 to %d characters", maxMutePatternRunes))
		}
		if _, err := regexp.Compile(rule.Pattern); err != nil {
			return nil, invalid(fmt.Sprintf("mute pattern %q is not a valid regular expression: %v", rule.Pattern, err))
		}
		normalized = append(normalized, rule)
	}
	return normalized, nil
}

// Muted reports whether any rule matches the issue n is about. A test message
// is never muted. A pattern that no longer compiles matches nothing: rules are
// validated when saved, so one failing here is a bug, and muting on it would
// hide every notification.
func Muted(rules []MuteRule, n Notification) bool {
	if n.Trigger == TriggerTest || n.Trigger == TriggerSpike {
		return false
	}
	for _, rule := range rules {
		pattern, err := regexp.Compile(rule.Pattern)
		if err != nil {
			continue
		}
		for _, value := range muteValues(rule.Field, n) {
			if value != "" && pattern.MatchString(value) {
				return true
			}
		}
	}
	return false
}

func muteValues(field MuteField, n Notification) []string {
	switch field {
	case MuteTitle:
		return []string{n.Title, n.DisplayTitle}
	case MuteCulprit:
		return []string{n.Culprit, n.DisplayCulprit}
	case MuteExceptionType:
		return []string{ExceptionType(n.Title)}
	}
	return nil
}

// ExceptionType reads the exception type from an issue title, which grouping
// writes as "Type: message", or as "Type" alone for an exception without a
// message. A title whose leading part holds whitespace is a log message, not
// an exception, and has no type.
func ExceptionType(title string) string {
	head, _, _ := strings.Cut(title, exceptionTitleDivider)
	if head == "" || strings.ContainsFunc(head, unicode.IsSpace) {
		return ""
	}
	return head
}
