package ingest

import (
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/ramilS/faultline/internal/grouping"
)

const (
	maxCSPSourceRunes = 256

	cspSelf              = "'self'"
	directiveScriptSrc   = "script-src"
	directiveScriptSrcEl = "script-src-elem"
	directiveScriptAttr  = "script-src-attr"
	directiveStyleAttr   = "style-src-attr"
	directiveStyleElem   = "style-src-elem"
)

// sentryCSP is the csp interface of a Sentry event, as Sentry's Relay stores a
// security report: snake_case keys, the directive resolved.
type sentryCSP struct {
	EffectiveDirective string  `json:"effective_directive,omitempty"`
	BlockedURI         string  `json:"blocked_uri,omitempty"`
	DocumentURI        string  `json:"document_uri,omitempty"`
	OriginalPolicy     string  `json:"original_policy,omitempty"`
	Referrer           string  `json:"referrer,omitempty"`
	StatusCode         *uint64 `json:"status_code,omitempty"`
	ViolatedDirective  string  `json:"violated_directive,omitempty"`
	SourceFile         string  `json:"source_file,omitempty"`
	LineNumber         *uint64 `json:"line_number,omitempty"`
	ColumnNumber       *uint64 `json:"column_number,omitempty"`
	ScriptSample       string  `json:"script_sample,omitempty"`
	Disposition        string  `json:"disposition,omitempty"`
}

func (c *sentryCSP) violation() *grouping.Violation {
	if c == nil || c.EffectiveDirective == "" {
		return nil
	}
	return &grouping.Violation{Directive: c.EffectiveDirective, Source: cspSource(c.BlockedURI)}
}

// cspDirectives is the directive set Relay's CspDirective accepts; a report
// naming none of them is refused, as Relay refuses it.
var cspDirectives = []string{
	"base-uri", "child-src", "connect-src", "default-src", "fenced-frame-src", "font-src",
	"form-action", "frame-ancestors", "frame-src", "img-src", "manifest-src", "media-src",
	"object-src", "plugin-types", "prefetch-src", "referrer", directiveScriptSrc, directiveScriptAttr,
	directiveScriptSrcEl, "style-src", directiveStyleElem, directiveStyleAttr, "upgrade-insecure-requests",
	"worker-src", "sandbox", "navigate-to", "report-uri", "report-to", "block-all-mixed-content",
	"require-sri-for", "require-trusted-types-for", "trusted-types",
}

// decodeCSPBody reads one violation from either wire form: the report-uri
// body's kebab-case keys (CSP3 "deprecated serialization") or the Reporting
// API's CSPViolationReportBody camelCase keys. Numbers may arrive as strings.
func decodeCSPBody(raw json.RawMessage) (sentryCSP, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return sentryCSP{}, fmt.Errorf("%w: csp report must be an object", ErrInvalidEnvelope)
	}
	report := sentryCSP{
		BlockedURI:        cspText(fields, "blocked-uri", "blockedURL", "blocked_uri"),
		DocumentURI:       cspText(fields, "document-uri", "documentURL", "document_uri"),
		OriginalPolicy:    cspText(fields, "original-policy", "originalPolicy", "original_policy"),
		Referrer:          cspText(fields, "referrer"),
		ViolatedDirective: cspText(fields, "violated-directive", "violatedDirective", "violated_directive"),
		SourceFile:        cspText(fields, "source-file", "sourceFile", "source_file"),
		ScriptSample:      cspText(fields, "script-sample", "sample", "script_sample"),
		Disposition:       cspText(fields, "disposition"),
	}
	var err error
	if report.StatusCode, err = cspNumber(fields, "status-code", "statusCode", "status_code"); err != nil {
		return sentryCSP{}, err
	}
	if report.LineNumber, err = cspNumber(fields, "line-number", "lineNumber", "line_number"); err != nil {
		return sentryCSP{}, err
	}
	if report.ColumnNumber, err = cspNumber(fields, "column-number", "columnNumber", "column_number"); err != nil {
		return sentryCSP{}, err
	}
	directive, ok := effectiveDirective(cspText(fields, "effective-directive", "effectiveDirective", "effective_directive"), report.ViolatedDirective)
	if !ok {
		return sentryCSP{}, fmt.Errorf("%w: csp report names no known directive", ErrInvalidEnvelope)
	}
	report.EffectiveDirective = directive
	return report, nil
}

func cspText(fields map[string]json.RawMessage, keys ...string) string {
	for _, key := range keys {
		var text string
		if raw, ok := fields[key]; ok && json.Unmarshal(raw, &text) == nil && text != "" {
			return text
		}
	}
	return ""
}

func cspNumber(fields map[string]json.RawMessage, keys ...string) (*uint64, error) {
	for _, key := range keys {
		raw, ok := fields[key]
		if !ok {
			continue
		}
		var value any
		if err := json.Unmarshal(raw, &value); err != nil {
			return nil, fmt.Errorf("%w: csp %s: %w", ErrInvalidEnvelope, key, err)
		}
		text := ""
		switch typed := value.(type) {
		case nil:
			continue
		case json.Number:
			text = typed.String()
		case float64:
			text = strconv.FormatFloat(typed, 'f', -1, 64)
		case string:
			text = strings.TrimSpace(typed)
		}
		parsed, err := strconv.ParseUint(text, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("%w: csp %s must be a non-negative integer", ErrInvalidEnvelope, key)
		}
		return &parsed, nil
	}
	return nil, nil
}

// effectiveDirective prefers effective-directive, which Firefox omits, and
// falls back to violated-directive. CSP2 browsers append the policy's source
// list to either, so only the first token names the directive.
func effectiveDirective(effective, violated string) (string, bool) {
	for _, candidate := range []string{effective, violated} {
		name, _, _ := strings.Cut(strings.TrimSpace(candidate), " ")
		name = strings.ToLower(name)
		if slices.Contains(cspDirectives, name) {
			return name, true
		}
	}
	return "", false
}

// cspSource normalizes a blocked URI to what a violation is grouped on and
// titled by, as Relay's normalize_uri does: an http(s) URL to its host and
// port, another URL to its scheme and host, a bare scheme (CSP3 strips a
// non-http(s) URL to its scheme) to "scheme:", an empty or self URI to 'self'.
func cspSource(blocked string) string {
	switch blocked {
	case "", "self", cspSelf:
		return cspSelf
	}
	if !strings.Contains(blocked, ":") {
		return truncateRunes(strings.ToLower(blocked)+":", maxCSPSourceRunes)
	}
	parsed, err := url.Parse(blocked)
	if err != nil || parsed.Scheme == "" {
		return truncateRunes(blocked, maxCSPSourceRunes)
	}
	scheme := strings.ToLower(parsed.Scheme)
	source := parsed.Host
	if !isHTTPScheme(scheme) {
		source = scheme + ":"
		if parsed.Host != "" {
			source += "//" + parsed.Host
		}
	}
	return truncateRunes(source, maxCSPSourceRunes)
}

// isInlineSource reports whether a blocked URI names no external resource: an
// empty or self URI, or CSP3's "inline" and "eval" markers. Relay reads the
// markers only for script-src and titles an inline style "from 'inline:'".
func isInlineSource(blocked string) bool {
	switch blocked {
	case "", "self", cspSelf, "inline", "eval":
		return true
	}
	return false
}

func isHTTPScheme(scheme string) bool {
	return scheme == "http" || scheme == "https"
}

func truncateRunes(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}

var cspResourceNouns = map[string]string{
	"child-src": "child", "connect-src": "connect", "font-src": "font", "img-src": "image",
	"manifest-src": "manifest", "media-src": "media", "object-src": "object", directiveScriptSrc: "script",
	directiveScriptSrcEl: "script", "style-src": "style", directiveStyleElem: "style",
}

var cspInlineMessages = map[string]string{
	directiveScriptAttr:  "Blocked unsafe 'script' element",
	directiveScriptSrcEl: "Blocked inline script attribute",
	directiveStyleElem:   "Blocked 'style' or 'link' element",
	directiveStyleAttr:   "Blocked style attribute",
	directiveScriptSrc:   "Blocked unsafe (eval() or inline) 'script'",
}

// cspMessage titles a violation with the wording Relay's get_message uses, so
// an issue reads the same as in Sentry.
func cspMessage(report sentryCSP) string {
	directive := report.EffectiveDirective
	if directive == directiveScriptSrc {
		switch report.BlockedURI {
		case "inline":
			return "Blocked unsafe inline 'script'"
		case "eval":
			return "Blocked unsafe eval() 'script'"
		}
	}
	if isInlineSource(report.BlockedURI) {
		if message, ok := cspInlineMessages[directive]; ok {
			return message
		}
		if noun, ok := cspResourceNouns[directive]; ok {
			return "Blocked inline '" + noun + "'"
		}
		return "Blocked inline '" + directive + "'"
	}
	source := cspSource(report.BlockedURI)
	switch directive {
	case "form-action":
		return "Blocked 'form' action to '" + source + "'"
	case directiveScriptAttr:
		return "Blocked inline script attribute from '" + source + "'"
	case directiveStyleAttr:
		return "Blocked style attribute from '" + source + "'"
	}
	if noun, ok := cspResourceNouns[directive]; ok {
		return "Blocked '" + noun + "' from '" + source + "'"
	}
	return "Blocked '" + directive + "' from '" + source + "'"
}

// cspTags are the tags Relay's get_tags sets. blocked-uri loses its query and
// fragment, which can carry tokens.
func cspTags(report sentryCSP) map[string]string {
	tags := map[string]string{
		"effective-directive": report.EffectiveDirective,
		"blocked-uri":         withoutQuery(report.BlockedURI),
	}
	if parsed, err := url.Parse(report.BlockedURI); err == nil && parsed.Host != "" && isHTTPScheme(parsed.Scheme) {
		tags["blocked-host"] = parsed.Hostname()
	}
	return tags
}

func withoutQuery(uri string) string {
	if index := strings.IndexAny(uri, "?#"); index >= 0 {
		return uri[:index]
	}
	return uri
}

// browserNoiseSchemes are the scheme entries of Sentry's
// DEFAULT_DISALLOWED_SOURCES (sentry.interfaces.security): browser extensions
// and browser-internal pages that a site's policy cannot act on.
var browserNoiseSchemes = []string{
	"about", "chrome", "chrome-extension", "chromeinvokeimmediate", "chromenull",
	"edge-extension", "jar", "mbinit", "ms-browser-extension", "moz-extension", "mxaddon-pkg",
	"resource", "safari-extension", "safari-web-extension", "symres", "tmtbff", "webviewprogressproxy",
}

// isBrowserNoise reports whether a violation came from a browser extension or
// a browser-internal page, judged on the same three URIs Relay's CSP filter
// reads.
func isBrowserNoise(report sentryCSP) bool {
	return slices.ContainsFunc([]string{report.BlockedURI, report.SourceFile, report.DocumentURI}, isBrowserNoiseURI)
}

func isBrowserNoiseURI(uri string) bool {
	lowered := strings.ToLower(strings.TrimSpace(uri))
	if strings.HasPrefix(lowered, "data:text/html,chromewebdata") {
		return true
	}
	scheme, _, _ := strings.Cut(lowered, ":")
	return scheme != "" && slices.Contains(browserNoiseSchemes, scheme)
}
