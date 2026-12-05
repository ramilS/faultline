package postgres

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ramilS/faultline/internal/notify"
	"github.com/ramilS/faultline/internal/telegrambot"
)

// TelegramStore backs the Telegram bots and the dashboard's Telegram link.
type TelegramStore struct {
	pool *pgxpool.Pool
}

var (
	_ telegrambot.Store     = (*TelegramStore)(nil)
	_ telegrambot.LinkStore = (*TelegramStore)(nil)
)

func NewTelegramStore(pool *pgxpool.Pool) *TelegramStore {
	return &TelegramStore{pool: pool}
}

// CallbackKey returns the key that signs button callback data, writing a
// random one first if the database has none. Concurrent first starts agree
// on whichever insert landed.
func (store *TelegramStore) CallbackKey(ctx context.Context) ([]byte, error) {
	candidate := make([]byte, notify.CallbackKeyBytes)
	if _, err := rand.Read(candidate); err != nil {
		return nil, fmt.Errorf("generate telegram callback key: %w", err)
	}
	if _, err := store.pool.Exec(ctx, `INSERT INTO telegram_callback_key (key) VALUES ($1) ON CONFLICT DO NOTHING`, candidate); err != nil {
		return nil, fmt.Errorf("store telegram callback key: %w", err)
	}
	var key []byte
	if err := store.pool.QueryRow(ctx, `SELECT key FROM telegram_callback_key`).Scan(&key); err != nil {
		return nil, fmt.Errorf("load telegram callback key: %w", err)
	}
	return key, nil
}

func (store *TelegramStore) ChannelBots(ctx context.Context) ([]telegrambot.Bot, error) {
	rows, err := store.pool.Query(ctx, `
		SELECT secret, proxy_url FROM notification_channels
		WHERE kind = 'telegram' AND telegram_buttons AND enabled AND secret <> ''
		ORDER BY id
	`)
	if err != nil {
		return nil, fmt.Errorf("list telegram channel bots: %w", err)
	}
	defer rows.Close()
	seen := map[int64]bool{}
	bots := make([]telegrambot.Bot, 0)
	for rows.Next() {
		var token, proxy string
		if err := rows.Scan(&token, &proxy); err != nil {
			return nil, fmt.Errorf("scan telegram channel bot: %w", err)
		}
		id, ok := notify.BotID(token)
		if !ok || seen[id] {
			continue
		}
		seen[id] = true
		bots = append(bots, telegrambot.Bot{ID: id, Token: token, Proxy: proxy})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate telegram channel bots: %w", err)
	}
	return bots, nil
}

func (store *TelegramStore) AcquirePoll(ctx context.Context, botID int64, owner string, now, until time.Time) (int64, bool, error) {
	var offset int64
	err := store.pool.QueryRow(ctx, `
		INSERT INTO telegram_bot_polls AS poll (bot_id, lease_owner, lease_until) VALUES ($1, $2, $4)
		ON CONFLICT (bot_id) DO UPDATE SET lease_owner = EXCLUDED.lease_owner, lease_until = EXCLUDED.lease_until
		WHERE poll.lease_owner = EXCLUDED.lease_owner OR poll.lease_until IS NULL OR poll.lease_until < $3
		RETURNING update_offset
	`, botID, owner, now, until).Scan(&offset)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("acquire telegram poll lease: %w", err)
	}
	return offset, true, nil
}

func (store *TelegramStore) SaveOffset(ctx context.Context, botID int64, owner string, offset int64) error {
	if _, err := store.pool.Exec(ctx, `
		UPDATE telegram_bot_polls SET update_offset = $3 WHERE bot_id = $1 AND lease_owner = $2
	`, botID, owner, offset); err != nil {
		return fmt.Errorf("save telegram update offset: %w", err)
	}
	return nil
}

func (store *TelegramStore) ReplaceLinkCode(ctx context.Context, userID int64, codeHash []byte, expiresAt time.Time) error {
	if _, err := store.pool.Exec(ctx, `
		INSERT INTO telegram_link_codes (user_id, code_hash, expires_at) VALUES ($1, $2, $3)
		ON CONFLICT (user_id) DO UPDATE SET code_hash = EXCLUDED.code_hash, expires_at = EXCLUDED.expires_at
	`, userID, codeHash, expiresAt); err != nil {
		return fmt.Errorf("store telegram link code: %w", err)
	}
	return nil
}

// ConsumeLinkCode deletes the code whether or not it expired: an expired
// code is never good again.
func (store *TelegramStore) ConsumeLinkCode(ctx context.Context, codeHash []byte, now time.Time) (int64, error) {
	var (
		userID    int64
		expiresAt time.Time
	)
	err := store.pool.QueryRow(ctx, `DELETE FROM telegram_link_codes WHERE code_hash = $1 RETURNING user_id, expires_at`, codeHash).Scan(&userID, &expiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, telegrambot.ErrInvalidCode
	}
	if err != nil {
		return 0, fmt.Errorf("consume telegram link code: %w", err)
	}
	if !now.Before(expiresAt) {
		return 0, telegrambot.ErrInvalidCode
	}
	return userID, nil
}

// SaveLink moves the Telegram account to userID when another user had it:
// one Telegram account acts as one Faultline user.
func (store *TelegramStore) SaveLink(ctx context.Context, userID int64, account telegrambot.Account) error {
	tx, err := store.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin save telegram link: %w", err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `DELETE FROM telegram_links WHERE telegram_user_id = $1 AND user_id <> $2`, account.ID, userID); err != nil {
		return fmt.Errorf("unlink telegram account from its previous user: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO telegram_links (user_id, telegram_user_id, telegram_username, telegram_name) VALUES ($1, $2, $3, $4)
		ON CONFLICT (user_id) DO UPDATE SET telegram_user_id = EXCLUDED.telegram_user_id,
			telegram_username = EXCLUDED.telegram_username, telegram_name = EXCLUDED.telegram_name, linked_at = now()
	`, userID, account.ID, account.Username, account.Name); err != nil {
		return fmt.Errorf("save telegram link: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit telegram link: %w", err)
	}
	return nil
}

func (store *TelegramStore) LinkedUser(ctx context.Context, telegramUserID int64) (int64, error) {
	var userID int64
	err := store.pool.QueryRow(ctx, `SELECT user_id FROM telegram_links WHERE telegram_user_id = $1`, telegramUserID).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, telegrambot.ErrNotLinked
	}
	if err != nil {
		return 0, fmt.Errorf("find linked telegram user: %w", err)
	}
	return userID, nil
}

func (store *TelegramStore) Link(ctx context.Context, userID int64) (telegrambot.Link, error) {
	var link telegrambot.Link
	err := store.pool.QueryRow(ctx, `
		SELECT telegram_user_id, telegram_username, telegram_name, notify_assigned, linked_at,
		       ARRAY(SELECT project_id FROM telegram_subscriptions s WHERE s.user_id = l.user_id ORDER BY project_id)
		FROM telegram_links l WHERE user_id = $1
	`, userID).Scan(&link.Account.ID, &link.Account.Username, &link.Account.Name, &link.NotifyAssigned, &link.LinkedAt, &link.ProjectIDs)
	if errors.Is(err, pgx.ErrNoRows) {
		return telegrambot.Link{}, telegrambot.ErrNotLinked
	}
	if err != nil {
		return telegrambot.Link{}, fmt.Errorf("load telegram link: %w", err)
	}
	return link, nil
}

// Unlink also drops a pending code, so one issued before unlinking cannot
// link the account again.
func (store *TelegramStore) Unlink(ctx context.Context, userID int64) error {
	if _, err := store.pool.Exec(ctx, `
		WITH codes AS (DELETE FROM telegram_link_codes WHERE user_id = $1)
		DELETE FROM telegram_links WHERE user_id = $1
	`, userID); err != nil {
		return fmt.Errorf("unlink telegram: %w", err)
	}
	return nil
}

func (store *TelegramStore) SetPreferences(ctx context.Context, userID int64, notifyAssigned bool, projectIDs []int64) error {
	tx, err := store.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin telegram preferences: %w", err)
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE telegram_links SET notify_assigned = $2 WHERE user_id = $1`, userID, notifyAssigned)
	if err != nil {
		return fmt.Errorf("update telegram preferences: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return telegrambot.ErrNotLinked
	}
	if _, err := tx.Exec(ctx, `
		WITH removed AS (DELETE FROM telegram_subscriptions WHERE user_id = $1)
		INSERT INTO telegram_subscriptions (user_id, project_id)
		SELECT $1, project.id FROM projects project WHERE project.id = ANY($2::bigint[])
	`, userID, projectIDs); err != nil {
		return fmt.Errorf("replace telegram subscriptions: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit telegram preferences: %w", err)
	}
	return nil
}

// userReachesProject is the access rule of access.Resolver in SQL: an
// active owner reaches every project, anyone else those of their groups. It
// expects the user aliased u and the project id as project_id_expr.
func userReachesProject(projectIDExpr string) string {
	return `u.deactivated_at IS NULL AND (u.role = 'owner' OR EXISTS (
		SELECT 1 FROM group_members gm JOIN group_projects gp ON gp.group_id = gm.group_id
		WHERE gm.user_id = u.id AND gp.project_id = ` + projectIDExpr + `))`
}

// enqueueSubscribedMessages owes a personal message, inside the batch's
// transaction, to every linked user who subscribed to the project and can
// still reach it.
func enqueueSubscribedMessages(ctx context.Context, tx pgx.Tx, projectID int64, changes []notify.IssueChange) error {
	everything := []notify.ChannelFilter{{NotifyNew: true, NotifyRegression: true, MinLevel: "debug"}}
	deliveries := notify.Match(everything, changes)
	if len(deliveries) == 0 {
		return nil
	}
	issueIDs := make([]int64, len(deliveries))
	triggers := make([]string, len(deliveries))
	environments := make([]string, len(deliveries))
	eventIDs := make([]string, len(deliveries))
	for index, delivery := range deliveries {
		issueIDs[index] = delivery.IssueID
		triggers[index] = string(delivery.Trigger)
		environments[index] = delivery.Environment
		eventIDs[index] = delivery.EventID
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO telegram_direct_messages (user_id, issue_id, trigger, environment, event_id)
		SELECT s.user_id, change.issue_id, change.trigger, change.environment, NULLIF(change.event_id, '')::uuid
		FROM unnest($2::bigint[], $3::text[], $4::text[], $5::text[]) AS change(issue_id, trigger, environment, event_id)
		JOIN telegram_subscriptions s ON s.project_id = $1
		JOIN users u ON u.id = s.user_id
		WHERE `+userReachesProject("$1")+`
		ORDER BY s.user_id, change.issue_id
	`, projectID, issueIDs, triggers, environments, eventIDs)
	if err != nil {
		return fmt.Errorf("enqueue telegram personal messages: %w", err)
	}
	return nil
}

// telegramDirectQueue drains telegram_direct_messages through the instance
// bot. It satisfies notify.Queue, so notify.Worker sends personal messages
// with the same retries as channel deliveries.
type telegramDirectQueue struct {
	pool  *pgxpool.Pool
	token string
	proxy string
}

var _ notify.Queue = (*telegramDirectQueue)(nil)

// NewTelegramDirectQueue sends through the bot with token, via proxy when
// set. An empty token fails each message permanently, so messages queued
// while no instance bot is configured are dropped rather than kept.
func NewTelegramDirectQueue(pool *pgxpool.Pool, token, proxy string) notify.Queue {
	return &telegramDirectQueue{pool: pool, token: token, proxy: proxy}
}

// Claim first drops messages whose user was deactivated or lost access to
// the issue's project since they were queued.
func (queue *telegramDirectQueue) Claim(ctx context.Context, now time.Time, limit int, lease time.Duration) ([]notify.PendingDelivery, error) {
	tx, err := queue.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin claim telegram personal messages: %w", err)
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, `
		DELETE FROM telegram_direct_messages m USING users u, issues i
		WHERE u.id = m.user_id AND i.id = m.issue_id AND NOT (`+userReachesProject("i.project_id")+`)
	`); err != nil {
		return nil, fmt.Errorf("drop telegram personal messages of users without access: %w", err)
	}
	rows, err := tx.Query(ctx, `
		WITH due AS (
			SELECT id FROM telegram_direct_messages
			WHERE next_attempt_at <= $1
			ORDER BY next_attempt_at
			LIMIT $2
			FOR UPDATE SKIP LOCKED
		), claimed AS (
			UPDATE telegram_direct_messages m SET attempts = m.attempts + 1, next_attempt_at = $3
			FROM due WHERE m.id = due.id
			RETURNING m.id, m.user_id, m.issue_id, m.trigger, m.environment, m.event_id, m.assigned_by, m.attempts
		)
		SELECT claimed.id, claimed.attempts, claimed.trigger, claimed.environment, COALESCE(claimed.event_id::text, ''), claimed.assigned_by,
		       l.telegram_user_id, p.slug, p.name, p.icon_emoji, i.id, i.title, i.culprit, `+displayTitleExpression+`, i.display_culprit, i.level
		FROM claimed
		JOIN telegram_links l ON l.user_id = claimed.user_id
		JOIN issues i ON i.id = claimed.issue_id
		JOIN projects p ON p.id = i.project_id
		ORDER BY claimed.id
	`, now, limit, now.Add(lease))
	if err != nil {
		return nil, fmt.Errorf("claim telegram personal messages: %w", err)
	}
	defer rows.Close()

	messages := make([]notify.PendingDelivery, 0, limit)
	for rows.Next() {
		var (
			message  notify.PendingDelivery
			chatID   int64
			n        = &message.Notification
			assigned string
		)
		if err := rows.Scan(&message.ID, &message.Attempts, &n.Trigger, &n.Environment, &n.EventID, &assigned,
			&chatID, &n.ProjectSlug, &n.ProjectName, &n.ProjectEmoji, &n.IssueID, &n.Title, &n.Culprit, &n.DisplayTitle, &n.DisplayCulprit, &n.Level); err != nil {
			return nil, fmt.Errorf("scan telegram personal message: %w", err)
		}
		n.AssignedBy = assigned
		message.Destination = notify.Destination{
			Kind: notify.KindTelegram, Target: strconv.FormatInt(chatID, 10), Secret: queue.token, Proxy: queue.proxy, TelegramButtons: true,
		}
		messages = append(messages, message)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate telegram personal messages: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit claim telegram personal messages: %w", err)
	}
	return messages, nil
}

func (queue *telegramDirectQueue) Complete(ctx context.Context, message notify.PendingDelivery, _ time.Time) error {
	return queue.exec(ctx, "complete telegram personal message", `DELETE FROM telegram_direct_messages WHERE id = $1`, message.ID)
}

func (queue *telegramDirectQueue) Reschedule(ctx context.Context, message notify.PendingDelivery, next time.Time, _ string, _ time.Time) error {
	return queue.exec(ctx, "reschedule telegram personal message", `UPDATE telegram_direct_messages SET next_attempt_at = $2 WHERE id = $1`, message.ID, next)
}

func (queue *telegramDirectQueue) Abandon(ctx context.Context, message notify.PendingDelivery, _ string, _ time.Time) error {
	return queue.exec(ctx, "abandon telegram personal message", `DELETE FROM telegram_direct_messages WHERE id = $1`, message.ID)
}

func (queue *telegramDirectQueue) Discard(ctx context.Context, message notify.PendingDelivery) error {
	return queue.exec(ctx, "discard telegram personal message", `DELETE FROM telegram_direct_messages WHERE id = $1`, message.ID)
}

func (queue *telegramDirectQueue) exec(ctx context.Context, operation, sql string, arguments ...any) error {
	if _, err := queue.pool.Exec(ctx, sql, arguments...); err != nil {
		return fmt.Errorf("%s: %w", operation, err)
	}
	return nil
}
