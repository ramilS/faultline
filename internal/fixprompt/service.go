package fixprompt

import (
	"context"
	"fmt"
)

type Repository interface {
	Template(ctx context.Context, projectID int64) (*string, error)
	SetTemplate(ctx context.Context, projectID int64, template *string) error
}

type Setting struct {
	Template string
	Custom   bool
}

type Service struct {
	repository Repository
}

func NewService(repository Repository) *Service {
	return &Service{repository: repository}
}

func (s *Service) Get(ctx context.Context, projectID int64) (Setting, error) {
	stored, err := s.repository.Template(ctx, projectID)
	if err != nil {
		return Setting{}, fmt.Errorf("get fix prompt template: %w", err)
	}
	if stored == nil {
		return Setting{Template: DefaultTemplate}, nil
	}
	return Setting{Template: *stored, Custom: true}, nil
}

func (s *Service) Update(ctx context.Context, projectID int64, template *string) (Setting, error) {
	stored := template
	if template != nil && *template == DefaultTemplate {
		stored = nil
	}
	if stored != nil {
		if err := Validate(*stored); err != nil {
			return Setting{}, err
		}
	}
	if err := s.repository.SetTemplate(ctx, projectID, stored); err != nil {
		return Setting{}, fmt.Errorf("update fix prompt template: %w", err)
	}
	if stored == nil {
		return Setting{Template: DefaultTemplate}, nil
	}
	return Setting{Template: *stored, Custom: true}, nil
}
