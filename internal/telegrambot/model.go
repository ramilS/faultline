// Package telegrambot receives what people do with Faultline's Telegram bots:
// linking a Telegram account to a Faultline user with /start, and pressing the
// Resolve, Ignore and Unresolve buttons under issue messages.
//
// Updates are read by long polling getUpdates, one loop per distinct bot, so
// it works on a server with no public URL. A bot polled here must not be read
// by anything else: Telegram hands each update to one getUpdates caller and
// refuses getUpdates while a webhook is set.
package telegrambot

import (
	"context"
	"errors"
	"time"
)

var (
	ErrNotLinked   = errors.New("telegram account not linked")
	ErrInvalidCode = errors.New("telegram link code invalid or expired")
)

// Account is the Telegram user a Faultline user linked.
type Account struct {
	ID       int64
	Username string
	Name     string
}

// Link is a Faultline user's linked Telegram account and what it is sent
// personally.
type Link struct {
	Account        Account
	NotifyAssigned bool
	ProjectIDs     []int64
	LinkedAt       time.Time
}

// Bot is a bot whose updates Faultline reads.
type Bot struct {
	ID    int64
	Token string
	Proxy string
}

// Store is what the pollers and the update handler persist.
type Store interface {
	// ChannelBots returns the bot of every enabled Telegram channel with
	// buttons, one entry per bot id, taken from the oldest such channel.
	ChannelBots(ctx context.Context) ([]Bot, error)
	// AcquirePoll takes or renews the lease on botID's updates for owner
	// until until, and returns the next update offset. held is false while
	// another owner's lease runs past now.
	AcquirePoll(ctx context.Context, botID int64, owner string, now, until time.Time) (offset int64, held bool, err error)
	// SaveOffset records the next update offset while owner holds the lease.
	SaveOffset(ctx context.Context, botID int64, owner string, offset int64) error
	// ConsumeLinkCode deletes the code with codeHash and returns its user,
	// or ErrInvalidCode when there is none or it expired before now.
	ConsumeLinkCode(ctx context.Context, codeHash []byte, now time.Time) (int64, error)
	// SaveLink links account to userID, unlinking it from any other user.
	SaveLink(ctx context.Context, userID int64, account Account) error
	// LinkedUser returns the Faultline user telegramUserID is linked to, or
	// ErrNotLinked.
	LinkedUser(ctx context.Context, telegramUserID int64) (int64, error)
}

// LinkStore is what the dashboard's Telegram section persists.
type LinkStore interface {
	// ReplaceLinkCode stores a new code for userID, dropping any older one.
	ReplaceLinkCode(ctx context.Context, userID int64, codeHash []byte, expiresAt time.Time) error
	// Link returns userID's link, or ErrNotLinked.
	Link(ctx context.Context, userID int64) (Link, error)
	Unlink(ctx context.Context, userID int64) error
	// SetPreferences replaces what userID is sent personally, or returns
	// ErrNotLinked.
	SetPreferences(ctx context.Context, userID int64, notifyAssigned bool, projectIDs []int64) error
}
