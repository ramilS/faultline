// Package feedback holds the user feedback Sentry SDKs send alongside events,
// as the dashboard and API read it.
package feedback

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/ramilS/faultline/internal/access"
)

// Feedback is one stored submission. IssueID is nil until the associated
// event is stored, and stays nil for feedback that names no event.
type Feedback struct {
	FeedbackID        uuid.UUID
	AssociatedEventID *uuid.UUID
	IssueID           *int64
	ReceivedAt        time.Time
	Source            string
	Name              *string
	ContactEmail      *string
	Message           string
	URL               *string
	Environment       *string
	Release           *string
}

// Page is the newest submissions and the total count they were taken from.
type Page struct {
	Items []Feedback
	Total int64
}

// Repository reads stored feedback. IssueFeedback reports issue.ErrNotFound
// for an issue outside scope.
type Repository interface {
	IssueFeedback(ctx context.Context, scope access.Scope, issueID int64, limit int) (Page, error)
	ProjectFeedback(ctx context.Context, projectID int64, limit int) (Page, error)
}
