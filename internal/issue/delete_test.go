package issue

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/ramilS/faultline/internal/access"
)

func TestDeleteIssueReportsNotFoundWhenNothingWasDeleted(t *testing.T) {
	for _, testCase := range []struct {
		name    string
		deleted int
		wantErr error
	}{
		{name: "deleted", deleted: 1, wantErr: nil},
		{name: "missing", deleted: 0, wantErr: ErrNotFound},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			service := NewService(&fakeRepository{deleted: testCase.deleted})
			err := service.DeleteIssue(t.Context(), access.Unrestricted(), 7)
			if !errors.Is(err, testCase.wantErr) {
				t.Fatalf("DeleteIssue error = %v, want %v", err, testCase.wantErr)
			}
		})
	}
}

func TestDeleteIssuesValidatesTheSelection(t *testing.T) {
	tooMany := make([]int64, MaxDeleteIDs+1)
	for index := range tooMany {
		tooMany[index] = int64(index + 1)
	}
	for _, testCase := range []struct {
		name    string
		ids     []int64
		wantIDs []int64
		wantErr bool
	}{
		{name: "empty", ids: nil, wantErr: true},
		{name: "non-positive id", ids: []int64{3, 0}, wantErr: true},
		{name: "over the cap", ids: tooMany, wantErr: true},
		{name: "duplicates collapse", ids: []int64{9, 3, 9}, wantIDs: []int64{3, 9}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			repository := &fakeRepository{deleted: 2}
			_, err := NewService(repository).DeleteIssues(t.Context(), access.Unrestricted(), testCase.ids)
			if testCase.wantErr {
				if !errors.Is(err, ErrInvalidSelection) || repository.deleteCalls != 0 {
					t.Fatalf("error = %v, repository calls = %d; want ErrInvalidSelection and no call", err, repository.deleteCalls)
				}
				return
			}
			if err != nil || !slices.Equal(repository.lastDeleteIDs, testCase.wantIDs) {
				t.Fatalf("error = %v, ids = %v; want nil and %v", err, repository.lastDeleteIDs, testCase.wantIDs)
			}
		})
	}
}

func TestDeleteMatchingRequiresOneProjectAndNoCursor(t *testing.T) {
	for _, testCase := range []struct {
		name    string
		filters ListFilters
		wantErr error
	}{
		{name: "every project", filters: ListFilters{}, wantErr: ErrInvalidSelection},
		{name: "cursor", filters: ListFilters{ProjectSlug: "web", Cursor: &Cursor{Sort: SortLastSeen}}, wantErr: ErrInvalidSelection},
		{name: "invalid window", filters: ListFilters{ProjectSlug: "web", Window: Window{Trailing: -time.Hour}}, wantErr: ErrInvalidWindow},
		{name: "one project", filters: ListFilters{ProjectSlug: "web"}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			repository := &fakeRepository{deleteResult: DeleteResult{Deleted: 4, HasMore: true}}
			result, err := NewService(repository).DeleteMatching(t.Context(), testCase.filters)
			if testCase.wantErr != nil {
				if !errors.Is(err, testCase.wantErr) || repository.deleteCalls != 0 {
					t.Fatalf("error = %v, calls = %d; want %v and no call", err, repository.deleteCalls, testCase.wantErr)
				}
				return
			}
			if err != nil || result != (DeleteResult{Deleted: 4, HasMore: true}) {
				t.Fatalf("result = %+v, error = %v", result, err)
			}
		})
	}
}
