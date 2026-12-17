package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ramilS/faultline/internal/ingest"
	"github.com/ramilS/faultline/internal/notify"
	"github.com/ramilS/faultline/internal/project"
	"github.com/ramilS/faultline/internal/storage"
)

const notificationChannelColumns = `
	id, COALESCE(project_id, 0), name, kind, target, secret <> '', proxy_url, body_template,
	ARRAY(SELECT header->>'name' FROM jsonb_array_elements(headers) WITH ORDINALITY AS listed(header, position) ORDER BY position),
	settings, enabled, notify_new, notify_regression, notify_resolved, notify_ignored, notify_unresolved, notify_release, notify_spike,
	CASE WHEN threshold_count IS NOT NULL THEN jsonb_build_object('Count', threshold_count, 'WindowMinutes', threshold_window_minutes) END,
	environments, min_level, telegram_buttons, mute_rules, tag_filters, all_projects,
	ARRAY(SELECT p.slug FROM notification_channel_projects cp JOIN projects p ON p.id = cp.project_id WHERE cp.channel_id = notification_channels.id ORDER BY p.slug),
	last_success_at, COALESCE(last_error, ''), last_error_at, created_at`

// instanceChannelsLockClassID serializes creating instance channels, which
// have no project row to lock; see groupingRuleLockClassID.
const instanceChannelsLockClassID int32 = 0x6e43_4800

// channelInScope matches the channels of project $1, or the instance
// channels when $1 is notify.InstanceScope.
const channelInScope = `(project_id = $1 OR ($1 = 0 AND project_id IS NULL))`

type notificationChannelRepository struct {
	pool *pgxpool.Pool
}

var _ notify.ChannelRepository = (*notificationChannelRepository)(nil)

func NewNotificationChannelRepository(pool *pgxpool.Pool) notify.ChannelRepository {
	return &notificationChannelRepository{pool: pool}
}

func (repository *notificationChannelRepository) List(ctx context.Context, projectID int64) ([]notify.Channel, error) {
	rows, err := repository.pool.Query(ctx, `SELECT `+notificationChannelColumns+` FROM notification_channels WHERE `+channelInScope+` ORDER BY id`, projectID)
	if err != nil {
		return nil, fmt.Errorf("list notification channels: %w", err)
	}
	defer rows.Close()
	channels := make([]notify.Channel, 0)
	for rows.Next() {
		channel, err := scanNotificationChannel(rows)
		if err != nil {
			return nil, err
		}
		channels = append(channels, channel)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate notification channels: %w", err)
	}
	return channels, nil
}

func (repository *notificationChannelRepository) Get(ctx context.Context, projectID, channelID int64) (notify.Channel, notify.Destination, error) {
	return channelWithDestination(ctx, repository.pool, projectID, channelID)
}

func channelWithDestination(ctx context.Context, queries rowQuerier, projectID, channelID int64) (notify.Channel, notify.Destination, error) {
	var (
		channel notify.Channel
		secret  string
	)
	var headers []notify.Header
	row := queries.QueryRow(ctx, `SELECT `+notificationChannelColumns+`, secret, headers FROM notification_channels WHERE `+channelInScope+` AND id = $2`, projectID, channelID)
	err := row.Scan(append(notificationChannelTargets(&channel), &secret, &headers)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return notify.Channel{}, notify.Destination{}, notify.ErrChannelNotFound
	}
	if err != nil {
		return notify.Channel{}, notify.Destination{}, fmt.Errorf("get notification channel: %w", err)
	}
	destination := notify.Destination{
		Kind: channel.Kind, Target: channel.Target, Secret: secret, Proxy: channel.Proxy,
		BodyTemplate: channel.BodyTemplate, Headers: headers, Settings: channel.Settings, TelegramButtons: channel.TelegramButtons,
	}
	return redactChannel(channel), destination, nil
}

// Create locks the project row before counting so two concurrent creates
// cannot both see room for one more channel. NO KEY UPDATE leaves the row's
// key share free, so ingest inserting issues for the project is not blocked.
// Instance channels have no row to lock and take an advisory lock instead.
func (repository *notificationChannelRepository) Create(ctx context.Context, projectID int64, input notify.ChannelInput) (notify.Channel, error) {
	tx, err := repository.pool.Begin(ctx)
	if err != nil {
		return notify.Channel{}, fmt.Errorf("begin create notification channel: %w", err)
	}
	defer tx.Rollback(ctx)

	count, err := lockChannelCount(ctx, tx, projectID)
	if err != nil {
		return notify.Channel{}, err
	}
	if count >= notify.MaxChannelsPerProject {
		return notify.Channel{}, notify.ErrTooManyChannels
	}

	headers, err := encodeHeaders(input.Headers)
	if err != nil {
		return notify.Channel{}, err
	}
	if headers == nil {
		empty := "[]"
		headers = &empty
	}
	var channelID int64
	err = tx.QueryRow(ctx, `
		INSERT INTO notification_channels (project_id, name, kind, target, secret, proxy_url, body_template, headers, settings,
			enabled, notify_new, notify_regression, environments, min_level, threshold_count, threshold_window_minutes, telegram_buttons, mute_rules, tag_filters,
			notify_resolved, notify_ignored, notify_unresolved, notify_release, all_projects, notify_spike)
		VALUES (NULLIF($1::bigint, 0), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23, $24, $25)
		RETURNING id`,
		projectID, input.Name, string(input.Kind), input.Target, valueOrEmpty(input.Secret), valueOrEmpty(input.Proxy),
		input.BodyTemplate, *headers, input.Settings,
		input.Enabled, input.NotifyNew, input.NotifyRegression, input.Environments, input.MinLevel,
		thresholdCount(input.Threshold), thresholdWindow(input.Threshold), input.TelegramButtons, muteRulesOrEmpty(input.MuteRules), tagFiltersOrEmpty(input.TagFilters),
		input.NotifyResolved, input.NotifyIgnored, input.NotifyUnresolved, input.NotifyRelease, input.AllProjects, input.NotifySpike,
	).Scan(&channelID)
	if err != nil {
		return notify.Channel{}, fmt.Errorf("insert notification channel: %w", err)
	}
	if err := linkChannelProjects(ctx, tx, channelID, input.Projects); err != nil {
		return notify.Channel{}, err
	}
	channel, err := channelByID(ctx, tx, channelID)
	if err != nil {
		return notify.Channel{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return notify.Channel{}, fmt.Errorf("commit notification channel: %w", err)
	}
	return channel, nil
}

func lockChannelCount(ctx context.Context, tx pgx.Tx, projectID int64) (int, error) {
	var count int
	if projectID == notify.InstanceScope {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1, 0)`, instanceChannelsLockClassID); err != nil {
			return 0, fmt.Errorf("lock instance notification channels: %w", err)
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM notification_channels WHERE project_id IS NULL`).Scan(&count); err != nil {
			return 0, fmt.Errorf("count instance notification channels: %w", err)
		}
		return count, nil
	}
	err := tx.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM notification_channels WHERE project_id = p.id)
		FROM projects p WHERE p.id = $1 FOR NO KEY UPDATE
	`, projectID).Scan(&count)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, project.ErrNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("lock project for notification channel: %w", err)
	}
	return count, nil
}

func linkChannelProjects(ctx context.Context, tx pgx.Tx, channelID int64, slugs []string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM notification_channel_projects WHERE channel_id = $1`, channelID); err != nil {
		return fmt.Errorf("unlink notification channel projects: %w", err)
	}
	if len(slugs) == 0 {
		return nil
	}
	tag, err := tx.Exec(ctx, `
		INSERT INTO notification_channel_projects (channel_id, project_id)
		SELECT $1, id FROM projects WHERE slug = ANY($2::text[])
	`, channelID, slugs)
	if err != nil {
		return fmt.Errorf("link notification channel projects: %w", err)
	}
	if tag.RowsAffected() != int64(len(slugs)) {
		return notify.ErrUnknownProject
	}
	return nil
}

func channelByID(ctx context.Context, tx pgx.Tx, channelID int64) (notify.Channel, error) {
	var channel notify.Channel
	err := tx.QueryRow(ctx, `SELECT `+notificationChannelColumns+` FROM notification_channels WHERE id = $1`, channelID).
		Scan(notificationChannelTargets(&channel)...)
	if err != nil {
		return notify.Channel{}, fmt.Errorf("read notification channel: %w", err)
	}
	return redactChannel(channel), nil
}

func (repository *notificationChannelRepository) Update(ctx context.Context, projectID, channelID int64, input notify.ChannelInput) (notify.Channel, error) {
	var updated notify.Channel
	err := pgx.BeginFunc(ctx, repository.pool, func(tx pgx.Tx) error {
		var err error
		updated, err = updateChannel(ctx, tx, projectID, channelID, input)
		return err
	})
	if err != nil {
		return notify.Channel{}, err
	}
	return updated, nil
}

// Edit locks the channel in a statement of its own: a statement that waits for
// the lock would read the channel's project list as it was before the wait.
func (repository *notificationChannelRepository) Edit(ctx context.Context, projectID, channelID int64, edit func(notify.Channel, notify.Destination) (*notify.ChannelInput, error)) (before, after notify.Channel, err error) {
	err = pgx.BeginFunc(ctx, repository.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM notification_channels WHERE `+channelInScope+` AND id = $2 FOR NO KEY UPDATE`, projectID, channelID); err != nil {
			return fmt.Errorf("lock notification channel: %w", err)
		}
		var destination notify.Destination
		var err error
		before, destination, err = channelWithDestination(ctx, tx, projectID, channelID)
		if err != nil {
			return err
		}
		input, err := edit(before, destination)
		if err != nil {
			return err
		}
		if input == nil {
			after = before
			return nil
		}
		after, err = updateChannel(ctx, tx, projectID, channelID, *input)
		return err
	})
	if err != nil {
		return notify.Channel{}, notify.Channel{}, err
	}
	return before, after, nil
}

// updateChannel also clears the channel's last error: it described the
// previous configuration, and leaving it up would read as a verdict on the new
// one.
func updateChannel(ctx context.Context, tx pgx.Tx, projectID, channelID int64, input notify.ChannelInput) (notify.Channel, error) {
	headers, err := encodeHeaders(input.Headers)
	if err != nil {
		return notify.Channel{}, err
	}
	tag, err := tx.Exec(ctx, `
		UPDATE notification_channels SET
			name = $3, target = $4, secret = COALESCE($5, secret), proxy_url = COALESCE($6, proxy_url), enabled = $7,
			notify_new = $8, notify_regression = $9, environments = $10, min_level = $11,
			body_template = $12, headers = COALESCE($13::jsonb, headers), settings = $14,
			threshold_count = $15, threshold_window_minutes = $16, telegram_buttons = $17, mute_rules = $18, tag_filters = $19,
			notify_resolved = $20, notify_ignored = $21, notify_unresolved = $22, notify_release = $23, all_projects = $24, notify_spike = $25,
			last_error = NULL, last_error_at = NULL
		WHERE `+channelInScope+` AND id = $2`,
		projectID, channelID, input.Name, input.Target, input.Secret, input.Proxy,
		input.Enabled, input.NotifyNew, input.NotifyRegression, input.Environments, input.MinLevel,
		input.BodyTemplate, headers, input.Settings,
		thresholdCount(input.Threshold), thresholdWindow(input.Threshold), input.TelegramButtons, muteRulesOrEmpty(input.MuteRules), tagFiltersOrEmpty(input.TagFilters),
		input.NotifyResolved, input.NotifyIgnored, input.NotifyUnresolved, input.NotifyRelease, input.AllProjects, input.NotifySpike,
	)
	if err != nil {
		return notify.Channel{}, fmt.Errorf("update notification channel: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return notify.Channel{}, notify.ErrChannelNotFound
	}
	if err := linkChannelProjects(ctx, tx, channelID, input.Projects); err != nil {
		return notify.Channel{}, err
	}
	return channelByID(ctx, tx, channelID)
}

func (repository *notificationChannelRepository) Delete(ctx context.Context, projectID, channelID int64) error {
	tag, err := repository.pool.Exec(ctx, `DELETE FROM notification_channels WHERE `+channelInScope+` AND id = $2`, projectID, channelID)
	if err != nil {
		return fmt.Errorf("delete notification channel: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return notify.ErrChannelNotFound
	}
	return nil
}

func notificationChannelTargets(channel *notify.Channel) []any {
	return []any{
		&channel.ID, &channel.ProjectID, &channel.Name, &channel.Kind, &channel.Target, &channel.HasSecret, &channel.Proxy,
		&channel.BodyTemplate, &channel.HeaderNames, &channel.Settings, &channel.Enabled, &channel.NotifyNew, &channel.NotifyRegression,
		&channel.NotifyResolved, &channel.NotifyIgnored, &channel.NotifyUnresolved, &channel.NotifyRelease, &channel.NotifySpike, &channel.Threshold, &channel.Environments, &channel.MinLevel,
		&channel.TelegramButtons, &channel.MuteRules, &channel.TagFilters, &channel.AllProjects, &channel.Projects, &channel.LastSuccessAt, &channel.LastError, &channel.LastErrorAt, &channel.CreatedAt,
	}
}

func scanNotificationChannel(rows pgx.Rows) (notify.Channel, error) {
	var channel notify.Channel
	if err := rows.Scan(notificationChannelTargets(&channel)...); err != nil {
		return notify.Channel{}, fmt.Errorf("scan notification channel: %w", err)
	}
	return redactChannel(channel), nil
}

// redactChannel masks the proxy password that notificationChannelTargets
// scanned into Channel.Proxy.
func redactChannel(channel notify.Channel) notify.Channel {
	channel.Proxy = notify.RedactedProxy(channel.Proxy)
	return channel
}

// encodeHeaders returns the headers as JSON for the headers column, or nil
// to keep the stored ones. The Service has set every value by now.
func encodeHeaders(headers []notify.HeaderInput) (*string, error) {
	if headers == nil {
		return nil, nil
	}
	stored := make([]notify.Header, 0, len(headers))
	for _, header := range headers {
		stored = append(stored, notify.Header{Name: header.Name, Value: valueOrEmpty(header.Value)})
	}
	encoded, err := json.Marshal(stored)
	if err != nil {
		return nil, fmt.Errorf("encode notification channel headers: %w", err)
	}
	text := string(encoded)
	return &text, nil
}

func muteRulesOrEmpty(rules []notify.MuteRule) []notify.MuteRule {
	if rules == nil {
		return []notify.MuteRule{}
	}
	return rules
}

// RecordAttempt logs the attempt and, in the same statement, drops the
// channel's attempts older than the newest notify.AttemptsKeptPerChannel:
// the DELETE sees the table as it was before the INSERT, so it keeps one
// fewer than the limit.
func (repository *notificationChannelRepository) RecordAttempt(ctx context.Context, attempt notify.Attempt) error {
	_, err := repository.pool.Exec(ctx, `
		WITH logged AS (
			INSERT INTO notification_delivery_attempts
				(channel_id, issue_id, trigger, attempt, attempted_at, status_code, response_body, error, outcome)
			VALUES ($1, NULLIF($2, 0), $3, $4, $5, NULLIF($6, 0), $7, $8, $9)
		)
		DELETE FROM notification_delivery_attempts
		WHERE channel_id = $1 AND id <= (
			SELECT id FROM notification_delivery_attempts WHERE channel_id = $1
			ORDER BY id DESC OFFSET $10 LIMIT 1
		)
	`, attempt.ChannelID, attempt.IssueID, string(attempt.Trigger), attempt.Number, attempt.At, attempt.StatusCode,
		attempt.ResponseBody, attempt.Error, string(attempt.Outcome), notify.AttemptsKeptPerChannel-1)
	if err != nil {
		return fmt.Errorf("log notification delivery attempt: %w", err)
	}
	return nil
}

func (repository *notificationChannelRepository) Attempts(ctx context.Context, projectID, channelID int64) ([]notify.Attempt, error) {
	var exists bool
	err := repository.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM notification_channels WHERE `+channelInScope+` AND id = $2)`, projectID, channelID).Scan(&exists)
	if err != nil {
		return nil, fmt.Errorf("find notification channel: %w", err)
	}
	if !exists {
		return nil, notify.ErrChannelNotFound
	}
	rows, err := repository.pool.Query(ctx, `
		SELECT a.id, a.channel_id, COALESCE(a.issue_id, 0), a.trigger, a.attempt, a.attempted_at, COALESCE(a.status_code, 0), a.response_body, a.error, a.outcome,
		       COALESCE(p.slug, '')
		FROM notification_delivery_attempts a
		LEFT JOIN issues i ON i.id = a.issue_id
		LEFT JOIN projects p ON p.id = i.project_id
		WHERE a.channel_id = $1
		ORDER BY a.id DESC LIMIT $2
	`, channelID, notify.AttemptsKeptPerChannel)
	if err != nil {
		return nil, fmt.Errorf("list notification delivery attempts: %w", err)
	}
	attempts, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (notify.Attempt, error) {
		var attempt notify.Attempt
		err := row.Scan(&attempt.ID, &attempt.ChannelID, &attempt.IssueID, &attempt.Trigger, &attempt.Number, &attempt.At,
			&attempt.StatusCode, &attempt.ResponseBody, &attempt.Error, &attempt.Outcome, &attempt.ProjectSlug)
		return attempt, err
	})
	if err != nil {
		return nil, fmt.Errorf("scan notification delivery attempts: %w", err)
	}
	return attempts, nil
}

func tagFiltersOrEmpty(filters []notify.TagFilter) []notify.TagFilter {
	if filters == nil {
		return []notify.TagFilter{}
	}
	return filters
}

func (repository *notificationChannelRepository) ProjectMuteRules(ctx context.Context, projectID int64) ([]notify.MuteRule, error) {
	return projectMuteRules(ctx, repository.pool, projectID)
}

func projectMuteRules(ctx context.Context, queries rowQuerier, projectID int64) ([]notify.MuteRule, error) {
	rules := []notify.MuteRule{}
	err := queries.QueryRow(ctx, `
		SELECT COALESCE(r.rules, '[]'::jsonb) FROM projects p
		LEFT JOIN notification_project_mute_rules r ON r.project_id = p.id
		WHERE p.id = $1
	`, projectID).Scan(&rules)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, project.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get project mute rules: %w", err)
	}
	return rules, nil
}

func (repository *notificationChannelRepository) SetProjectMuteRules(ctx context.Context, projectID int64, rules []notify.MuteRule) error {
	return pgx.BeginFunc(ctx, repository.pool, func(tx pgx.Tx) error {
		return setProjectMuteRules(ctx, tx, projectID, rules)
	})
}

// EditProjectMuteRules locks the project, because the rules have no row until
// the first is saved, and reads them in the next statement: one that waits for
// the lock would read them as they were before the wait.
func (repository *notificationChannelRepository) EditProjectMuteRules(ctx context.Context, projectID int64, edit func([]notify.MuteRule) ([]notify.MuteRule, error)) (before, after []notify.MuteRule, err error) {
	err = pgx.BeginFunc(ctx, repository.pool, func(tx pgx.Tx) error {
		if err := lockProjectMuteRules(ctx, tx, projectID); err != nil {
			return err
		}
		var err error
		if before, err = projectMuteRules(ctx, tx, projectID); err != nil {
			return err
		}
		if after, err = edit(before); err != nil {
			return err
		}
		return setProjectMuteRules(ctx, tx, projectID, after)
	})
	if err != nil {
		return nil, nil, err
	}
	return before, after, nil
}

func lockProjectMuteRules(ctx context.Context, tx pgx.Tx, projectID int64) error {
	if _, err := tx.Exec(ctx, `SELECT 1 FROM projects WHERE id = $1 FOR NO KEY UPDATE`, projectID); err != nil {
		return fmt.Errorf("lock project for mute rules: %w", err)
	}
	return nil
}

func setProjectMuteRules(ctx context.Context, tx pgx.Tx, projectID int64, rules []notify.MuteRule) error {
	if err := lockProjectMuteRules(ctx, tx, projectID); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `
		INSERT INTO notification_project_mute_rules (project_id, rules)
		SELECT id, $2 FROM projects WHERE id = $1
		ON CONFLICT (project_id) DO UPDATE SET rules = EXCLUDED.rules
	`, projectID, muteRulesOrEmpty(rules))
	if err != nil {
		return fmt.Errorf("set project mute rules: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return project.ErrNotFound
	}
	return nil
}

func valueOrEmpty(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

type notificationQueue struct {
	pool *pgxpool.Pool
}

var _ notify.Queue = (*notificationQueue)(nil)

func NewNotificationQueue(pool *pgxpool.Pool) notify.Queue {
	return &notificationQueue{pool: pool}
}

// Claim first drops deliveries whose channel was disabled after they were
// queued, then leases the due ones. SKIP LOCKED lets several Faultline
// instances drain the same queue without claiming a row twice.
func (queue *notificationQueue) Claim(ctx context.Context, now time.Time, limit int, lease time.Duration) ([]notify.PendingDelivery, error) {
	tx, err := queue.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin claim notification deliveries: %w", err)
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, `
		DELETE FROM notification_deliveries d USING notification_channels c
		WHERE d.channel_id = c.id AND NOT c.enabled
	`); err != nil {
		return nil, fmt.Errorf("drop deliveries of disabled channels: %w", err)
	}
	rows, err := tx.Query(ctx, `
		WITH due AS (
			SELECT id FROM notification_deliveries
			WHERE next_attempt_at <= $1
			ORDER BY next_attempt_at
			LIMIT $2
			FOR UPDATE SKIP LOCKED
		), claimed AS (
			UPDATE notification_deliveries d SET attempts = d.attempts + 1, next_attempt_at = $3
			FROM due WHERE d.id = due.id
			RETURNING d.id, d.channel_id, d.issue_id, d.spike_id, d.trigger, d.environment, d.event_id, d.attempts, d.threshold_count, d.threshold_window_minutes, d.release
		)
		SELECT claimed.id, claimed.channel_id, claimed.attempts, claimed.trigger, claimed.environment, COALESCE(claimed.event_id::text, ''), COALESCE(claimed.release, ''),
		       claimed.threshold_count, claimed.threshold_window_minutes,
		       c.kind, c.target, c.secret, c.proxy_url, c.body_template, c.headers, c.settings, c.telegram_buttons,
		       c.mute_rules || COALESCE(m.rules, '[]'::jsonb), p.slug, p.name, p.icon_emoji,
		       COALESCE(i.id, 0), COALESCE(i.title, ''), COALESCE(i.culprit, ''), COALESCE(`+displayTitleExpression+`, ''), COALESCE(i.display_culprit, ''), COALESCE(i.level, ''),
		       s.limit_per_hour, s.baseline_per_hour
		FROM claimed
		JOIN notification_channels c ON c.id = claimed.channel_id
		LEFT JOIN issues i ON i.id = claimed.issue_id
		LEFT JOIN project_spikes s ON s.id = claimed.spike_id
		JOIN projects p ON p.id = COALESCE(i.project_id, s.project_id)
		LEFT JOIN notification_project_mute_rules m ON m.project_id = p.id
		ORDER BY claimed.id
	`, now, limit, now.Add(lease))
	if err != nil {
		return nil, fmt.Errorf("claim notification deliveries: %w", err)
	}
	defer rows.Close()

	deliveries := make([]notify.PendingDelivery, 0, limit)
	for rows.Next() {
		var (
			delivery      notify.PendingDelivery
			count, window *int
			spikeLimit    *int64
			spikeBaseline *int64
		)
		n := &delivery.Notification
		d := &delivery.Destination
		if err := rows.Scan(&delivery.ID, &delivery.ChannelID, &delivery.Attempts, &n.Trigger, &n.Environment, &n.EventID, &n.Release, &count, &window,
			&d.Kind, &d.Target, &d.Secret, &d.Proxy, &d.BodyTemplate, &d.Headers, &d.Settings, &d.TelegramButtons, &delivery.MuteRules, &n.ProjectSlug, &n.ProjectName, &n.ProjectEmoji, &n.IssueID, &n.Title, &n.Culprit, &n.DisplayTitle, &n.DisplayCulprit, &n.Level, &spikeLimit, &spikeBaseline); err != nil {
			return nil, fmt.Errorf("scan notification delivery: %w", err)
		}
		n.Threshold = thresholdOf(count, window)
		if spikeLimit != nil {
			delivery.Notification = delivery.Notification.WithSpike(notify.Spike{LimitPerHour: *spikeLimit, BaselinePerHour: spikeBaseline})
		}
		deliveries = append(deliveries, delivery)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate notification deliveries: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit claim notification deliveries: %w", err)
	}
	return deliveries, nil
}

func (queue *notificationQueue) Complete(ctx context.Context, delivery notify.PendingDelivery, at time.Time) error {
	return queue.exec(ctx, "complete notification delivery", `
		WITH removed AS (DELETE FROM notification_deliveries WHERE id = $1)
		UPDATE notification_channels SET last_success_at = $3 WHERE id = $2
	`, delivery.ID, delivery.ChannelID, at)
}

func (queue *notificationQueue) Reschedule(ctx context.Context, delivery notify.PendingDelivery, next time.Time, message string, at time.Time) error {
	return queue.exec(ctx, "reschedule notification delivery", `
		WITH rescheduled AS (UPDATE notification_deliveries SET next_attempt_at = $3 WHERE id = $1)
		UPDATE notification_channels SET last_error = $4, last_error_at = $5 WHERE id = $2
	`, delivery.ID, delivery.ChannelID, next, message, at)
}

func (queue *notificationQueue) Abandon(ctx context.Context, delivery notify.PendingDelivery, message string, at time.Time) error {
	return queue.exec(ctx, "abandon notification delivery", `
		WITH removed AS (DELETE FROM notification_deliveries WHERE id = $1)
		UPDATE notification_channels SET last_error = $3, last_error_at = $4 WHERE id = $2
	`, delivery.ID, delivery.ChannelID, message, at)
}

func (queue *notificationQueue) Discard(ctx context.Context, delivery notify.PendingDelivery) error {
	return queue.exec(ctx, "discard notification delivery", `DELETE FROM notification_deliveries WHERE id = $1`, delivery.ID)
}

func (queue *notificationQueue) exec(ctx context.Context, operation, sql string, arguments ...any) error {
	if _, err := queue.pool.Exec(ctx, sql, arguments...); err != nil {
		return fmt.Errorf("%s: %w", operation, err)
	}
	return nil
}

// enqueueNotifications writes, inside the batch's own transaction, one
// delivery per (change, matching enabled channel), one per new release, one
// per threshold the batch's events pushed an issue over, and the personal
// Telegram messages subscribers are owed. A project without enabled channels
// costs one indexed read per flush.
func enqueueNotifications(ctx context.Context, tx pgx.Tx, batch storage.Batch, issueIDs map[string]int64, transitions map[int64]issueTransition, newReleases []string) error {
	changes := issueChanges(batch, issueIDs, transitions)
	if len(changes) == 0 && len(batch.Events) == 0 {
		return nil
	}
	if err := enqueueSubscribedMessages(ctx, tx, batch.ProjectID, changes); err != nil {
		return err
	}
	channels, err := loadChannelFilters(ctx, tx, batch.ProjectID)
	if err != nil || len(channels) == 0 {
		return err
	}
	matched := notify.Match(channels, append(changes, releaseChanges(batch, issueIDs, newReleases)...))
	if err := insertDeliveries(ctx, tx, matched); err != nil {
		return err
	}
	return enqueueThresholdAlerts(ctx, tx, batch, issueIDs, channels)
}

// enqueueStatusNotifications queues, in the transaction that changed the
// issue's status, a delivery to every enabled channel that wants trigger.
// Environment and tag filters are judged on the issue's latest event, the one
// the notification links to; an issue whose events have all expired reaches
// only channels without those filters.
func enqueueStatusNotifications(ctx context.Context, tx pgx.Tx, projectID, issueID int64, trigger notify.Trigger, level string) error {
	channels, err := loadChannelFilters(ctx, tx, projectID)
	if err != nil || len(channels) == 0 {
		return err
	}
	change := notify.IssueChange{IssueID: issueID, Trigger: trigger, Level: level}
	var (
		event    notify.ChangeEvent
		release  string
		tags     []byte
		contexts []byte
	)
	err = tx.QueryRow(ctx, `
		SELECT environment, event_id::text, COALESCE(release, ''), payload->'tags', payload->'contexts'
		FROM events WHERE issue_id = $1 ORDER BY received_at DESC LIMIT 1
	`, issueID).Scan(&event.Environment, &event.EventID, &release, &tags, &contexts)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return fmt.Errorf("load latest event of issue %d: %w", issueID, err)
	default:
		event.Tags = notify.EventTags(ingest.AddContextTags(notify.PayloadTags(tags), contexts), event.Environment, release)
		change.Events = []notify.ChangeEvent{event}
	}
	return insertDeliveries(ctx, tx, notify.Match(channels, []notify.IssueChange{change}))
}

// releaseChanges announces each new release with the batch's events in it;
// the issue is the one the release's first event landed on.
func releaseChanges(batch storage.Batch, issueIDs map[string]int64, newReleases []string) []notify.IssueChange {
	changes := make([]notify.IssueChange, 0, len(newReleases))
	for _, release := range newReleases {
		change := notify.IssueChange{Trigger: notify.TriggerRelease, Release: release}
		for _, event := range batch.Events {
			if valueOrEmpty(event.Release) != release {
				continue
			}
			if change.IssueID == 0 {
				change.IssueID = issueIDs[event.Fingerprint]
			}
			change.Events = append(change.Events, notify.ChangeEvent{
				Environment: event.Environment,
				EventID:     event.EventID.String(),
				Tags:        notify.EventTags(event.Tags, event.Environment, release),
			})
		}
		if change.IssueID != 0 {
			changes = append(changes, change)
		}
	}
	return changes
}

func loadChannelFilters(ctx context.Context, tx pgx.Tx, projectID int64) ([]notify.ChannelFilter, error) {
	rows, err := tx.Query(ctx, `
		SELECT id, notify_new, notify_regression, notify_resolved, notify_ignored, notify_unresolved, notify_release,
		       threshold_count, threshold_window_minutes, environments, min_level, tag_filters
		FROM notification_channels c
		WHERE enabled AND (project_id = $1 OR (project_id IS NULL AND (all_projects OR EXISTS (
			SELECT 1 FROM notification_channel_projects cp WHERE cp.channel_id = c.id AND cp.project_id = $1
		))))
		ORDER BY id
	`, projectID)
	if err != nil {
		return nil, fmt.Errorf("load notification channels: %w", err)
	}
	channels, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (notify.ChannelFilter, error) {
		var (
			channel       notify.ChannelFilter
			count, window *int
		)
		err := row.Scan(&channel.ID, &channel.NotifyNew, &channel.NotifyRegression,
			&channel.NotifyResolved, &channel.NotifyIgnored, &channel.NotifyUnresolved, &channel.NotifyRelease, &count, &window, &channel.Environments, &channel.MinLevel, &channel.TagFilters)
		channel.Threshold = thresholdOf(count, window)
		return channel, err
	})
	if err != nil {
		return nil, fmt.Errorf("scan notification channels: %w", err)
	}
	return channels, nil
}

func thresholdCount(threshold *notify.Threshold) *int {
	if threshold == nil {
		return nil
	}
	return &threshold.Count
}

func thresholdWindow(threshold *notify.Threshold) *int {
	if threshold == nil {
		return nil
	}
	return &threshold.WindowMinutes
}

func thresholdOf(count, window *int) *notify.Threshold {
	if count == nil || window == nil {
		return nil
	}
	return &notify.Threshold{Count: *count, WindowMinutes: *window}
}

func insertDeliveries(ctx context.Context, tx pgx.Tx, deliveries []notify.Delivery) error {
	if len(deliveries) == 0 {
		return nil
	}
	channelIDs := make([]int64, len(deliveries))
	issueIDs := make([]int64, len(deliveries))
	triggers := make([]string, len(deliveries))
	environments := make([]string, len(deliveries))
	eventIDs := make([]string, len(deliveries))
	releases := make([]string, len(deliveries))
	for index, delivery := range deliveries {
		channelIDs[index] = delivery.ChannelID
		issueIDs[index] = delivery.IssueID
		triggers[index] = string(delivery.Trigger)
		environments[index] = delivery.Environment
		eventIDs[index] = delivery.EventID
		releases[index] = delivery.Release
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO notification_deliveries (channel_id, issue_id, trigger, environment, event_id, release)
		SELECT channel_id, issue_id, trigger, environment, NULLIF(event_id, '')::uuid, NULLIF(release, '')
		FROM unnest($1::bigint[], $2::bigint[], $3::text[], $4::text[], $5::text[], $6::text[])
			AS delivery(channel_id, issue_id, trigger, environment, event_id, release)
	`, channelIDs, issueIDs, triggers, environments, eventIDs, releases)
	if err != nil {
		return fmt.Errorf("enqueue notification deliveries: %w", err)
	}
	return nil
}

// enqueueThresholdAlerts counts, for every (threshold channel, unresolved
// issue) the batch's events can have moved, the issue's events in the window
// ending at the newest of them, and queues an alert for each count that
// reached the threshold outside its cooldown. A window is at most a day, so
// it stays inside the chunks the 24-hour columnstore policy has not yet
// compressed, which events_issue_idx serves.
func enqueueThresholdAlerts(ctx context.Context, tx pgx.Tx, batch storage.Batch, issueIDs map[string]int64, channels []notify.ChannelFilter) error {
	if !slices.ContainsFunc(channels, func(channel notify.ChannelFilter) bool { return channel.Threshold != nil }) {
		return nil
	}
	activity, err := unresolvedActivity(ctx, tx, batch, issueIDs)
	if err != nil {
		return err
	}
	probes := notify.ThresholdProbes(channels, activity)
	if len(probes) == 0 {
		return nil
	}
	count := len(probes)
	channelIDs := make([]int64, count)
	probeIssueIDs := make([]int64, count)
	thresholdCounts := make([]int, count)
	windows := make([]int, count)
	accepted := make([]string, count)
	environments := make([]string, count)
	eventIDs := make([]string, count)
	windowEnds := make([]time.Time, count)
	for index, probe := range probes {
		encoded, err := json.Marshal(probe.Environments)
		if err != nil {
			return fmt.Errorf("encode threshold environments: %w", err)
		}
		channelIDs[index] = probe.ChannelID
		probeIssueIDs[index] = probe.IssueID
		thresholdCounts[index] = probe.Threshold.Count
		windows[index] = probe.Threshold.WindowMinutes
		accepted[index] = string(encoded)
		environments[index] = probe.Environment
		eventIDs[index] = probe.EventID
		windowEnds[index] = probe.WindowEnd
	}
	// Two batches of one issue cannot both pass the cooldown check: each
	// holds the issue's row lock from upsertIssues or applyRedirectCounters
	// until it commits, and this statement runs after it, so the later one
	// sees the alert row the earlier one wrote.
	_, err = tx.Exec(ctx, `
		WITH probe AS (
			SELECT * FROM unnest($1::bigint[], $2::bigint[], $3::int[], $4::int[], $5::text[], $6::text[], $7::text[], $8::timestamptz[])
				AS p(channel_id, issue_id, threshold_count, window_minutes, accepted, environment, event_id, window_end)
		), counted AS (
			SELECT probe.*, (
				SELECT count(*) FROM (
					SELECT 1 FROM events e
					WHERE e.issue_id = probe.issue_id
					  AND e.received_at > probe.window_end - make_interval(mins => probe.window_minutes)
					  AND e.received_at <= probe.window_end
					  AND (probe.accepted::jsonb = '[]'::jsonb OR probe.accepted::jsonb ? e.environment)
					LIMIT probe.threshold_count
				) AS windowed
			) AS seen
			FROM probe
			WHERE NOT EXISTS (
				SELECT 1 FROM notification_threshold_alerts a
				WHERE a.channel_id = probe.channel_id AND a.issue_id = probe.issue_id AND a.cooldown_until > probe.window_end
			)
		), fired AS (
			INSERT INTO notification_threshold_alerts AS a (channel_id, issue_id, cooldown_until)
			SELECT channel_id, issue_id, window_end + make_interval(mins => window_minutes)
			FROM counted WHERE seen >= threshold_count
			ON CONFLICT (channel_id, issue_id) DO UPDATE SET cooldown_until = EXCLUDED.cooldown_until
			RETURNING a.channel_id, a.issue_id
		)
		INSERT INTO notification_deliveries (channel_id, issue_id, trigger, environment, event_id, threshold_count, threshold_window_minutes)
		SELECT probe.channel_id, probe.issue_id, 'threshold', probe.environment, NULLIF(probe.event_id, '')::uuid, probe.threshold_count, probe.window_minutes
		FROM fired JOIN probe ON probe.channel_id = fired.channel_id AND probe.issue_id = fired.issue_id
	`, channelIDs, probeIssueIDs, thresholdCounts, windows, accepted, environments, eventIDs, windowEnds)
	if err != nil {
		return fmt.Errorf("enqueue threshold alerts: %w", err)
	}
	return nil
}

// unresolvedActivity returns the batch's issues that are unresolved after
// the batch, each with the batch's events on it.
func unresolvedActivity(ctx context.Context, tx pgx.Tx, batch storage.Batch, issueIDs map[string]int64) ([]notify.IssueActivity, error) {
	recent := make(map[int64][]notify.RecentEvent)
	for _, event := range batch.Events {
		issueID := issueIDs[event.Fingerprint]
		recent[issueID] = append(recent[issueID], notify.RecentEvent{
			Environment: event.Environment,
			EventID:     event.EventID.String(),
			ReceivedAt:  event.ReceivedAt,
			Tags:        notify.EventTags(event.Tags, event.Environment, valueOrEmpty(event.Release)),
		})
	}
	touched := slices.Collect(maps.Keys(recent))
	rows, err := tx.Query(ctx, `SELECT id, level FROM issues WHERE id = ANY($1::bigint[]) AND status = 'unresolved' ORDER BY id`, touched)
	if err != nil {
		return nil, fmt.Errorf("load unresolved issues: %w", err)
	}
	activity, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (notify.IssueActivity, error) {
		var issue notify.IssueActivity
		if err := row.Scan(&issue.IssueID, &issue.Level); err != nil {
			return notify.IssueActivity{}, err
		}
		issue.Recent = slices.SortedStableFunc(slices.Values(recent[issue.IssueID]), func(a, b notify.RecentEvent) int {
			return a.ReceivedAt.Compare(b.ReceivedAt)
		})
		return issue, nil
	})
	if err != nil {
		return nil, fmt.Errorf("scan unresolved issues: %w", err)
	}
	return activity, nil
}

// NotificationBacklog counts the deliveries left in the outbox: due, leased,
// or waiting out a retry delay.
type NotificationBacklog struct {
	pool *pgxpool.Pool
}

func NewNotificationBacklog(pool *pgxpool.Pool) *NotificationBacklog {
	return &NotificationBacklog{pool: pool}
}

func (backlog *NotificationBacklog) Pending(ctx context.Context) (int64, error) {
	var pending int64
	if err := backlog.pool.QueryRow(ctx, `SELECT count(*) FROM notification_deliveries`).Scan(&pending); err != nil {
		return 0, fmt.Errorf("count pending notification deliveries: %w", err)
	}
	return pending, nil
}
