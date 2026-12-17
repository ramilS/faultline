package scrub

import (
	"errors"
	"reflect"
	"testing"
)

func TestAddOnlyWidensTheConfiguration(t *testing.T) {
	stored := Config{
		Enabled: false, ExtraFields: []string{"passport"}, SafeFields: []string{"token_count"},
		Rules: []Rule{{Name: "Bot", Pattern: `bot\d+`}},
	}
	repository := &fakeRepository{config: stored}

	before, after, err := NewService(repository).Add(t.Context(), 1, Additions{
		Rules: []Rule{{Name: " Bot ", Pattern: `bot\d+`}, {Name: "Order", Pattern: `ord-\d+`}}, ExtraFields: []string{"Passport", "iban"},
	})

	if err != nil || !reflect.DeepEqual(before, stored) {
		t.Fatalf("before = %+v, %v; want %+v", before, err, stored)
	}
	want := Config{
		Enabled: false, ExtraFields: []string{"passport", "iban"}, SafeFields: []string{"token_count"},
		Rules: []Rule{{Name: "Bot", Pattern: `bot\d+`}, {Name: "Order", Pattern: `ord-\d+`}},
	}
	if !reflect.DeepEqual(after, want) {
		t.Fatalf("after = %+v, want %+v", after, want)
	}
}

func TestAddRefusesAnInvalidRuleAndKeepsWhatIsStored(t *testing.T) {
	repository := &fakeRepository{config: DefaultConfig(), globalRules: []Rule{{Name: "Bot", Pattern: `bot\d+`}}}
	invalid := []Rule{{Name: "bad", Pattern: `(`}}

	_, _, projectErr := NewService(repository).Add(t.Context(), 1, Additions{Rules: invalid, ExtraFields: []string{"iban"}})
	_, _, globalErr := NewService(repository).AddGlobal(t.Context(), invalid)

	if !errors.Is(projectErr, ErrInvalidConfig) || !errors.Is(globalErr, ErrInvalidConfig) {
		t.Fatalf("errors = %v, %v; want ErrInvalidConfig", projectErr, globalErr)
	}
	if !reflect.DeepEqual(repository.config, DefaultConfig()) || len(repository.globalRules) != 1 {
		t.Fatalf("stored = %+v, %+v; want both unchanged", repository.config, repository.globalRules)
	}
}

func TestAddGlobalKeepsTheStoredRules(t *testing.T) {
	repository := &fakeRepository{globalRules: []Rule{{Name: "Bot", Pattern: `bot\d+`}}}

	_, after, err := NewService(repository).AddGlobal(t.Context(), []Rule{{Name: "Order", Pattern: `ord-\d+`}})

	if err != nil || len(after) != 2 || after[0].Name != "Bot" || after[1].Name != "Order" {
		t.Fatalf("AddGlobal = %+v, %v; want Bot then Order", after, err)
	}
}

func TestAddSkipsARuleThatAlreadyRunsBeforeTheBuiltIns(t *testing.T) {
	stored := Rule{Name: "Bot", Pattern: `bot\d+`}
	later := stored
	later.AfterBuiltIns = true
	repository := &fakeRepository{globalRules: []Rule{stored}}

	_, after, err := NewService(repository).AddGlobal(t.Context(), []Rule{later})

	if err != nil || !reflect.DeepEqual(after, []Rule{stored}) {
		t.Fatalf("AddGlobal = %+v, %v; want only the stored rule", after, err)
	}
}
