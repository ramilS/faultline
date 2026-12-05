package savedfilter

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/ramilS/faultline/internal/access"
)

type fakeRepository struct {
	created *Input
}

func (f *fakeRepository) List(context.Context, access.Scope, int64, string) ([]Filter, error) {
	return nil, nil
}

func (f *fakeRepository) Create(_ context.Context, _ access.Scope, _ int64, input Input) (Filter, error) {
	f.created = &input
	return Filter{Name: input.Name}, nil
}

func (f *fakeRepository) Delete(context.Context, int64, int64) error {
	return nil
}

func TestCreateStoresTheTrimmedName(t *testing.T) {
	repository := &fakeRepository{}

	_, err := NewService(repository).Create(context.Background(), access.Unrestricted(), 1,
		Input{ProjectSlug: "web", Name: "  Mine, unresolved  ", Query: "assigned=me", Shared: true})

	if err != nil {
		t.Fatal(err)
	}
	if repository.created == nil || repository.created.Name != "Mine, unresolved" || !repository.created.Shared {
		t.Fatalf("created %+v", repository.created)
	}
}

func TestCreateRefusesInvalidInputBeforeTheRepository(t *testing.T) {
	cases := map[string]struct {
		input Input
		want  error
	}{
		"blank name":           {Input{ProjectSlug: "web", Name: "  "}, ErrInvalidName},
		"long name":            {Input{ProjectSlug: "web", Name: strings.Repeat("я", MaxNameLength+1)}, ErrInvalidName},
		"control character":    {Input{ProjectSlug: "web", Name: "a\tb"}, ErrInvalidName},
		"long query":           {Input{ProjectSlug: "web", Name: "x", Query: strings.Repeat("q", MaxQueryLength+1)}, ErrInvalidQuery},
		"shared every-project": {Input{Name: "x", Shared: true}, ErrSharedWithoutProject},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			repository := &fakeRepository{}

			_, err := NewService(repository).Create(context.Background(), access.Unrestricted(), 1, testCase.input)

			if !errors.Is(err, testCase.want) {
				t.Fatalf("err = %v, want %v", err, testCase.want)
			}
			if repository.created != nil {
				t.Fatal("repository reached with invalid input")
			}
		})
	}
}

func TestCreateAcceptsANameAtTheLimit(t *testing.T) {
	_, err := NewService(&fakeRepository{}).Create(context.Background(), access.Unrestricted(), 1,
		Input{Name: strings.Repeat("я", MaxNameLength)})

	if err != nil {
		t.Fatal(err)
	}
}
