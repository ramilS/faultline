package issue

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/ramilS/faultline/internal/access"
)

func TestRenameStoresTheTrimmedTitle(t *testing.T) {
	repository := &fakeRepository{}
	service := NewService(repository)

	if err := service.Rename(context.Background(), access.Scope{}, Actor{}, 1, "  Checkout fails  "); err != nil {
		t.Fatal(err)
	}

	if repository.renamedTo == nil || *repository.renamedTo != "Checkout fails" {
		t.Fatalf("renamed to %v, want the trimmed title", repository.renamedTo)
	}
}

func TestRenameWithABlankTitleResetsIt(t *testing.T) {
	repository := &fakeRepository{}
	service := NewService(repository)

	if err := service.Rename(context.Background(), access.Scope{}, Actor{}, 1, "   "); err != nil {
		t.Fatal(err)
	}

	if repository.renamedTo == nil || *repository.renamedTo != "" {
		t.Fatalf("renamed to %v, want reset", repository.renamedTo)
	}
}

func TestRenameRejectsAnInvalidTitleBeforeTheRepository(t *testing.T) {
	for name, title := range map[string]string{
		"too long":          strings.Repeat("é", MaxCustomTitleLength+1),
		"newline":           "first\nsecond",
		"control character": "bell\a",
		"invalid utf-8":     "\xff",
	} {
		t.Run(name, func(t *testing.T) {
			repository := &fakeRepository{}
			service := NewService(repository)

			err := service.Rename(context.Background(), access.Scope{}, Actor{}, 1, title)

			if !errors.Is(err, ErrInvalidTitle) {
				t.Fatalf("err = %v, want ErrInvalidTitle", err)
			}
			if repository.renamedTo != nil {
				t.Fatal("repository reached with an invalid title")
			}
		})
	}
}

func TestRenameAcceptsATitleAtTheLimit(t *testing.T) {
	repository := &fakeRepository{}
	service := NewService(repository)

	if err := service.Rename(context.Background(), access.Scope{}, Actor{}, 1, strings.Repeat("é", MaxCustomTitleLength)); err != nil {
		t.Fatal(err)
	}
}
