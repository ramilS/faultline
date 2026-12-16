package inboundfilter

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

type memoryRepository struct {
	Repository
	config Config
}

func (m *memoryRepository) Edit(_ context.Context, _ int64, edit func(Config) (Config, error)) (before, after Config, err error) {
	before = m.config
	if after, err = edit(before); err != nil {
		return Config{}, Config{}, err
	}
	m.config = after
	return before, after, nil
}

const storedRuleID = "00000000000000aa"

func storedConfig() Config {
	return Config{
		Presets: []PresetID{PresetScriptError, PresetCrawlers},
		Rules:   []Rule{{ID: storedRuleID, Kind: KindMessage, Mode: ModeGlob, Pattern: "boom*"}, {ID: "00000000000000bb", Kind: KindRelease, Mode: ModeGlob, Pattern: "1.*"}},
	}
}

func TestEditTouchesOnlyTheNamedFilters(t *testing.T) {
	repository := &memoryRepository{config: storedConfig()}

	_, after, err := NewService(repository).Edit(t.Context(), 1, Edit{
		EnablePresets: []PresetID{PresetBrowserExtensions}, DisablePresets: []PresetID{PresetCrawlers},
		AddRules:      []Rule{{Kind: KindRelease, Mode: ModeGlob, Pattern: " 1.* "}, {Kind: KindEnvironment, Mode: ModeGlob, Pattern: "dev"}},
		RemoveRuleIDs: []string{storedRuleID},
	})

	if err != nil {
		t.Fatalf("Edit: %v", err)
	}
	if want := []PresetID{PresetScriptError, PresetBrowserExtensions}; !reflect.DeepEqual(after.Presets, want) {
		t.Fatalf("presets = %v, want %v", after.Presets, want)
	}
	if len(after.Rules) != 2 || after.Rules[0].ID != "00000000000000bb" || after.Rules[1].Pattern != "dev" || after.Rules[1].ID == "" {
		t.Fatalf("rules = %+v, want the kept release rule once and a new environment rule", after.Rules)
	}
}

func TestEditRefusalsStoreNothing(t *testing.T) {
	enable := []PresetID{PresetBrowserExtensions}
	cases := map[string]Edit{
		"unknown rule id":     {EnablePresets: enable, RemoveRuleIDs: []string{"00000000000000ff"}},
		"unknown preset":      {EnablePresets: enable, DisablePresets: []PresetID{"localhost"}},
		"contradictory":       {EnablePresets: enable, DisablePresets: enable},
		"matches every event": {EnablePresets: enable, AddRules: []Rule{{Kind: KindMessage, Mode: ModeRegex, Pattern: ".*"}}},
	}
	for name, edit := range cases {
		t.Run(name, func(t *testing.T) {
			repository := &memoryRepository{config: storedConfig()}

			_, _, err := NewService(repository).Edit(t.Context(), 1, edit)

			if !errors.Is(err, ErrInvalidConfig) || !reflect.DeepEqual(repository.config, storedConfig()) {
				t.Fatalf("error = %v, stored = %+v; want ErrInvalidConfig and nothing stored", err, repository.config)
			}
		})
	}
}
