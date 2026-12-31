// Package markdown quotes untrusted text so it cannot leave the code span or
// block it is put in.
package markdown

import "strings"

const (
	minBlockFence = 3
	// Two backticks around nothing would open a code span that swallows our own text.
	emptyInline = "—"
)

func Inline(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" {
		return emptyInline
	}
	fence := fenceFor(text, 1)
	if strings.Contains(text, "`") {
		text = " " + text + " "
	}
	return fence + text + fence
}

func Block(text string) string {
	fence := fenceFor(text, minBlockFence)
	return fence + "\n" + text + "\n" + fence
}

func fenceFor(text string, minimum int) string {
	longest, run := 0, 0
	for _, character := range text {
		if character == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	return strings.Repeat("`", max(minimum, longest+1))
}
