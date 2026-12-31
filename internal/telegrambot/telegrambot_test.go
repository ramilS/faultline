package telegrambot

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/auth"
	"github.com/ramilS/faultline/internal/issue"
	"github.com/ramilS/faultline/internal/notify"
)

var testNow = time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)

type fixture struct {
	api    *fakeBotAPI
	store  *memoryStore
	issues *memoryIssues
	signer *notify.CallbackSigner
	poller *Poller
}

const (
	annID   = int64(1)
	bobID   = int64(2)
	deeID   = int64(4)
	issueID = int64(100)
)

func newFixture(t *testing.T, options PollerOptions) *fixture {
	t.Helper()
	fake := newFakeBotAPI(t)
	store := newMemoryStore()
	store.links[annID] = Link{Account: Account{ID: 501}}
	store.links[bobID] = Link{Account: Account{ID: 502}}
	store.links[deeID] = Link{Account: Account{ID: 504}}
	deactivated := testNow.Add(-time.Hour)
	users := memoryUsers{
		annID: {ID: annID, Name: "Ann", Role: auth.RoleMember},
		bobID: {ID: bobID, Name: "Bob", Role: auth.RoleMember},
		deeID: {ID: deeID, Name: "Dee", Role: auth.RoleMember, DeactivatedAt: &deactivated},
	}
	scopes := access.NewResolver(groupAccess{annID: {10}, deeID: {10}})
	issues := &memoryIssues{projects: map[int64]int64{issueID: 10}, statuses: map[int64]issue.Status{issueID: issue.StatusUnresolved}}
	signer := newSigner(t)
	handler := NewHandler(store, users, scopes, issues, signer, HandlerOptions{Now: func() time.Time { return testNow }})
	options.APIBase = fake.server.URL
	options.Client = fake.server.Client()
	options.Now = func() time.Time { return testNow }
	poller, err := NewPoller(store, handler, options)
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{api: fake, store: store, issues: issues, signer: signer, poller: poller}
}

func (f *fixture) pollChannelBot(t *testing.T) (time.Duration, error) {
	t.Helper()
	return f.poller.pollOnce(t.Context(), f.api.api(channelToken), Bot{ID: channelBotID, Token: channelToken})
}

func (f *fixture) pollInstanceBot(t *testing.T) (time.Duration, error) {
	t.Helper()
	return f.poller.pollOnce(t.Context(), f.api.api(instanceToken), Bot{ID: instanceBotID, Token: instanceToken})
}

func (f *fixture) issueCode(t *testing.T, userID int64, expiresAt time.Time) string {
	t.Helper()
	code := "code-for-" + string(rune('a'+userID))
	digest := sha256.Sum256([]byte(code))
	if err := f.store.ReplaceLinkCode(t.Context(), userID, digest[:], expiresAt); err != nil {
		t.Fatal(err)
	}
	return code
}

func startMessage(updateID, fromID int64, chatType, text string) Update {
	return Update{UpdateID: updateID, Message: &Message{
		MessageID: 1, Date: 1, Chat: Chat{ID: fromID, Type: chatType}, From: &User{ID: fromID, FirstName: "Tg", LastName: "User", Username: "tguser"}, Text: text,
	}}
}

func lastText(t *testing.T, calls []apiCall) string {
	t.Helper()
	if len(calls) == 0 {
		t.Fatal("no call made")
	}
	text, _ := calls[len(calls)-1].body["text"].(string)
	return text
}

func TestStartWithACodeLinksTheSendersAccountAndSavesTheOffset(t *testing.T) {
	f := newFixture(t, PollerOptions{InstanceToken: instanceToken})
	code := f.issueCode(t, 3, testNow.Add(time.Minute))
	f.store.links = map[int64]Link{}
	f.poller.handler.users = memoryUsers{3: {ID: 3, Name: "Olga", Role: auth.RoleOwner}}
	f.api.queue(instanceToken, startMessage(40, 777, "private", "/start "+code))

	if _, err := f.pollInstanceBot(t); err != nil {
		t.Fatalf("poll: %v", err)
	}

	link, err := f.store.Link(t.Context(), 3)
	if err != nil || link.Account != (Account{ID: 777, Username: "tguser", Name: "Tg User"}) {
		t.Fatalf("link = %+v, %v", link, err)
	}
	if got := lastText(t, f.api.callsOf("sendMessage")); got != "This Telegram account is now linked to Olga in Faultline." {
		t.Fatalf("reply = %q", got)
	}
	if offset := f.store.polls[instanceBotID].offset; offset != 41 {
		t.Fatalf("saved offset = %d, want 41", offset)
	}
}

func TestStartIsRefusedOutsideTheInstanceBotsPrivateChatOrWithABadCode(t *testing.T) {
	valid := func(f *fixture) string { return f.issueCode(t, 3, testNow.Add(time.Minute)) }
	cases := map[string]struct {
		token     string
		chatType  string
		code      func(f *fixture) string
		wantReply string
	}{
		"a channel bot":   {channelToken, "private", valid, replyNotLinking},
		"a group chat":    {instanceToken, "group", valid, replyPrivateOnly},
		"an expired code": {instanceToken, "private", func(f *fixture) string { return f.issueCode(t, 3, testNow) }, replyInvalidCode},
		"an unknown code": {instanceToken, "private", func(*fixture) string { return "nope" }, replyInvalidCode},
		"no code":         {instanceToken, "private", func(*fixture) string { return "" }, replyNoCode},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, PollerOptions{InstanceToken: instanceToken})
			f.poller.handler.users = memoryUsers{3: {ID: 3, Name: "Olga", Role: auth.RoleOwner}}
			f.api.queue(testCase.token, startMessage(1, 777, testCase.chatType, strings.TrimSpace("/start "+testCase.code(f))))

			poll := f.pollInstanceBot
			if testCase.token == channelToken {
				poll = f.pollChannelBot
			}
			if _, err := poll(t); err != nil {
				t.Fatalf("poll: %v", err)
			}

			if _, err := f.store.Link(t.Context(), 3); err == nil {
				t.Fatal("the account was linked")
			}
			if got := lastText(t, f.api.callsOf("sendMessage")); got != testCase.wantReply {
				t.Fatalf("reply = %q, want %q", got, testCase.wantReply)
			}
		})
	}
}

func callbackUpdate(fromID int64, data string, message *Message) Update {
	return Update{UpdateID: 7, CallbackQuery: &CallbackQuery{ID: "cb-1", From: User{ID: fromID}, Data: data, Message: message}}
}

func issueMessage() *Message {
	link := json.RawMessage(`{"type":"text_link","offset":10,"length":4,"url":"https://faultline.example/shop/issues/100"}`)
	return &Message{MessageID: 55, Date: 1, Chat: Chat{ID: -100, Type: "supergroup"}, Text: "🆕 New issue boom", Entities: []json.RawMessage{link}}
}

func TestResolvePressedByAUserWithAccessResolvesAndEditsTheMessage(t *testing.T) {
	f := newFixture(t, PollerOptions{})
	f.api.queue(channelToken, callbackUpdate(501, f.signer.Sign(channelBotID, issueID, notify.ActionResolve), issueMessage()))

	if _, err := f.pollChannelBot(t); err != nil {
		t.Fatalf("poll: %v", err)
	}

	if status := f.issues.status(issueID); status != issue.StatusResolved {
		t.Fatalf("status = %q, want resolved", status)
	}
	if want := []issue.Actor{{UserID: annID, Source: issue.SourceTelegram}}; !slices.Equal(f.issues.actors, want) {
		t.Fatalf("actors = %+v, want %+v", f.issues.actors, want)
	}
	answers := f.api.callsOf("answerCallbackQuery")
	if len(answers) != 1 || answers[0].body["text"] != "Resolved" || answers[0].body["show_alert"] != false || answers[0].body["callback_query_id"] != "cb-1" {
		t.Fatalf("answers = %+v", answers)
	}
	edits := f.api.callsOf("editMessageText")
	if len(edits) != 1 {
		t.Fatalf("edits = %+v", edits)
	}
	edit := edits[0].body
	if edit["text"] != "🆕 New issue boom\n\n✅ Resolved by Ann" || edit["message_id"] != float64(55) || edit["chat_id"] != float64(-100) {
		t.Fatalf("edit = %+v", edit)
	}
	if entities, _ := json.Marshal(edit["entities"]); !strings.Contains(string(entities), "text_link") {
		t.Fatalf("edit entities = %s, want the original link kept", entities)
	}
	markup, _ := json.Marshal(edit["reply_markup"])
	if !strings.Contains(string(markup), "Unresolve") || strings.Contains(string(markup), "Ignore") {
		t.Fatalf("edit keyboard = %s, want only Unresolve", markup)
	}
}

func TestButtonPressesThatMustBeRefused(t *testing.T) {
	cases := map[string]struct {
		fromID int64
		data   func(f *fixture) string
		want   string
	}{
		"an unlinked Telegram user": {999, func(f *fixture) string { return f.signer.Sign(channelBotID, issueID, notify.ActionResolve) }, answerUnlinked},
		"a user without access":     {502, func(f *fixture) string { return f.signer.Sign(channelBotID, issueID, notify.ActionResolve) }, answerRefused},
		"a deactivated user":        {504, func(f *fixture) string { return f.signer.Sign(channelBotID, issueID, notify.ActionResolve) }, answerRefused},
		"data edited to another issue": {501, func(f *fixture) string {
			return strings.Replace(f.signer.Sign(channelBotID, issueID, notify.ActionResolve), ":100:", ":101:", 1)
		}, answerInvalid},
		"data signed for another bot": {501, func(f *fixture) string { return f.signer.Sign(instanceBotID, issueID, notify.ActionResolve) }, answerInvalid},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, PollerOptions{})
			f.api.queue(channelToken, callbackUpdate(testCase.fromID, testCase.data(f), issueMessage()))

			if _, err := f.pollChannelBot(t); err != nil {
				t.Fatalf("poll: %v", err)
			}

			if status := f.issues.status(issueID); status != issue.StatusUnresolved {
				t.Fatalf("status = %q, want it unchanged", status)
			}
			answers := f.api.callsOf("answerCallbackQuery")
			if len(answers) != 1 || answers[0].body["text"] != testCase.want || answers[0].body["show_alert"] != true {
				t.Fatalf("answers = %+v, want %q as an alert", answers, testCase.want)
			}
			if edits := f.api.callsOf("editMessageText"); len(edits) != 0 {
				t.Fatalf("message edited: %+v", edits)
			}
		})
	}
}

func TestUnresolveReplacesTheEarlierStatusLine(t *testing.T) {
	f := newFixture(t, PollerOptions{})
	f.issues.statuses[issueID] = issue.StatusResolved
	message := issueMessage()
	message.Text += "\n\n✅ Resolved by Bob"
	message.Entities = append(message.Entities, json.RawMessage(`{"type":"bold","offset":20,"length":10}`))
	f.api.queue(channelToken, callbackUpdate(501, f.signer.Sign(channelBotID, issueID, notify.ActionUnresolve), message))

	if _, err := f.pollChannelBot(t); err != nil {
		t.Fatalf("poll: %v", err)
	}

	edit := f.api.callsOf("editMessageText")[0].body
	if edit["text"] != "🆕 New issue boom\n\n↩️ Unresolved by Ann" {
		t.Fatalf("text = %q", edit["text"])
	}
	if entities, _ := json.Marshal(edit["entities"]); strings.Contains(string(entities), "bold") {
		t.Fatalf("entities = %s, want the one inside the old status line dropped", entities)
	}
	if markup, _ := json.Marshal(edit["reply_markup"]); !strings.Contains(string(markup), "Resolve") || !strings.Contains(string(markup), "Ignore") {
		t.Fatalf("keyboard = %s, want Resolve and Ignore back", markup)
	}
}

func TestAPressOnAnInaccessibleMessageStillActsAndAnswers(t *testing.T) {
	f := newFixture(t, PollerOptions{})
	f.api.queue(channelToken, callbackUpdate(501, f.signer.Sign(channelBotID, issueID, notify.ActionIgnore), &Message{MessageID: 55, Chat: Chat{ID: -100}}))

	if _, err := f.pollChannelBot(t); err != nil {
		t.Fatalf("poll: %v", err)
	}

	if status := f.issues.status(issueID); status != issue.StatusIgnored {
		t.Fatalf("status = %q, want ignored", status)
	}
	if answers := f.api.callsOf("answerCallbackQuery"); len(answers) != 1 || answers[0].body["text"] != "Ignored" {
		t.Fatalf("answers = %+v", answers)
	}
	if edits := f.api.callsOf("editMessageText"); len(edits) != 0 {
		t.Fatalf("an inaccessible message was edited: %+v", edits)
	}
}

func TestAnotherInstancesLeaseKeepsThisOneFromPolling(t *testing.T) {
	f := newFixture(t, PollerOptions{})
	if _, held, _ := f.store.AcquirePoll(t.Context(), channelBotID, "other-instance", testNow, testNow.Add(time.Minute)); !held {
		t.Fatal("setup: lease not taken")
	}

	wait, err := f.pollChannelBot(t)

	if err != nil || wait <= 0 {
		t.Fatalf("pollOnce = %v, %v; want a wait and no error", wait, err)
	}
	if calls := f.api.callsOf("getUpdates"); len(calls) != 0 {
		t.Fatalf("getUpdates called %d times while another instance holds the lease", len(calls))
	}
}

func TestAConflictWithAnotherReaderBacksOffAndExplains(t *testing.T) {
	f := newFixture(t, PollerOptions{})
	f.api.failWith["getUpdates"] = "409 Conflict: terminated by other getUpdates request"

	wait, err := f.pollChannelBot(t)

	if wait != conflictDelay || err == nil || !strings.Contains(err.Error(), "another program reads this bot's updates") {
		t.Fatalf("pollOnce = %v, %v", wait, err)
	}
	if strings.Contains(err.Error(), channelToken) {
		t.Fatalf("error %q leaks the bot token", err)
	}
}

func TestRefreshPollsTheInstanceBotAndEveryChannelBotAndLearnsTheUsername(t *testing.T) {
	f := newFixture(t, PollerOptions{InstanceToken: instanceToken, PollTimeout: time.Second})
	f.store.bots = []Bot{{ID: channelBotID, Token: channelToken}}

	f.poller.Refresh(t.Context())
	defer f.poller.stopAll()

	if f.poller.InstanceBotUsername() != "faultline_test_bot" {
		t.Fatalf("username = %q", f.poller.InstanceBotUsername())
	}
	f.poller.mu.Lock()
	running := len(f.poller.running)
	f.poller.mu.Unlock()
	if running != 2 {
		t.Fatalf("running loops = %d, want 2", running)
	}

	f.store.bots = nil
	f.poller.Refresh(t.Context())
	f.poller.mu.Lock()
	_, channelRunning := f.poller.running[channelBotID]
	f.poller.mu.Unlock()
	if channelRunning {
		t.Fatal("the channel bot is still polled after its buttons were turned off")
	}
}

func TestLinkerIssuesAOneTimeCodeAndStoresOnlyItsHash(t *testing.T) {
	f := newFixture(t, PollerOptions{InstanceToken: instanceToken, PollTimeout: time.Second})
	f.poller.Refresh(t.Context())
	defer f.poller.stopAll()
	linker := NewLinker(f.store, f.poller, func() time.Time { return testNow })

	code, err := linker.IssueCode(t.Context(), annID)

	if err != nil {
		t.Fatalf("IssueCode: %v", err)
	}
	if code.DeepLink != "https://t.me/faultline_test_bot?start="+code.Code || len(code.Code) != 22 || !code.ExpiresAt.Equal(testNow.Add(LinkCodeTTL)) {
		t.Fatalf("code = %+v", code)
	}
	if _, plain := f.store.codes[code.Code]; plain {
		t.Fatal("the code itself was stored")
	}
	digest := sha256.Sum256([]byte(code.Code))
	if userID, err := f.store.ConsumeLinkCode(t.Context(), digest[:], testNow); err != nil || userID != annID {
		t.Fatalf("stored hash resolves to %d, %v", userID, err)
	}
}

func TestLinkerRefusesACodeWithoutAnInstanceBot(t *testing.T) {
	f := newFixture(t, PollerOptions{})
	linker := NewLinker(f.store, f.poller, nil)

	if _, err := linker.IssueCode(t.Context(), annID); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("IssueCode error = %v, want ErrUnavailable", err)
	}
	if f.store.codeCalls != 0 {
		t.Fatal("a code was stored")
	}
}

func TestTheStatusLineNeverShowsAnEmail(t *testing.T) {
	f := newFixture(t, PollerOptions{})
	f.poller.handler.users = memoryUsers{annID: {ID: annID, Email: "ann@example.com", Role: auth.RoleOwner}}
	f.api.queue(channelToken, callbackUpdate(501, f.signer.Sign(channelBotID, issueID, notify.ActionResolve), issueMessage()))

	if _, err := f.pollChannelBot(t); err != nil {
		t.Fatalf("poll: %v", err)
	}

	if text := f.api.callsOf("editMessageText")[0].body["text"]; text != "🆕 New issue boom\n\n✅ Resolved by Faultline user #1" {
		t.Fatalf("text = %q", text)
	}
}
