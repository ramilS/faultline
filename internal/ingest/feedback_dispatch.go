package ingest

import (
	"time"

	"github.com/google/uuid"

	"github.com/ramilS/faultline/internal/scrub"
	"github.com/ramilS/faultline/internal/storage"
)

// dispatchFeedbackRows sends each feedback that dedup has not seen. One whose
// associated event came in the same envelope goes to that event's shard, so it
// is never persisted ahead of the event it links to.
func dispatchFeedbackRows(projectID int64, feedback []Feedback, receivedAt time.Time, eventShards map[uuid.UUID]string, dedup *Deduplicator, scrubber *scrub.Scrubber, dispatch FeedbackDispatcher) {
	if dispatch == nil {
		return
	}
	for _, submission := range feedback {
		if dedup.Seen(projectID, submission.FeedbackID) {
			continue
		}
		hint := submission.FeedbackID.String()
		if submission.AssociatedEventID != nil {
			if shard, ok := eventShards[*submission.AssociatedEventID]; ok {
				hint = shard
			}
		}
		dispatch(hint, projectID, []storage.FeedbackRow{feedbackRow(projectID, submission, receivedAt, scrubber)})
	}
}

func feedbackRow(projectID int64, submission Feedback, receivedAt time.Time, scrubber *scrub.Scrubber) storage.FeedbackRow {
	return storage.FeedbackRow{
		ProjectID:         projectID,
		FeedbackID:        submission.FeedbackID,
		AssociatedEventID: submission.AssociatedEventID,
		ReceivedAt:        receivedAt,
		Source:            submission.Source,
		Name:              scrubOptionalField(scrubber, "name", submission.Name),
		ContactEmail:      scrubOptionalField(scrubber, "contact_email", submission.ContactEmail),
		Message:           scrubField(scrubber, "message", submission.Message),
		URL:               scrubOptionalField(scrubber, "url", submission.URL),
		Environment:       submission.Environment,
		Release:           submission.Release,
	}
}

func scrubField(scrubber *scrub.Scrubber, key, value string) string {
	if scrubber.RedactsKey(key) {
		return scrub.Filtered
	}
	return scrubber.String(value)
}

func scrubOptionalField(scrubber *scrub.Scrubber, key string, value *string) *string {
	if value == nil {
		return nil
	}
	scrubbed := scrubField(scrubber, key, *value)
	return &scrubbed
}
