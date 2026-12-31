package issue

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ramilS/faultline/internal/access"
)

// MaxCustomTitleLength bounds a user-set issue title, in characters.
const MaxCustomTitleLength = 255

var ErrInvalidTitle = errors.New("invalid issue title")

// NormalizeCustomTitle trims title and rejects one that is too long or holds a
// control character. "" is valid and resets the issue to its computed title.
func NormalizeCustomTitle(title string) (string, error) {
	trimmed := strings.TrimSpace(title)
	if !utf8.ValidString(trimmed) || utf8.RuneCountInString(trimmed) > MaxCustomTitleLength {
		return "", ErrInvalidTitle
	}
	if strings.IndexFunc(trimmed, unicode.IsControl) >= 0 {
		return "", ErrInvalidTitle
	}
	return trimmed, nil
}

// Rename sets the issue's custom title, or clears it when title is blank.
func (s *Service) Rename(ctx context.Context, scope access.Scope, actor Actor, id int64, title string) error {
	normalized, err := NormalizeCustomTitle(title)
	if err != nil {
		return err
	}
	if err := s.repository.Rename(ctx, scope, actor, id, normalized); err != nil {
		return fmt.Errorf("rename issue: %w", err)
	}
	return nil
}
