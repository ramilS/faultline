package telegrambot

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"time"
)

const (
	// LinkCodeTTL is how long a link code works. It travels in a URL the
	// user opens at once, so it need not last long.
	LinkCodeTTL   = 10 * time.Minute
	linkCodeBytes = 16
	// MaxSubscriptions bounds the projects one user is sent new issues of.
	MaxSubscriptions = 100
)

var (
	// ErrUnavailable reports a link request on a server without an instance
	// bot, the only bot that takes link codes.
	ErrUnavailable          = errors.New("telegram linking is not available")
	ErrTooManySubscriptions = errors.New("too many telegram subscriptions")
)

// BotDirectory describes the instance bot; *Poller satisfies it.
type BotDirectory interface {
	InstanceBot() bool
	InstanceBotUsername() string
}

// Status is the dashboard's view of a user's Telegram link.
type Status struct {
	// Available is whether an instance bot is configured, through which
	// accounts are linked and personal messages sent.
	Available   bool
	BotUsername string
	Link        *Link
}

// Code is a one-time link code and the deep link that sends it to the
// instance bot; DeepLink is "" when the instance bot's username is unknown.
type Code struct {
	Code        string
	DeepLink    string
	BotUsername string
	ExpiresAt   time.Time
}

// Linker serves a user's own Telegram link from the dashboard.
type Linker struct {
	store LinkStore
	bots  BotDirectory
	now   func() time.Time
}

func NewLinker(store LinkStore, bots BotDirectory, now func() time.Time) *Linker {
	if now == nil {
		now = time.Now
	}
	return &Linker{store: store, bots: bots, now: now}
}

func (l *Linker) Status(ctx context.Context, userID int64) (Status, error) {
	status := Status{Available: l.bots.InstanceBot(), BotUsername: l.bots.InstanceBotUsername()}
	link, err := l.store.Link(ctx, userID)
	switch {
	case errors.Is(err, ErrNotLinked):
	case err != nil:
		return Status{}, fmt.Errorf("load telegram link: %w", err)
	default:
		status.Link = &link
	}
	return status, nil
}

// IssueCode replaces the user's pending code with a new one. Only its hash
// is stored, so a database reader cannot link their own Telegram account to
// someone else's Faultline user.
func (l *Linker) IssueCode(ctx context.Context, userID int64) (Code, error) {
	if !l.bots.InstanceBot() {
		return Code{}, ErrUnavailable
	}
	raw := make([]byte, linkCodeBytes)
	if _, err := rand.Read(raw); err != nil {
		return Code{}, fmt.Errorf("generate telegram link code: %w", err)
	}
	code := base64.RawURLEncoding.EncodeToString(raw)
	digest := sha256.Sum256([]byte(code))
	expiresAt := l.now().Add(LinkCodeTTL)
	if err := l.store.ReplaceLinkCode(ctx, userID, digest[:], expiresAt); err != nil {
		return Code{}, fmt.Errorf("store telegram link code: %w", err)
	}
	issued := Code{Code: code, BotUsername: l.bots.InstanceBotUsername(), ExpiresAt: expiresAt}
	if issued.BotUsername != "" {
		issued.DeepLink = "https://t.me/" + url.PathEscape(issued.BotUsername) + "?start=" + code
	}
	return issued, nil
}

func (l *Linker) Unlink(ctx context.Context, userID int64) error {
	if err := l.store.Unlink(ctx, userID); err != nil {
		return fmt.Errorf("unlink telegram: %w", err)
	}
	return nil
}

// SetPreferences replaces what the user is sent personally. The caller has
// checked that projectIDs are within the user's scope; delivery checks it
// again, since access can be taken away later.
func (l *Linker) SetPreferences(ctx context.Context, userID int64, notifyAssigned bool, projectIDs []int64) error {
	if len(projectIDs) > MaxSubscriptions {
		return fmt.Errorf("at most %d projects: %w", MaxSubscriptions, ErrTooManySubscriptions)
	}
	if err := l.store.SetPreferences(ctx, userID, notifyAssigned, projectIDs); err != nil {
		return fmt.Errorf("set telegram preferences: %w", err)
	}
	return nil
}
