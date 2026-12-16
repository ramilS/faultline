package project

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/ramilS/faultline/internal/alloweddomains"
)

func storedProject() Project {
	limit := 600
	return Project{
		ID: 7, Slug: "web", Name: "Web", Platform: PlatformJavaScript, AllowedDomains: []string{"a.example", "b.example"},
		EventRateLimitPerMinute: &limit, SourceLinks: SourceLinks{Template: "https://git.example/{path}", StackRoot: "/app"},
	}
}

func TestEditProjectKeepsEverySettingItDoesNotName(t *testing.T) {
	repository := &fakeProjects{project: storedProject()}
	root := " src "

	before, after, err := NewService(repository, &fakeKeys{}).EditProject(t.Context(), "web", ProjectEdit{
		AddAllowedDomains: []string{"https://C.example/path"}, RemoveAllowedDomains: []string{"A.example"}, SourceRoot: &root,
	})

	if err != nil {
		t.Fatalf("EditProject: %v", err)
	}
	want := storedProject()
	if !reflect.DeepEqual(before, want) {
		t.Fatalf("before = %+v, want the stored project", before)
	}
	want.AllowedDomains = []string{"b.example", "c.example"}
	want.SourceLinks.SourceRoot = "src"
	if !reflect.DeepEqual(after, want) {
		t.Fatalf("after = %+v, want %+v", after, want)
	}
}

func TestEditProjectRemovesTheRateLimitWithZero(t *testing.T) {
	repository := &fakeProjects{project: storedProject()}
	none := NoEventRateLimit

	_, after, err := NewService(repository, &fakeKeys{}).EditProject(t.Context(), "web", ProjectEdit{EventRateLimitPerMinute: &none})

	if err != nil || after.EventRateLimitPerMinute != nil {
		t.Fatalf("limit = %v, %v; want none", after.EventRateLimitPerMinute, err)
	}
}

func TestEditProjectAppliesNothingWhenOneFieldIsInvalid(t *testing.T) {
	name, platform, badLink, negative := "New name", "cobol", "ftp://x/{path}", -1
	cases := map[string]struct {
		edit ProjectEdit
		want error
	}{
		"platform":   {ProjectEdit{Name: &name, Platform: &platform}, ErrInvalidProject},
		"rate limit": {ProjectEdit{Name: &name, EventRateLimitPerMinute: &negative}, ErrInvalidEventRateLimit},
		"domain":     {ProjectEdit{Name: &name, AddAllowedDomains: []string{"not a host"}}, alloweddomains.ErrInvalid},
		"same domain added and removed": {
			ProjectEdit{Name: &name, AddAllowedDomains: []string{"x.example"}, RemoveAllowedDomains: []string{"X.example"}}, alloweddomains.ErrInvalid,
		},
	}
	for label, testCase := range cases {
		t.Run(label, func(t *testing.T) {
			repository := &fakeProjects{project: storedProject()}

			_, _, err := NewService(repository, &fakeKeys{}).EditProject(t.Context(), "web", testCase.edit)

			if !errors.Is(err, testCase.want) || repository.project.Name != "Web" {
				t.Fatalf("error = %v, name = %q; want %v and the name kept", err, repository.project.Name, testCase.want)
			}
		})
	}
	repository := &fakeProjects{project: storedProject()}
	_, _, err := NewService(repository, &fakeKeys{}).EditProject(t.Context(), "web", ProjectEdit{Name: &name, SourceLinkTemplate: &badLink})
	if _, ok := errors.AsType[*SourceLinksError](err); !ok || repository.project.Name != "Web" {
		t.Fatalf("source link error = %v, name = %q", err, repository.project.Name)
	}
}

func TestEditProjectCountsTheStoredDomainsAgainstTheLimit(t *testing.T) {
	stored := storedProject()
	stored.AllowedDomains = slices.Repeat([]string{"full.example"}, alloweddomains.MaxDomains)
	repository := &fakeProjects{project: stored}

	_, _, err := NewService(repository, &fakeKeys{}).EditProject(t.Context(), "web", ProjectEdit{AddAllowedDomains: []string{"one-more.example"}})

	if !errors.Is(err, alloweddomains.ErrInvalid) {
		t.Fatalf("error = %v, want ErrInvalid past the domain limit", err)
	}
}
