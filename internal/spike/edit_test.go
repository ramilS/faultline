package spike

import (
	"errors"
	"reflect"
	"testing"
)

func TestEditKeepsTheOverridesItDoesNotName(t *testing.T) {
	enabled, multiplier, floor := false, 20, 5000
	stored := Override{Enabled: &enabled, Multiplier: &multiplier}

	edited, err := Edit{FloorPerHour: &floor}.applyTo(stored)

	if want := (Override{Enabled: &enabled, Multiplier: &multiplier, FloorPerHour: &floor}); err != nil || !reflect.DeepEqual(edited, want) {
		t.Fatalf("edited = %+v, %v; want %+v", edited, err, want)
	}
}

func TestEditResetsEveryOverrideAndStandsAlone(t *testing.T) {
	enabled, tooSmall := false, 1
	stored := Override{Enabled: &enabled}

	if edited, err := (Edit{Reset: true}).applyTo(stored); err != nil || edited != (Override{}) {
		t.Fatalf("reset = %+v, %v; want no override", edited, err)
	}
	if _, err := (Edit{Reset: true, Enabled: &enabled}).applyTo(stored); !errors.Is(err, ErrResetWithSettings) {
		t.Fatalf("reset with a setting = %v, want ErrResetWithSettings", err)
	}
	if _, err := (Edit{Multiplier: &tooSmall}).applyTo(stored); !errors.Is(err, ErrInvalidSettings) {
		t.Fatalf("multiplier 1 = %v, want ErrInvalidSettings", err)
	}
}
