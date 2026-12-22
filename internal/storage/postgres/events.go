package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ramilS/faultline/internal/ingest"
	"github.com/ramilS/faultline/internal/issue"
	"github.com/ramilS/faultline/internal/notify"
	"github.com/ramilS/faultline/internal/storage"
)

// maxTagValuesPerKey bounds the distinct values retained per (issue, key).
// Values beyond the cap collapse into otherTagValue so a high-cardinality tag
// cannot grow issue_tag_values without limit.
const maxTagValuesPerKey = 200

// otherTagValue is the bucket that absorbs tag values past maxTagValuesPerKey.
const otherTagValue = "<other>"

type eventSink struct {
	pool        *pgxpool.Pool
	afterCommit func(storage.Batch, map[string]int64)
	reportError func(error)
}

var _ storage.EventSink = (*eventSink)(nil)

// NewEventSink returns a storage.EventSink that persists batches into the
// releases, issues, events, and issue_tag_values tables backed by pool, and
// queues a notification delivery for every issue a batch creates or reopens.
func NewEventSink(pool *pgxpool.Pool) storage.EventSink {
	return NewEventSinkWithOptions(pool, EventSinkOptions{})
}

// EventSinkOptions configures NewEventSinkWithOptions. AfterCommit receives
// every committed batch with the issue each delta's fingerprint was stored
// on; it runs on the persisting shard, so it must not block.
type EventSinkOptions struct {
	AfterCommit func(storage.Batch, map[string]int64)
	// ReportError receives failures of the work done after a batch commits.
	ReportError func(error)
}

func NewEventSinkWithOptions(pool *pgxpool.Pool, options EventSinkOptions) storage.EventSink {
	afterCommit := options.AfterCommit
	if afterCommit == nil {
		afterCommit = func(storage.Batch, map[string]int64) {}
	}
	reportError := options.ReportError
	if reportError == nil {
		reportError = func(error) {}
	}
	return &eventSink{pool: pool, afterCommit: afterCommit, reportError: reportError}
}

// PersistBatch writes one shard flush in a single transaction: it registers new
// releases, upserts issue counters (auto-reopening resolved issues), COPYs the
// event rows, COPYs the span rows, stores user feedback, accumulates tag facets
// and users, and reopens ignored issues whose ignore condition the batch met.
// After the commit it links feedback to events another batch stored at the
// same time. Callers must ensure each fingerprint appears at most once in
// Issues; ON CONFLICT DO UPDATE rejects a fingerprint that would be affected
// twice in the same statement.
func (sink *eventSink) PersistBatch(ctx context.Context, batch storage.Batch) error {
	if len(batch.Issues) == 0 && len(batch.Events) == 0 && len(batch.Spans) == 0 && len(batch.Feedback) == 0 {
		return nil
	}

	tx, err := sink.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin persist batch: %w", err)
	}
	defer tx.Rollback(ctx)

	newReleases, err := insertReleases(ctx, tx, batch)
	if err != nil {
		return err
	}
	issueIDs, transitions, err := upsertIssues(ctx, tx, batch)
	if err != nil {
		return err
	}
	if err := copyEvents(ctx, tx, batch, issueIDs); err != nil {
		return err
	}
	if err := copySpans(ctx, tx, batch); err != nil {
		return err
	}
	pending, err := insertFeedback(ctx, tx, batch)
	if err != nil {
		return err
	}
	if err := upsertTagValues(ctx, tx, batch, issueIDs); err != nil {
		return err
	}
	if err := upsertUserIdentities(ctx, tx, batch, issueIDs); err != nil {
		return err
	}
	if err := escalateIgnoredIssues(ctx, tx, issueIDs, transitions); err != nil {
		return err
	}
	if err := markRegressions(ctx, tx, batch, issueIDs, transitions); err != nil {
		return err
	}
	if err := enqueueNotifications(ctx, tx, batch, issueIDs, transitions, newReleases); err != nil {
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit persist batch: %w", err)
	}
	sink.afterCommit(batch, issueIDs)
	sink.linkFeedbackAfterCommit(ctx, batch, issueIDs, pending)
	return nil
}

// linkFeedbackAfterCommit links feedback and events that two concurrent
// batches stored. A failure is reported, not returned: the batch is committed,
// and a durable pipeline would persist it a second time.
func (sink *eventSink) linkFeedbackAfterCommit(ctx context.Context, batch storage.Batch, issueIDs map[string]int64, pending pendingFeedback) {
	if err := linkFeedbackToEvents(ctx, sink.pool, batch, issueIDs); err != nil {
		sink.reportError(err)
	}
	if err := linkPendingFeedback(ctx, sink.pool, batch.ProjectID, pending); err != nil {
		sink.reportError(err)
	}
}

// insertReleases registers the batch's releases and returns the ones that
// receive their first event with it. Locking the rows in id order makes a
// second batch of the same release wait, without deadlocking against one that
// holds another release, and then see first_event_at set, so each release is
// returned once.
func insertReleases(ctx context.Context, tx pgx.Tx, batch storage.Batch) ([]string, error) {
	if len(batch.Releases) == 0 {
		return nil, nil
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO releases (project_id, version)
		SELECT $1, version FROM unnest($2::text[]) AS version
		ON CONFLICT (project_id, version) DO NOTHING
	`, batch.ProjectID, batch.Releases); err != nil {
		return nil, fmt.Errorf("insert releases: %w", err)
	}
	rows, err := tx.Query(ctx, `
		WITH unseen AS (
			SELECT id FROM releases
			WHERE project_id = $1 AND version = ANY($2::text[]) AND first_event_at IS NULL
			ORDER BY id
			FOR UPDATE
		)
		UPDATE releases r SET first_event_at = now()
		FROM unseen WHERE r.id = unseen.id AND r.first_event_at IS NULL
		RETURNING r.version
	`, batch.ProjectID, batch.Releases)
	if err != nil {
		return nil, fmt.Errorf("mark first events of releases: %w", err)
	}
	live, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("mark first events of releases: %w", err)
	}
	return live, nil
}

// issueTransition is an issue a batch created, reopened from resolved, or
// reopened from ignored — the changes channels can be notified of.
type issueTransition struct {
	trigger notify.Trigger
	level   string
	// resolvedIn is the version a reopened issue had been resolved in, or nil.
	resolvedIn issue.Version
}

func escalateIgnoredIssues(ctx context.Context, tx pgx.Tx, issueIDs map[string]int64, transitions map[int64]issueTransition) error {
	if len(issueIDs) == 0 {
		return nil
	}
	touched := make([]int64, 0, len(issueIDs))
	for _, id := range issueIDs {
		touched = append(touched, id)
	}
	rows, err := tx.Query(ctx, `
		UPDATE issues SET status = 'unresolved', escalated_at = now(),
		       ignored_until = NULL, ignore_until_times_seen = NULL, ignore_until_users_seen = NULL, ignore_threshold = NULL
		WHERE id = ANY($1::bigint[]) AND status = 'ignored'
		  AND (ignored_until <= now() OR times_seen >= ignore_until_times_seen OR users_seen >= ignore_until_users_seen)
		RETURNING id, level
	`, touched)
	if err != nil {
		return fmt.Errorf("escalate ignored issues: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			id    int64
			level string
		)
		if err := rows.Scan(&id, &level); err != nil {
			return fmt.Errorf("scan escalated issue: %w", err)
		}
		transitions[id] = issueTransition{trigger: notify.TriggerEscalation, level: level}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate escalated issues: %w", err)
	}
	return nil
}

// issueChanges attaches to each transition the batch's events that landed on
// that issue, for the channels' environment and tag filters and the
// notification's link.
func issueChanges(batch storage.Batch, issueIDs map[string]int64, transitions map[int64]issueTransition) []notify.IssueChange {
	if len(transitions) == 0 {
		return nil
	}
	events := make(map[int64][]notify.ChangeEvent, len(transitions))
	for _, event := range batch.Events {
		issueID := issueIDs[event.Fingerprint]
		if transition, ok := transitions[issueID]; !ok || !transition.causedBy(event) {
			continue
		}
		events[issueID] = append(events[issueID], notify.ChangeEvent{
			Environment: event.Environment,
			EventID:     event.EventID.String(),
			Tags:        notify.EventTags(event.Tags, event.Environment, valueOrEmpty(event.Release)),
		})
	}
	changes := make([]notify.IssueChange, 0, len(transitions))
	for issueID, transition := range transitions {
		changes = append(changes, notify.IssueChange{IssueID: issueID, Trigger: transition.trigger, Level: transition.level, Events: events[issueID]})
	}
	return changes
}

// markRegressions stamps each issue the batch reopened from resolved with the
// time and release of the batch's first event that landed on it, so the issue
// page can say when and in which release it came back.
func markRegressions(ctx context.Context, tx pgx.Tx, batch storage.Batch, issueIDs map[string]int64, transitions map[int64]issueTransition) error {
	marks := regressionMarks(batch, issueIDs, transitions)
	if len(marks) == 0 {
		return nil
	}
	ids := make([]int64, 0, len(marks))
	at := make([]time.Time, 0, len(marks))
	releases := make([]string, 0, len(marks))
	for id, mark := range marks {
		ids = append(ids, id)
		at = append(at, mark.At)
		releases = append(releases, mark.Release)
	}
	_, err := tx.Exec(ctx, `
		UPDATE issues SET regressed_at = mark.at, regressed_in_release = NULLIF(mark.release, '')
		FROM unnest($1::bigint[], $2::timestamptz[], $3::text[]) AS mark(id, at, release)
		WHERE issues.id = mark.id
	`, ids, at, releases)
	if err != nil {
		return fmt.Errorf("mark regressed issues: %w", err)
	}
	return nil
}

// regressionMarks picks, for every regression transition, the batch's first
// event that reopened that issue. The time is when the server received that event, not
// the SDK's own timestamp: a device flushing an offline queue or running a
// skewed clock would otherwise date the reopening days off, or in the future.
// A regression with no event in the batch is skipped rather than stamped with
// a made-up time.
func regressionMarks(batch storage.Batch, issueIDs map[string]int64, transitions map[int64]issueTransition) map[int64]issue.Regression {
	marks := make(map[int64]issue.Regression)
	for _, event := range batch.Events {
		id := issueIDs[event.Fingerprint]
		if transitions[id].trigger != notify.TriggerRegression || !transitions[id].causedBy(event) {
			continue
		}
		if _, marked := marks[id]; marked {
			continue
		}
		release := ""
		if event.Release != nil {
			release = *event.Release
		}
		marks[id] = issue.Regression{At: event.ReceivedAt, Release: release}
	}
	return marks
}

// upsertIssues resolves each batch fingerprint to an issue id, folding in
// its counters, and reports which issues it created or reopened. Reopening is
// read from RETURNING OLD (PostgreSQL 18), which sees the row as it was
// before this statement, so no separate read can race a concurrent resolve. Ordinary fingerprints go through the normal
// INSERT ... ON CONFLICT below; fingerprints that belong to a tombstoned
// issue (a merge source) are redirected to the merge target instead — see
// resolveMergeTombstones. This is what keeps a merge-aliased signal from
// permanently reopening and re-counting into a tombstone the moment the
// grouping-rule cache lookup that would otherwise catch it is
// stale or never gets a chance to run (see grouping.EvaluateRules's doc
// comment on why a text-rule-derived fingerprint needs this structural
// backstop too). A fingerprint that names native frames by symbol may be
// routed to the issue its legacy fingerprint created instead — see
// resolveFingerprintAliases.
func upsertIssues(ctx context.Context, tx pgx.Tx, batch storage.Batch) (map[string]int64, map[int64]issueTransition, error) {
	issueIDs := make(map[string]int64, len(batch.Issues))
	transitions := make(map[int64]issueTransition)
	if len(batch.Issues) == 0 {
		return issueIDs, transitions, nil
	}

	fingerprints := make([]string, len(batch.Issues))
	for index, issue := range batch.Issues {
		fingerprints[index] = issue.Fingerprint
	}
	tombstoneTargets, err := resolveMergeTombstones(ctx, tx, batch.ProjectID, fingerprints)
	if err != nil {
		return nil, nil, err
	}

	untombstoned := make([]storage.IssueDelta, 0, len(batch.Issues))
	for _, issue := range batch.Issues {
		if _, ok := tombstoneTargets[issue.Fingerprint]; !ok {
			untombstoned = append(untombstoned, issue)
		}
	}
	aliasTargets, err := resolveFingerprintAliases(ctx, tx, batch.ProjectID, untombstoned)
	if err != nil {
		return nil, nil, err
	}

	fresh := make([]storage.IssueDelta, 0, len(batch.Issues))
	redirected := make(map[int64]storage.IssueDelta, len(tombstoneTargets)+len(aliasTargets))
	for _, issue := range batch.Issues {
		targetID, ok := tombstoneTargets[issue.Fingerprint]
		if !ok {
			targetID, ok = aliasTargets[issue.Fingerprint]
		}
		if !ok {
			fresh = append(fresh, issue)
			continue
		}
		issueIDs[issue.Fingerprint] = targetID
		if existing, ok := redirected[targetID]; ok {
			redirected[targetID] = storage.MergeIssueDelta(existing, issue)
		} else {
			redirected[targetID] = issue
		}
	}

	if len(redirected) > 0 {
		newest := newestVersions(batch.Events, func(fingerprint string) int64 { return issueIDs[fingerprint] })
		if err := applyRedirectCounters(ctx, tx, redirected, newest, transitions); err != nil {
			return nil, nil, err
		}
	}
	if len(fresh) == 0 {
		return issueIDs, transitions, nil
	}

	count := len(fresh)
	insertFingerprints := make([]string, count)
	titles := make([]string, count)
	culprits := make([]string, count)
	levels := make([]string, count)
	firstSeen := make([]time.Time, count)
	lastSeen := make([]time.Time, count)
	timesSeen := make([]int64, count)
	frameFilenames := make([]string, count)
	newestVersion := make([]*string, count)
	newest := newestVersions(batch.Events, func(fingerprint string) string { return fingerprint })
	for index, issue := range fresh {
		insertFingerprints[index] = issue.Fingerprint
		titles[index] = issue.Title
		culprits[index] = issue.Culprit
		levels[index] = issue.Level
		firstSeen[index] = issue.FirstSeen
		lastSeen[index] = issue.LastSeen
		timesSeen[index] = issue.Count
		frameFilenames[index] = issue.FrameFilenames
		newestVersion[index] = versionLiteral(newest[issue.Fingerprint])
	}

	rows, err := tx.Query(ctx, `
		INSERT INTO issues (project_id, fingerprint, title, culprit, level, first_seen, last_seen, times_seen, frame_filenames, last_received_at)
		SELECT $1, fingerprint, title, culprit, level, first_seen, last_seen, times_seen, frame_filenames, clock_timestamp()
		FROM unnest($2::char(64)[], $3::text[], $4::text[], $5::text[], $6::timestamptz[], $7::timestamptz[], $8::bigint[], $9::text[])
			AS u(fingerprint, title, culprit, level, first_seen, last_seen, times_seen, frame_filenames)
		ON CONFLICT (project_id, fingerprint) DO UPDATE
			SET last_seen  = GREATEST(issues.last_seen, EXCLUDED.last_seen),
			    times_seen = issues.times_seen + EXCLUDED.times_seen,
			    last_received_at = EXCLUDED.last_received_at,
			    status     = CASE WHEN issues.status = 'resolved' AND (issues.resolved_in_version >
			                      ($10::text[])[array_position($2::char(64)[], EXCLUDED.fingerprint)]::bigint[]) IS NOT TRUE
			                      THEN 'unresolved' ELSE issues.status END,
			    frame_filenames = CASE WHEN issues.frame_filenames = '' THEN EXCLUDED.frame_filenames ELSE issues.frame_filenames END
		RETURNING new.id, new.fingerprint, new.level, old.id IS NULL,
		          COALESCE(old.status = 'resolved' AND new.status = 'unresolved', false), old.resolved_in_version
	`, batch.ProjectID, insertFingerprints, titles, culprits, levels, firstSeen, lastSeen, timesSeen, frameFilenames, newestVersion)
	if err != nil {
		return nil, nil, fmt.Errorf("upsert issues: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var (
			id          int64
			fingerprint string
			level       string
			inserted    bool
			reopened    bool
			resolvedIn  issue.Version
		)
		if err := rows.Scan(&id, &fingerprint, &level, &inserted, &reopened, &resolvedIn); err != nil {
			return nil, nil, fmt.Errorf("scan upserted issue: %w", err)
		}
		issueIDs[fingerprint] = id
		switch {
		case inserted:
			transitions[id] = issueTransition{trigger: notify.TriggerNew, level: level}
		case reopened:
			transitions[id] = issueTransition{trigger: notify.TriggerRegression, level: level, resolvedIn: resolvedIn}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("iterate upserted issues: %w", err)
	}
	return issueIDs, transitions, nil
}

// resolveMergeTombstones looks up, in one query, which of fingerprints
// currently belong to a tombstoned issue (merged_into_id set — i.e. a prior
// merge source) and returns fingerprint -> live target id for just those. A
// fingerprint absent from the result is either unseen or belongs to a live
// issue and goes through the normal upsert path. Merge's cascade repoint
// (issueRepository.MergeIssue) always flattens merged_into_id to point
// directly at the live head, so this single lookup never needs to chase a
// multi-hop chain.
func resolveMergeTombstones(ctx context.Context, tx pgx.Tx, projectID int64, fingerprints []string) (map[string]int64, error) {
	rows, err := tx.Query(ctx, `
		SELECT fingerprint, merged_into_id FROM issues
		WHERE project_id = $1 AND fingerprint = ANY($2) AND merged_into_id IS NOT NULL
	`, projectID, fingerprints)
	if err != nil {
		return nil, fmt.Errorf("resolve merge tombstones: %w", err)
	}
	defer rows.Close()

	targets := make(map[string]int64)
	for rows.Next() {
		var (
			fingerprint string
			targetID    int64
		)
		if err := rows.Scan(&fingerprint, &targetID); err != nil {
			return nil, fmt.Errorf("scan merge tombstone: %w", err)
		}
		targets[fingerprint] = targetID
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate merge tombstones: %w", err)
	}
	return targets, nil
}

// applyRedirectCounters folds each redirected delta's counters directly into
// its live target issue by id — never through the (project_id, fingerprint)
// ON CONFLICT path, which would touch the tombstone row itself, or create an
// issue for a fingerprint aliased to another. One batched UPDATE regardless of how many
// fingerprints redirected to how many targets, so this stays cheap on the
// per-flush hot path.
//
// A target that was resolved is reopened here too, unless every event is older
// than the version it was resolved in, and recorded in transitions as a
// regression.
func applyRedirectCounters(ctx context.Context, tx pgx.Tx, redirected map[int64]storage.IssueDelta, newest map[int64]issue.Version, transitions map[int64]issueTransition) error {
	ids := make([]int64, 0, len(redirected))
	timesSeen := make([]int64, 0, len(redirected))
	firstSeen := make([]time.Time, 0, len(redirected))
	lastSeen := make([]time.Time, 0, len(redirected))
	newestVersion := make([]*string, 0, len(redirected))
	for targetID, delta := range redirected {
		newestVersion = append(newestVersion, versionLiteral(newest[targetID]))
		ids = append(ids, targetID)
		timesSeen = append(timesSeen, delta.Count)
		firstSeen = append(firstSeen, delta.FirstSeen)
		lastSeen = append(lastSeen, delta.LastSeen)
	}
	rows, err := tx.Query(ctx, `
		UPDATE issues SET
			last_seen  = GREATEST(issues.last_seen, u.last_seen),
			first_seen = LEAST(issues.first_seen, u.first_seen),
			times_seen = issues.times_seen + u.times_seen,
			last_received_at = clock_timestamp(),
			status     = CASE WHEN issues.status = 'resolved' AND (issues.resolved_in_version > u.newest_version::bigint[]) IS NOT TRUE
			                  THEN 'unresolved' ELSE issues.status END
		FROM unnest($1::bigint[], $2::bigint[], $3::timestamptz[], $4::timestamptz[], $5::text[]) AS u(id, times_seen, first_seen, last_seen, newest_version)
		WHERE issues.id = u.id
		RETURNING new.id, new.level, old.status = 'resolved' AND new.status = 'unresolved', old.resolved_in_version
	`, ids, timesSeen, firstSeen, lastSeen, newestVersion)
	if err != nil {
		return fmt.Errorf("apply redirect counters: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			id       int64
			level    string
			reopened bool
			resolved issue.Version
		)
		if err := rows.Scan(&id, &level, &reopened, &resolved); err != nil {
			return fmt.Errorf("scan redirect target: %w", err)
		}
		if reopened {
			transitions[id] = issueTransition{trigger: notify.TriggerRegression, level: level, resolvedIn: resolved}
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate redirect targets: %w", err)
	}
	return nil
}

func copyEvents(ctx context.Context, tx pgx.Tx, batch storage.Batch, issueIDs map[string]int64) error {
	if len(batch.Events) == 0 {
		return nil
	}
	columns := []string{
		"project_id", "issue_id", "event_id", "received_at", "timestamp",
		"level", "environment", "release", "request_id", "message", "payload",
	}
	rows := make([][]any, len(batch.Events))
	for index, event := range batch.Events {
		issueID, ok := issueIDs[event.Fingerprint]
		if !ok {
			return fmt.Errorf("event %s references unknown fingerprint %s", event.EventID, event.Fingerprint)
		}
		rows[index] = []any{
			event.ProjectID,
			issueID,
			pgtype.UUID{Bytes: [16]byte(event.EventID), Valid: true},
			event.ReceivedAt,
			event.Timestamp,
			event.Level,
			event.Environment,
			event.Release,
			event.RequestID,
			event.Message,
			event.Payload,
		}
	}
	if _, err := tx.CopyFrom(ctx, pgx.Identifier{"events"}, columns, pgx.CopyFromRows(rows)); err != nil {
		return fmt.Errorf("copy events: %w", err)
	}
	return nil
}

func copySpans(ctx context.Context, tx pgx.Tx, batch storage.Batch) error {
	if len(batch.Spans) == 0 {
		return nil
	}
	columns := []string{
		"project_id", "request_id", "span_id", "parent_span_id",
		"name", "start_time", "duration_ms", "status", "attributes",
	}
	rows := make([][]any, len(batch.Spans))
	for index, span := range batch.Spans {
		attributes := span.Attributes
		if len(attributes) == 0 {
			attributes = json.RawMessage("{}")
		}
		rows[index] = []any{
			span.ProjectID,
			span.RequestID,
			span.SpanID,
			span.ParentSpanID,
			span.Name,
			span.StartTime,
			span.DurationMS,
			span.Status,
			attributes,
		}
	}
	if _, err := tx.CopyFrom(ctx, pgx.Identifier{"spans"}, columns, pgx.CopyFromRows(rows)); err != nil {
		return fmt.Errorf("copy spans: %w", err)
	}
	return nil
}

func upsertTagValues(ctx context.Context, tx pgx.Tx, batch storage.Batch, issueIDs map[string]int64) error {
	var (
		issueColumn []int64
		keys        []string
		values      []string
		counts      []int64
		firstSeen   []time.Time
		lastSeen    []time.Time
	)
	for _, issue := range batch.Issues {
		issueID, ok := issueIDs[issue.Fingerprint]
		if !ok {
			return fmt.Errorf("tag facet references unknown fingerprint %s", issue.Fingerprint)
		}
		for _, tag := range issue.Tags {
			issueColumn = append(issueColumn, issueID)
			keys = append(keys, tag.Key)
			values = append(values, tag.Value)
			counts = append(counts, tag.Count)
			firstSeen = append(firstSeen, tag.FirstSeen)
			lastSeen = append(lastSeen, tag.LastSeen)
		}
	}
	if len(issueColumn) == 0 {
		return nil
	}

	// resolved routes each incoming value to itself when it already exists or
	// the key is still under the cap, and to otherTagValue once the cap is hit.
	// Every subquery reads the pre-statement snapshot, so a single flush can
	// overshoot the cap slightly; the guard only bounds unbounded growth.
	_, err := tx.Exec(ctx, `
		WITH incoming AS (
			SELECT issue_id, key, value, times_seen, first_seen, last_seen
			FROM unnest($1::bigint[], $2::text[], $3::text[], $4::bigint[], $5::timestamptz[], $6::timestamptz[])
				AS u(issue_id, key, value, times_seen, first_seen, last_seen)
		),
		resolved AS (
			SELECT issue_id, key,
				CASE
					WHEN EXISTS (
						SELECT 1 FROM issue_tag_values existing
						WHERE existing.issue_id = incoming.issue_id
						  AND existing.key = incoming.key
						  AND existing.value = incoming.value
					) THEN value
					WHEN (
						SELECT count(*) FROM issue_tag_values existing
						WHERE existing.issue_id = incoming.issue_id
						  AND existing.key = incoming.key
					) >= $7 THEN $8
					ELSE value
				END AS value,
				times_seen, first_seen, last_seen
			FROM incoming
		)
		INSERT INTO issue_tag_values (project_id, issue_id, key, value, times_seen, first_seen, last_seen)
		SELECT $9, issue_id, key, value, sum(times_seen), min(first_seen), max(last_seen)
		FROM resolved
		GROUP BY issue_id, key, value
		ON CONFLICT (issue_id, key, value) DO UPDATE
			SET times_seen = issue_tag_values.times_seen + EXCLUDED.times_seen,
			    first_seen = LEAST(issue_tag_values.first_seen, EXCLUDED.first_seen),
			    last_seen  = GREATEST(issue_tag_values.last_seen, EXCLUDED.last_seen)
	`, issueColumn, keys, values, counts, firstSeen, lastSeen, maxTagValuesPerKey, otherTagValue, batch.ProjectID)
	if err != nil {
		return fmt.Errorf("upsert tag values: %w", err)
	}
	return nil
}

// upsertUserIdentities writes each issue's distinct-user contributions into
// issue_users and refreshes issues.users_seen for every issue touched by this
// flush, all inside the caller's transaction — so a crash between the row
// write and the counter refresh is impossible and users_seen can never
// disagree with a fresh count(*) over the rows that produced it.
//
// This mirrors upsertTagValues's shape with one deliberate difference: past
// ingest.MaxUsersPerIssue there is no "<other>" bucket, because there is no
// such person. A (issue_id, user_key, user_value) already on file is always
// incremented; a value not yet on file is admitted only while the cap
// subquery — reading the pre-statement snapshot, like the tag-facet guard —
// finds the issue still under the cap. A value that misses admission is
// simply not inserted, so users_seen saturates into a floor rather than
// staying exact — an honest degradation rather than unbounded growth.
func upsertUserIdentities(ctx context.Context, tx pgx.Tx, batch storage.Batch, issueIDs map[string]int64) error {
	var (
		issueColumn []int64
		keys        []string
		values      []string
		counts      []int64
		firstSeen   []time.Time
		lastSeen    []time.Time
	)
	affectedIssues := make(map[int64]struct{})
	for _, issue := range batch.Issues {
		if len(issue.Users) == 0 {
			continue
		}
		issueID, ok := issueIDs[issue.Fingerprint]
		if !ok {
			return fmt.Errorf("user identity references unknown fingerprint %s", issue.Fingerprint)
		}
		for _, user := range issue.Users {
			issueColumn = append(issueColumn, issueID)
			keys = append(keys, user.Key)
			values = append(values, user.Value)
			counts = append(counts, user.Count)
			firstSeen = append(firstSeen, user.FirstSeen)
			lastSeen = append(lastSeen, user.LastSeen)
		}
		affectedIssues[issueID] = struct{}{}
	}
	if len(issueColumn) == 0 {
		return nil
	}

	_, err := tx.Exec(ctx, `
		WITH incoming AS (
			SELECT issue_id, key, value, times_seen, first_seen, last_seen
			FROM unnest($1::bigint[], $2::text[], $3::text[], $4::bigint[], $5::timestamptz[], $6::timestamptz[])
				AS u(issue_id, key, value, times_seen, first_seen, last_seen)
		),
		admitted AS (
			SELECT incoming.*
			FROM incoming
			WHERE EXISTS (
				SELECT 1 FROM issue_users existing
				WHERE existing.issue_id = incoming.issue_id
				  AND existing.user_key = incoming.key
				  AND existing.user_value = incoming.value
			)
			OR (
				SELECT count(*) FROM issue_users existing
				WHERE existing.issue_id = incoming.issue_id
			) < $7
		),
		grouped AS (
			SELECT issue_id, key, value,
				sum(times_seen) AS times_seen,
				min(first_seen) AS first_seen,
				max(last_seen)  AS last_seen
			FROM admitted
			GROUP BY issue_id, key, value
		)
		INSERT INTO issue_users (issue_id, user_key, user_value, times_seen, first_seen, last_seen)
		SELECT issue_id, key, value, times_seen, first_seen, last_seen
		FROM grouped
		ON CONFLICT (issue_id, user_key, user_value) DO UPDATE
			SET times_seen = issue_users.times_seen + EXCLUDED.times_seen,
			    first_seen = LEAST(issue_users.first_seen, EXCLUDED.first_seen),
			    last_seen  = GREATEST(issue_users.last_seen, EXCLUDED.last_seen)
	`, issueColumn, keys, values, counts, firstSeen, lastSeen, ingest.MaxUsersPerIssue)
	if err != nil {
		return fmt.Errorf("upsert user identities: %w", err)
	}

	affectedIDs := make([]int64, 0, len(affectedIssues))
	for issueID := range affectedIssues {
		affectedIDs = append(affectedIDs, issueID)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE issues SET users_seen = counted.n
		FROM (
			SELECT issue_id, count(*) AS n FROM issue_users
			WHERE issue_id = ANY($1::bigint[])
			GROUP BY issue_id
		) AS counted
		WHERE issues.id = counted.issue_id
	`, affectedIDs); err != nil {
		return fmt.Errorf("refresh users_seen: %w", err)
	}
	return nil
}
