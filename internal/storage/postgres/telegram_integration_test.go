//go:build integration

package postgres_test

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/auth"
	"github.com/ramilS/faultline/internal/issue"
	"github.com/ramilS/faultline/internal/notify"
	storagepostgres "github.com/ramilS/faultline/internal/storage/postgres"
	"github.com/ramilS/faultline/internal/telegrambot"
)

const telegramTestToken = "123456789:AAEhBP0av28fsJz-2kqEs_a1b2c3d4e5f6g"

type queuedPersonalMessage struct {
	userID     int64
	issueID    int64
	trigger    string
	assignedBy string
}

func queuedPersonalMessages(t *testing.T, ctx context.Context, pool *pgxpool.Pool) []queuedPersonalMessage {
	t.Helper()
	rows, err := pool.Query(ctx, `SELECT user_id, issue_id, trigger, assigned_by FROM telegram_direct_messages ORDER BY id`)
	if err != nil {
		t.Fatalf("query personal messages: %v", err)
	}
	defer rows.Close()
	var messages []queuedPersonalMessage
	for rows.Next() {
		var message queuedPersonalMessage
		if err := rows.Scan(&message.userID, &message.issueID, &message.trigger, &message.assignedBy); err != nil {
			t.Fatalf("scan personal message: %v", err)
		}
		messages = append(messages, message)
	}
	return messages
}

// grantProject puts user in a group that reaches projectID.
func grantProject(t *testing.T, ctx context.Context, pool *pgxpool.Pool, userID, projectID int64) {
	t.Helper()
	if _, err := pool.Exec(ctx, `
		WITH g AS (INSERT INTO groups (name) VALUES ('g-' || $1::bigint || '-' || $2::bigint) RETURNING id),
		     m AS (INSERT INTO group_members (group_id, user_id) SELECT id, $1::bigint FROM g)
		INSERT INTO group_projects (group_id, project_id) SELECT id, $2::bigint FROM g
	`, userID, projectID); err != nil {
		t.Fatalf("grant project: %v", err)
	}
}

func linkTelegram(t *testing.T, ctx context.Context, store *storagepostgres.TelegramStore, userID, telegramUserID int64) {
	t.Helper()
	if err := store.SaveLink(ctx, userID, telegrambot.Account{ID: telegramUserID, Username: "tg", Name: "Tg"}); err != nil {
		t.Fatalf("link telegram: %v", err)
	}
}

func TestTelegramLinkCodeWorksOnceAndOnlyBeforeItExpires(t *testing.T) {
	ctx, pool, _ := issueTestEnv(t)
	store := storagepostgres.NewTelegramStore(pool)
	users := storagepostgres.NewAuthRepository(pool).Users
	ann := createUser(t, ctx, users, "ann@example.com")
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)

	if err := store.ReplaceLinkCode(ctx, ann.ID, []byte("old-hash"), now.Add(time.Minute)); err != nil {
		t.Fatalf("store code: %v", err)
	}
	if err := store.ReplaceLinkCode(ctx, ann.ID, []byte("new-hash"), now.Add(time.Minute)); err != nil {
		t.Fatalf("replace code: %v", err)
	}
	if _, err := store.ConsumeLinkCode(ctx, []byte("old-hash"), now); !errors.Is(err, telegrambot.ErrInvalidCode) {
		t.Fatalf("replaced code consumed: %v", err)
	}
	if userID, err := store.ConsumeLinkCode(ctx, []byte("new-hash"), now); err != nil || userID != ann.ID {
		t.Fatalf("consume = %d, %v", userID, err)
	}
	if _, err := store.ConsumeLinkCode(ctx, []byte("new-hash"), now); !errors.Is(err, telegrambot.ErrInvalidCode) {
		t.Fatalf("second consume = %v, want ErrInvalidCode", err)
	}

	if err := store.ReplaceLinkCode(ctx, ann.ID, []byte("late-hash"), now); err != nil {
		t.Fatalf("store code: %v", err)
	}
	if _, err := store.ConsumeLinkCode(ctx, []byte("late-hash"), now); !errors.Is(err, telegrambot.ErrInvalidCode) {
		t.Fatalf("expired consume = %v, want ErrInvalidCode", err)
	}
}

func TestTelegramAccountLinksToOneUserAndUnlinkDropsThePendingCode(t *testing.T) {
	ctx, pool, projectID := issueTestEnv(t)
	store := storagepostgres.NewTelegramStore(pool)
	users := storagepostgres.NewAuthRepository(pool).Users
	ann := createUser(t, ctx, users, "ann@example.com")
	bob := createUser(t, ctx, users, "bob@example.com")

	linkTelegram(t, ctx, store, ann.ID, 501)
	if err := store.SetPreferences(ctx, ann.ID, false, []int64{projectID}); err != nil {
		t.Fatalf("preferences: %v", err)
	}
	link, err := store.Link(ctx, ann.ID)
	if err != nil || link.Account.ID != 501 || link.NotifyAssigned || !slices.Equal(link.ProjectIDs, []int64{projectID}) {
		t.Fatalf("link = %+v, %v", link, err)
	}

	linkTelegram(t, ctx, store, bob.ID, 501)
	if _, err := store.Link(ctx, ann.ID); !errors.Is(err, telegrambot.ErrNotLinked) {
		t.Fatalf("ann still linked after bob took the account: %v", err)
	}
	if userID, err := store.LinkedUser(ctx, 501); err != nil || userID != bob.ID {
		t.Fatalf("LinkedUser = %d, %v; want bob", userID, err)
	}

	if err := store.ReplaceLinkCode(ctx, bob.ID, []byte("pending"), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := store.Unlink(ctx, bob.ID); err != nil {
		t.Fatalf("unlink: %v", err)
	}
	if _, err := store.LinkedUser(ctx, 501); !errors.Is(err, telegrambot.ErrNotLinked) {
		t.Fatalf("still linked after unlink: %v", err)
	}
	if _, err := store.ConsumeLinkCode(ctx, []byte("pending"), time.Now()); !errors.Is(err, telegrambot.ErrInvalidCode) {
		t.Fatalf("a code issued before unlinking still works: %v", err)
	}
	if err := store.SetPreferences(ctx, bob.ID, true, nil); !errors.Is(err, telegrambot.ErrNotLinked) {
		t.Fatalf("preferences of an unlinked user = %v, want ErrNotLinked", err)
	}
}

func TestTelegramPollLeaseKeepsASecondInstanceOut(t *testing.T) {
	ctx, pool, _ := issueTestEnv(t)
	store := storagepostgres.NewTelegramStore(pool)
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)

	offset, held, err := store.AcquirePoll(ctx, 42, "a", now, now.Add(time.Minute))
	if err != nil || !held || offset != 0 {
		t.Fatalf("first acquire = %d, %v, %v", offset, held, err)
	}
	if err := store.SaveOffset(ctx, 42, "a", 17); err != nil {
		t.Fatal(err)
	}
	if _, held, _ := store.AcquirePoll(ctx, 42, "b", now.Add(30*time.Second), now.Add(90*time.Second)); held {
		t.Fatal("b took a live lease")
	}
	if err := store.SaveOffset(ctx, 42, "b", 99); err != nil {
		t.Fatal(err)
	}
	if offset, held, _ := store.AcquirePoll(ctx, 42, "a", now.Add(30*time.Second), now.Add(90*time.Second)); !held || offset != 17 {
		t.Fatalf("renewal = %d, %v; want a's offset 17 kept", offset, held)
	}
	if offset, held, _ := store.AcquirePoll(ctx, 42, "b", now.Add(2*time.Minute), now.Add(3*time.Minute)); !held || offset != 17 {
		t.Fatalf("after expiry b got %d, %v; want the lease with offset 17", offset, held)
	}
}

func TestTelegramChannelBotsAreTheEnabledChannelsWithButtonsOncePerBot(t *testing.T) {
	ctx, pool, projectID := issueTestEnv(t)
	channels := storagepostgres.NewNotificationChannelRepository(pool)
	store := storagepostgres.NewTelegramStore(pool)
	telegram := func(name, token string, buttons, enabled bool) {
		createChannel(t, ctx, channels, projectID, notify.ChannelInput{
			Name: name, Kind: notify.KindTelegram, Target: "-100", Secret: &token, Proxy: new("socks5://proxy.example:1080"),
			Enabled: enabled, NotifyNew: true, TelegramButtons: buttons,
		})
	}
	telegram("first", telegramTestToken, true, true)
	telegram("same bot", telegramTestToken, true, true)
	telegram("no buttons", "222222222:AAEhBP0av28fsJz-2kqEs_a1b2c3d4e5f6g", false, true)
	telegram("disabled", "333333333:AAEhBP0av28fsJz-2kqEs_a1b2c3d4e5f6g", true, false)

	bots, err := store.ChannelBots(ctx)

	want := []telegrambot.Bot{{ID: 123456789, Token: telegramTestToken, Proxy: "socks5://proxy.example:1080"}}
	if err != nil || !slices.Equal(bots, want) {
		t.Fatalf("ChannelBots = %+v, %v; want %+v", bots, err, want)
	}
	listed, err := channels.List(ctx, projectID)
	if err != nil || !listed[0].TelegramButtons || listed[2].TelegramButtons {
		t.Fatalf("listed buttons = %+v, %v", listed, err)
	}
}

func TestAssigningAnIssueQueuesAPersonalMessageForTheNewAssignee(t *testing.T) {
	ctx, pool, projectID := issueTestEnv(t)
	store := storagepostgres.NewTelegramStore(pool)
	users := storagepostgres.NewAuthRepository(pool).Users
	issues := storagepostgres.NewIssueRepository(pool)
	sink := storagepostgres.NewEventSink(pool)
	ann := createUser(t, ctx, users, "ann@example.com")
	bob := createUser(t, ctx, users, "bob@example.com")
	quiet := createUser(t, ctx, users, "quiet@example.com")
	unlinked := createUser(t, ctx, users, "unlinked@example.com")
	linkTelegram(t, ctx, store, ann.ID, 501)
	linkTelegram(t, ctx, store, bob.ID, 502)
	linkTelegram(t, ctx, store, quiet.ID, 503)
	if err := store.SetPreferences(ctx, quiet.ID, false, nil); err != nil {
		t.Fatal(err)
	}
	persistEvent(t, ctx, sink, projectID, hex64("assign-dm"), "error", "production", time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC))
	issueID := issueIDFor(t, ctx, pool, projectID, hex64("assign-dm"))
	assign := func(assignee *auth.User, actor auth.User) {
		t.Helper()
		var id *int64
		if assignee != nil {
			id = &assignee.ID
		}
		if err := issues.Assign(ctx, access.Unrestricted(), issue.Actor{UserID: actor.ID, Source: issue.SourceDashboard}, issueID, id); err != nil {
			t.Fatalf("assign: %v", err)
		}
	}

	assign(&ann, bob)
	assign(&ann, bob)
	assign(&bob, bob)
	assign(&quiet, bob)
	assign(&unlinked, bob)
	assign(nil, bob)
	assign(&ann, bob)

	want := []queuedPersonalMessage{
		{ann.ID, issueID, "assigned", "bob@example.com"},
		{ann.ID, issueID, "assigned", "bob@example.com"},
	}
	if got := queuedPersonalMessages(t, ctx, pool); !slices.Equal(got, want) {
		t.Fatalf("personal messages = %+v, want %+v", got, want)
	}
}

func TestNewIssuesQueuePersonalMessagesForSubscribersWhoReachTheProject(t *testing.T) {
	ctx, pool, projectID := issueTestEnv(t)
	store := storagepostgres.NewTelegramStore(pool)
	users := storagepostgres.NewAuthRepository(pool).Users
	sink := storagepostgres.NewEventSink(pool)
	member := createUser(t, ctx, users, "member@example.com")
	outsider := createUser(t, ctx, users, "outsider@example.com")
	notSubscribed := createUser(t, ctx, users, "other@example.com")
	grantProject(t, ctx, pool, member.ID, projectID)
	grantProject(t, ctx, pool, notSubscribed.ID, projectID)
	for index, user := range []auth.User{member, outsider, notSubscribed} {
		linkTelegram(t, ctx, store, user.ID, int64(600+index))
	}
	for _, user := range []auth.User{member, outsider} {
		if err := store.SetPreferences(ctx, user.ID, true, []int64{projectID}); err != nil {
			t.Fatal(err)
		}
	}

	persistEvent(t, ctx, sink, projectID, hex64("subscribed-new"), "error", "production", time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC))
	issueID := issueIDFor(t, ctx, pool, projectID, hex64("subscribed-new"))

	want := []queuedPersonalMessage{{member.ID, issueID, "new", ""}}
	if got := queuedPersonalMessages(t, ctx, pool); !slices.Equal(got, want) {
		t.Fatalf("personal messages = %+v, want %+v", got, want)
	}
}

func TestPersonalMessageQueueSendsToTheLinkedAccountAndDropsLostAccess(t *testing.T) {
	ctx, pool, projectID := issueTestEnv(t)
	store := storagepostgres.NewTelegramStore(pool)
	users := storagepostgres.NewAuthRepository(pool).Users
	issues := storagepostgres.NewIssueRepository(pool)
	sink := storagepostgres.NewEventSink(pool)
	member := createUser(t, ctx, users, "member@example.com")
	former := createUser(t, ctx, users, "former@example.com")
	grantProject(t, ctx, pool, member.ID, projectID)
	grantProject(t, ctx, pool, former.ID, projectID)
	linkTelegram(t, ctx, store, member.ID, 701)
	linkTelegram(t, ctx, store, former.ID, 702)
	persistEvent(t, ctx, sink, projectID, hex64("dm-queue"), "error", "production", time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC))
	issueID := issueIDFor(t, ctx, pool, projectID, hex64("dm-queue"))
	for _, user := range []auth.User{member, former} {
		if err := issues.Assign(ctx, access.Unrestricted(), issue.Actor{Source: issue.SourceDashboard}, issueID, &user.ID); err != nil {
			t.Fatalf("assign: %v", err)
		}
	}
	if _, err := pool.Exec(ctx, `DELETE FROM group_members WHERE user_id = $1`, former.ID); err != nil {
		t.Fatal(err)
	}
	queue := storagepostgres.NewTelegramDirectQueue(pool, telegramTestToken, "socks5://proxy.example:1080")
	now := time.Now()

	claimed, err := queue.Claim(ctx, now.Add(time.Second), 10, time.Minute)

	if err != nil || len(claimed) != 1 {
		t.Fatalf("Claim = %+v, %v; want only the member's message", claimed, err)
	}
	message := claimed[0]
	wantDestination := notify.Destination{Kind: notify.KindTelegram, Target: "701", Secret: telegramTestToken, Proxy: "socks5://proxy.example:1080", TelegramButtons: true}
	if !destinationsEqual(message.Destination, wantDestination) || message.Notification.Trigger != notify.TriggerAssigned || message.Notification.IssueID != issueID || message.Attempts != 1 {
		t.Fatalf("claimed = %+v", message)
	}
	if got := queuedPersonalMessages(t, ctx, pool); len(got) != 1 || got[0].userID != member.ID {
		t.Fatalf("queue after claim = %+v, want the former member's message dropped", got)
	}
	if err := queue.Complete(ctx, message, now); err != nil {
		t.Fatal(err)
	}
	if got := queuedPersonalMessages(t, ctx, pool); len(got) != 0 {
		t.Fatalf("queue after complete = %+v", got)
	}
}

func destinationsEqual(a, b notify.Destination) bool {
	return a.Kind == b.Kind && a.Target == b.Target && a.Secret == b.Secret && a.Proxy == b.Proxy && a.TelegramButtons == b.TelegramButtons
}

func TestTelegramCallbackKeyIsCreatedOnceAndKept(t *testing.T) {
	ctx, pool, _ := issueTestEnv(t)
	store := storagepostgres.NewTelegramStore(pool)

	first, err := store.CallbackKey(ctx)
	if err != nil || len(first) != notify.CallbackKeyBytes {
		t.Fatalf("first key = %x, %v", first, err)
	}
	second, err := store.CallbackKey(ctx)
	if err != nil || !bytes.Equal(first, second) {
		t.Fatalf("second key = %x, %v; want the first kept", second, err)
	}
}
