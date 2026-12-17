// Package listedit applies an addition and a removal to a stored list, so a
// caller changes the items it names and cannot drop the ones it never saw.
package listedit

import (
	"fmt"
	"slices"
)

// Apply returns current without the items of remove and with the items of add
// it did not already hold, in order. An item in both lists is an error.
func Apply[T comparable](current, add, remove []T) ([]T, error) {
	for _, item := range add {
		if slices.Contains(remove, item) {
			return nil, fmt.Errorf("%v is listed both to add and to remove", item)
		}
	}
	edited := make([]T, 0, len(current)+len(add))
	for _, item := range current {
		if !slices.Contains(remove, item) {
			edited = append(edited, item)
		}
	}
	for _, item := range add {
		if !slices.Contains(edited, item) {
			edited = append(edited, item)
		}
	}
	return edited, nil
}

func Diff[T comparable](before, after []T) (added, removed []T) {
	return missing(after, before), missing(before, after)
}

func missing[T comparable](from, in []T) []T {
	items := make([]T, 0)
	for _, item := range from {
		if !slices.Contains(in, item) {
			items = append(items, item)
		}
	}
	return items
}
