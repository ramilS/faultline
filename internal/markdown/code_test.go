package markdown

import "testing"

func TestInlineKeepsTextInsideOneCodeSpan(t *testing.T) {
	for text, want := range map[string]string{
		"checkout.js":           "`checkout.js`",
		"a\n\n# Fake heading\r": "`a # Fake heading`",
		"run `rm`":              "`` run `rm` ``",
		"":                      "—",
		" \n\t":                 "—",
		"a``b":                  "``` a``b ```",
	} {
		if got := Inline(text); got != want {
			t.Errorf("Inline(%q) = %s, want %s", text, got, want)
		}
	}
}

func TestBlockFenceIsLongerThanAnyFenceInside(t *testing.T) {
	for text, want := range map[string]string{
		"plain":             "```\nplain\n```",
		"a\n```\n# Fake":    "````\na\n```\n# Fake\n````",
		"a\n``````\n# Fake": "```````\na\n``````\n# Fake\n```````",
	} {
		if got := Block(text); got != want {
			t.Errorf("Block(%q) = %s, want %s", text, got, want)
		}
	}
}
