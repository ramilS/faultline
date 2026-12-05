package fixprompt

import (
	"context"
	"errors"
	"testing"
)

type memoryRepository struct {
	stored *string
	writes int
}

func (r *memoryRepository) Template(context.Context, int64) (*string, error) {
	return r.stored, nil
}

func (r *memoryRepository) SetTemplate(_ context.Context, _ int64, template *string) error {
	r.stored = template
	r.writes++
	return nil
}

func TestServiceServesTheDefaultUntilACustomTemplateIsSaved(t *testing.T) {
	repository := &memoryRepository{}
	service := NewService(repository)

	setting, err := service.Get(t.Context(), 1)
	if err != nil || setting != (Setting{Template: DefaultTemplate}) {
		t.Fatalf("setting = %+v, err = %v", setting, err)
	}

	saved, err := service.Update(t.Context(), 1, new("Fix {{title}}"))
	if err != nil || saved != (Setting{Template: "Fix {{title}}", Custom: true}) {
		t.Fatalf("saved = %+v, err = %v", saved, err)
	}
	if setting, _ := service.Get(t.Context(), 1); setting != saved {
		t.Fatalf("Get after Update = %+v, want %+v", setting, saved)
	}
}

func TestServiceStoresTheDefaultTextAsNoCustomTemplate(t *testing.T) {
	for name, template := range map[string]*string{"null": nil, "default text": new(DefaultTemplate)} {
		t.Run(name, func(t *testing.T) {
			repository := &memoryRepository{stored: new("Fix {{title}}")}

			setting, err := NewService(repository).Update(t.Context(), 1, template)

			if err != nil || repository.stored != nil || setting != (Setting{Template: DefaultTemplate}) {
				t.Fatalf("stored = %v, setting = %+v, err = %v", repository.stored, setting, err)
			}
		})
	}
}

func TestServiceRefusesAnInvalidTemplateWithoutWriting(t *testing.T) {
	repository := &memoryRepository{}

	_, err := NewService(repository).Update(t.Context(), 1, new("{{secret}}"))

	if !errors.Is(err, ErrInvalidTemplate) || repository.writes != 0 {
		t.Fatalf("err = %v, writes = %d", err, repository.writes)
	}
}
