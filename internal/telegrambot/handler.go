package telegrambot

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/auth"
	"github.com/ramilS/faultline/internal/issue"
	"github.com/ramilS/faultline/internal/notify"
)

// Users finds the Faultline account a Telegram user is linked to;
// auth.UserRepository satisfies it.
type Users interface {
	FindByID(ctx context.Context, id int64) (auth.User, error)
}

// Scopes resolves the projects a user may act on; *access.Resolver, the
// dashboard's own resolver, satisfies it.
type Scopes interface {
	ScopeFor(ctx context.Context, user auth.User) (access.Scope, error)
}

// Issues changes an issue's status within a scope; *issue.Service satisfies
// it.
type Issues interface {
	SetStatus(ctx context.Context, scope access.Scope, actor issue.Actor, id int64, status issue.Status) error
}

const (
	replyLinked      = "This Telegram account is now linked to %s in Faultline."
	replyInvalidCode = "This link has expired or was already used. Create a new one in your Faultline profile."
	replyNoCode      = "To link this Telegram account to Faultline, open your Faultline profile and choose Link Telegram."
	replyNotLinking  = "This bot only posts Faultline notifications. To link your Telegram account, use Link Telegram in your Faultline profile."
	replyPrivateOnly = "Open this link in a private chat with the bot."

	answerInvalid  = "This button is no longer valid."
	answerUnlinked = "Link your Telegram account in your Faultline profile to use these buttons."
	answerRefused  = "You cannot change this issue in Faultline."
	answerFailed   = "Faultline could not change the issue. Try again."
)

// Handler acts on one update at a time.
type Handler struct {
	store       Store
	users       Users
	scopes      Scopes
	issues      Issues
	signer      *notify.CallbackSigner
	now         func() time.Time
	reportError func(error)
}

type HandlerOptions struct {
	Now         func() time.Time
	ReportError func(error)
}

func NewHandler(store Store, users Users, scopes Scopes, issues Issues, signer *notify.CallbackSigner, options HandlerOptions) *Handler {
	handler := &Handler{store: store, users: users, scopes: scopes, issues: issues, signer: signer, now: options.Now, reportError: options.ReportError}
	if handler.now == nil {
		handler.now = time.Now
	}
	if handler.reportError == nil {
		handler.reportError = func(error) {}
	}
	return handler
}

// handle takes link codes only when linking is set, which the poller sets for
// the instance bot alone: a channel bot's token is whoever created it in
// @BotFather, and its holder could read a code sent to that bot and link their
// own Telegram account with it.
func (h *Handler) handle(ctx context.Context, bot *botAPI, botID int64, linking bool, update Update) {
	switch {
	case update.CallbackQuery != nil:
		h.handleCallback(ctx, bot, botID, *update.CallbackQuery)
	case update.Message != nil:
		h.handleMessage(ctx, bot, linking, *update.Message)
	}
}

// handleMessage answers /start only, and takes a code only in a private chat:
// a code pasted into a group would link whoever sent it there.
func (h *Handler) handleMessage(ctx context.Context, bot *botAPI, linking bool, message Message) {
	fields := strings.Fields(message.Text)
	if len(fields) == 0 || message.From == nil || message.From.IsBot {
		return
	}
	command, _, _ := strings.Cut(fields[0], "@")
	if command != "/start" {
		return
	}
	reply := replyNoCode
	switch {
	case !linking:
		reply = replyNotLinking
	case message.Chat.Type != "private":
		reply = replyPrivateOnly
	case len(fields) > 1:
		reply = h.link(ctx, *message.From, fields[1])
	}
	if err := bot.sendMessage(ctx, message.Chat.ID, reply); err != nil {
		h.reportError(fmt.Errorf("reply to /start: %w", err))
	}
}

func (h *Handler) link(ctx context.Context, from User, code string) string {
	digest := sha256.Sum256([]byte(code))
	userID, err := h.store.ConsumeLinkCode(ctx, digest[:], h.now())
	if errors.Is(err, ErrInvalidCode) {
		return replyInvalidCode
	}
	if err != nil {
		h.reportError(fmt.Errorf("consume telegram link code: %w", err))
		return answerFailed
	}
	user, err := h.users.FindByID(ctx, userID)
	if err != nil {
		h.reportError(fmt.Errorf("load user %d to link telegram: %w", userID, err))
		return answerFailed
	}
	if !user.IsActive() {
		return replyInvalidCode
	}
	account := Account{ID: from.ID, Username: from.Username, Name: strings.TrimSpace(from.FirstName + " " + from.LastName)}
	if err := h.store.SaveLink(ctx, userID, account); err != nil {
		h.reportError(fmt.Errorf("link telegram account for user %d: %w", userID, err))
		return answerFailed
	}
	return fmt.Sprintf(replyLinked, cmp.Or(user.Name, user.Email))
}

// handleCallback always answers the query, so the pressing client stops
// showing a spinner whatever the outcome.
func (h *Handler) handleCallback(ctx context.Context, bot *botAPI, botID int64, query CallbackQuery) {
	text, alert := h.applyButton(ctx, bot, botID, query)
	if err := bot.answerCallbackQuery(ctx, query.ID, text, alert); err != nil {
		h.reportError(fmt.Errorf("answer callback query: %w", err))
	}
}

func (h *Handler) applyButton(ctx context.Context, bot *botAPI, botID int64, query CallbackQuery) (string, bool) {
	issueID, action, err := h.signer.Verify(botID, query.Data)
	if err != nil {
		return answerInvalid, true
	}
	userID, err := h.store.LinkedUser(ctx, query.From.ID)
	if errors.Is(err, ErrNotLinked) {
		return answerUnlinked, true
	}
	if err != nil {
		h.reportError(fmt.Errorf("find linked user: %w", err))
		return answerFailed, true
	}
	user, err := h.users.FindByID(ctx, userID)
	if errors.Is(err, auth.ErrNotFound) {
		return answerRefused, true
	}
	if err != nil {
		h.reportError(fmt.Errorf("load linked user %d: %w", userID, err))
		return answerFailed, true
	}
	if !user.IsActive() {
		return answerRefused, true
	}
	scope, err := h.scopes.ScopeFor(ctx, user)
	if err != nil {
		h.reportError(fmt.Errorf("resolve scope of user %d: %w", userID, err))
		return answerFailed, true
	}
	status := statusFor(action)
	err = h.issues.SetStatus(ctx, scope, issue.Actor{UserID: user.ID, Source: issue.SourceTelegram}, issueID, status)
	if errors.Is(err, issue.ErrNotFound) {
		return answerRefused, true
	}
	if err != nil {
		h.reportError(fmt.Errorf("set status of issue %d from telegram: %w", issueID, err))
		return answerFailed, true
	}
	if query.Message != nil && query.Message.Date != 0 {
		h.showStatus(ctx, bot, botID, *query.Message, issueID, action, publicName(user))
	}
	return doneAnswer(action), false
}

// showStatus appends who changed the issue to the message and swaps its
// buttons. The message is edited from its own text and entities rather than
// re-rendered, so it keeps the trigger, environment and link it was sent
// with. An earlier status line is replaced, not stacked.
func (h *Handler) showStatus(ctx context.Context, bot *botAPI, botID int64, message Message, issueID int64, action notify.ButtonAction, actor string) {
	text, entities := withoutStatusLine(message.Text, message.Entities)
	text += "\n\n" + statusLine(action, actor)
	keyboard := h.signer.IssueKeyboard(botID, issueID, action == notify.ActionUnresolve)
	err := bot.editMessageText(ctx, message.Chat.ID, message.MessageID, text, entities, keyboard)
	if apiError, ok := errors.AsType[*APIError](err); ok && strings.Contains(apiError.Description, "message is not modified") {
		return
	}
	if err != nil {
		h.reportError(fmt.Errorf("edit telegram message of issue %d: %w", issueID, err))
	}
}

// publicName is how a user is named in a chat that people outside Faultline
// may read: never by email.
func publicName(user auth.User) string {
	if name := strings.TrimSpace(user.Name); name != "" {
		return name
	}
	return fmt.Sprintf("Faultline user #%d", user.ID)
}

func statusFor(action notify.ButtonAction) issue.Status {
	switch action {
	case notify.ActionResolve:
		return issue.StatusResolved
	case notify.ActionIgnore:
		return issue.StatusIgnored
	case notify.ActionUnresolve:
		return issue.StatusUnresolved
	}
	return issue.StatusUnresolved
}

func doneAnswer(action notify.ButtonAction) string {
	switch action {
	case notify.ActionResolve:
		return "Resolved"
	case notify.ActionIgnore:
		return "Ignored"
	case notify.ActionUnresolve:
		return "Unresolved"
	}
	return "Done"
}

var statusPrefixes = []string{"✅ Resolved by ", "🔕 Ignored by ", "↩️ Unresolved by "}

func statusLine(action notify.ButtonAction, actor string) string {
	switch action {
	case notify.ActionResolve:
		return statusPrefixes[0] + actor
	case notify.ActionIgnore:
		return statusPrefixes[1] + actor
	case notify.ActionUnresolve:
		return statusPrefixes[2] + actor
	}
	return actor
}

// withoutStatusLine removes a status line an earlier press appended, and any
// entity that reached into it. Entity offsets count UTF-16 code units.
func withoutStatusLine(text string, entities []json.RawMessage) (string, []json.RawMessage) {
	cut := strings.LastIndex(text, "\n\n")
	if cut < 0 || !hasStatusPrefix(text[cut+2:]) {
		return text, entities
	}
	text = text[:cut]
	limit := len(utf16.Encode([]rune(text)))
	kept := make([]json.RawMessage, 0, len(entities))
	for _, raw := range entities {
		var span struct {
			Offset int `json:"offset"`
			Length int `json:"length"`
		}
		if json.Unmarshal(raw, &span) == nil && span.Offset+span.Length <= limit {
			kept = append(kept, raw)
		}
	}
	return text, kept
}

func hasStatusPrefix(line string) bool {
	for _, prefix := range statusPrefixes {
		if strings.HasPrefix(line, prefix) {
			return true
		}
	}
	return false
}
