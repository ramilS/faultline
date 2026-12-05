package ingest

import (
	"strings"

	"github.com/ramilS/faultline/internal/grouping"
)

const (
	maxFrameFilenames      = 64
	maxFrameFilenameLength = 512
)

// frameFilenames lists the distinct filenames of the grouped exception's
// frames, newline-separated, for the issue's filename search. A newline cannot
// occur inside a stored name, so a search never matches across two of them.
func frameFilenames(exception *grouping.Exception) string {
	if exception == nil {
		return ""
	}
	seen := make(map[string]struct{}, len(exception.Frames))
	names := make([]string, 0, min(len(exception.Frames), maxFrameFilenames))
	for _, frame := range exception.Frames {
		name := strings.TrimSpace(frame.Filename)
		if name == "" || len(name) > maxFrameFilenameLength || strings.ContainsAny(name, "\r\n") {
			continue
		}
		if _, duplicate := seen[name]; duplicate {
			continue
		}
		seen[name] = struct{}{}
		names = append(names, name)
		if len(names) == maxFrameFilenames {
			break
		}
	}
	return strings.Join(names, "\n")
}
