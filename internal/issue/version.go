package issue

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// Version is comparable with slices.Compare and, stored as bigint[], with Postgres's array operators:
// four numbers, then 0 for a pre-release and 1 for a final version.
type Version []int64

const versionNumbers = 4

var versionPattern = regexp.MustCompile(`^v?(\d{1,9}(?:\.\d{1,9}){1,3})(-[0-9A-Za-z][0-9A-Za-z.-]{0,63})?$`)

var ErrInvalidResolvedIn = errors.New("must be a version such as 0.5.2, without a package or build number")

// ParseVersion reads the version of a release named version or package@version+build.
// The build number does not take part: a fix is named by version.
func ParseVersion(release string) (Version, bool) {
	name := release[strings.LastIndexByte(release, '@')+1:]
	name, _, _ = strings.Cut(name, "+")
	matched := versionPattern.FindStringSubmatch(name)
	if matched == nil {
		return nil, false
	}
	version := make(Version, versionNumbers+1)
	for index, number := range strings.Split(matched[1], ".") {
		parsed, err := strconv.ParseInt(number, 10, 64)
		if err != nil {
			return nil, false
		}
		version[index] = parsed
	}
	if matched[2] == "" {
		version[versionNumbers] = 1
	}
	return version, true
}

type ResolvedIn struct {
	Release string
	Version Version
}

func NewResolvedIn(release string) (ResolvedIn, error) {
	release = strings.TrimSpace(release)
	version, ok := ParseVersion(release)
	if !ok || strings.ContainsAny(release, "@+") {
		return ResolvedIn{}, ErrInvalidResolvedIn
	}
	return ResolvedIn{Release: release, Version: version}, nil
}
