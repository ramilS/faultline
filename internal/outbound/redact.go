package outbound

import (
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	// MinRedactedLength keeps a short value, which a reply could contain by
	// chance, from being blanked everywhere.
	MinRedactedLength = 4
	redacted          = "[redacted]"
)

// BlankSecrets replaces every secret in text. Longer secrets go first, so that
// blanking one never leaves the rest of another.
func BlankSecrets(text string, secrets []string) string {
	ordered := slices.Clone(secrets)
	slices.SortStableFunc(ordered, func(one, other string) int { return len(other) - len(one) })
	for _, secret := range ordered {
		if len(secret) >= MinRedactedLength {
			text = strings.ReplaceAll(text, secret, redacted)
		}
	}
	return text
}

// Excerpt is the start of a reply, at most limit bytes, without secrets. They
// are blanked before the cut, so one cut in half is not left partly visible.
func Excerpt(reply []byte, secrets []string, limit int) string {
	return truncateBytes(BlankSecrets(strings.ToValidUTF8(string(reply), "\uFFFD"), secrets), limit)
}

// URLTokens lists the parts of target that look like a credential.
func URLTokens(target *url.URL) []string {
	parts := strings.Split(target.EscapedPath(), "/")
	for _, segment := range slices.Clone(parts) {
		if plain, err := url.PathUnescape(segment); err == nil {
			parts = append(parts, plain)
		}
	}
	for pair := range strings.SplitSeq(target.RawQuery, "&") {
		_, value, _ := strings.Cut(pair, "=")
		parts = append(parts, value)
	}
	for _, values := range target.Query() {
		parts = append(parts, values...)
	}
	return slices.DeleteFunc(parts, func(part string) bool { return !looksLikeToken(part) })
}

const (
	minTokenLength          = 16
	minTokenLengthWithDigit = 8
)

func looksLikeToken(part string) bool {
	return len(part) >= minTokenLength || len(part) >= minTokenLengthWithDigit && strings.ContainsAny(part, "0123456789")
}

func truncateBytes(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut]
}

// Truncate cuts value to limit characters, the last one an ellipsis.
func Truncate(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit-1]) + "…"
}

// OneLine collapses every run of whitespace to one space.
func OneLine(value string) string {
	return strings.Join(strings.Fields(value), " ")
}
