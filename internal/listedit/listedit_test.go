package listedit

import (
	"slices"
	"testing"
)

func TestApplyKeepsTheItemsItWasNotToldAbout(t *testing.T) {
	edited, err := Apply([]string{"a", "b", "c"}, []string{"d", "a", "d"}, []string{"b", "unknown"})

	if err != nil || !slices.Equal(edited, []string{"a", "c", "d"}) {
		t.Fatalf("Apply = %v, %v; want [a c d]", edited, err)
	}
}

func TestApplyRefusesAnItemBothAddedAndRemoved(t *testing.T) {
	if edited, err := Apply([]string{"a"}, []string{"b"}, []string{"b"}); err == nil {
		t.Fatalf("Apply = %v, want an error", edited)
	}
}

func TestDiffNamesBothDirections(t *testing.T) {
	added, removed := Diff([]string{"a", "b"}, []string{"b", "c"})

	if !slices.Equal(added, []string{"c"}) || !slices.Equal(removed, []string{"a"}) {
		t.Fatalf("Diff = +%v -%v, want +[c] -[a]", added, removed)
	}
}
