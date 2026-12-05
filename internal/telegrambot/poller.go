package telegrambot

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/ramilS/faultline/internal/notify"
	"github.com/ramilS/faultline/internal/platform/netguard"
)

const (
	defaultRefreshEvery = 30 * time.Second
	defaultPollTimeout  = 25 * time.Second
	defaultLease        = 90 * time.Second
	minRetryDelay       = 5 * time.Second
	maxRetryDelay       = 2 * time.Minute
	// conflictDelay is the wait after Telegram answers getUpdates with 409:
	// the bot has a webhook or another program is polling it, and neither
	// goes away by asking again at once.
	conflictDelay = time.Minute
)

type PollerOptions struct {
	// InstanceToken and InstanceProxy are the instance bot's, from
	// FAULTLINE_TELEGRAM_BOT_TOKEN and FAULTLINE_TELEGRAM_PROXY. An empty
	// token means no instance bot.
	InstanceToken string
	InstanceProxy string
	// Network must match the notification sender's, so a proxy is
	// reachable here exactly when it is for sending.
	Network netguard.Policy
	// APIBase overrides https://api.telegram.org and Client every Bot API
	// client, for tests.
	APIBase      string
	Client       *http.Client
	RefreshEvery time.Duration
	PollTimeout  time.Duration
	Lease        time.Duration
	Now          func() time.Time
	ReportError  func(error)
}

// Poller reads the updates of the instance bot and of every channel bot with
// buttons, one long-polling loop per bot. Several Faultline instances share
// the work through a lease in the Store, so each bot is polled by one of them
// at a time.
type Poller struct {
	store       Store
	handler     *Handler
	options     PollerOptions
	owner       string
	instanceBot *Bot

	mu          sync.Mutex
	running     map[int64]*runningBot
	botUsername string
	reported    map[int64]string
}

type runningBot struct {
	bot    Bot
	cancel context.CancelFunc
	done   chan struct{}
}

func NewPoller(store Store, handler *Handler, options PollerOptions) (*Poller, error) {
	if options.RefreshEvery <= 0 {
		options.RefreshEvery = defaultRefreshEvery
	}
	if options.PollTimeout <= 0 {
		options.PollTimeout = defaultPollTimeout
	}
	if options.Lease <= 0 {
		options.Lease = defaultLease
	}
	if options.Now == nil {
		options.Now = time.Now
	}
	if options.ReportError == nil {
		options.ReportError = func(error) {}
	}
	if options.APIBase == "" {
		options.APIBase = defaultAPIBase
	}
	owner := make([]byte, 8)
	if _, err := rand.Read(owner); err != nil {
		return nil, fmt.Errorf("telegram poller id: %w", err)
	}
	poller := &Poller{
		store: store, handler: handler, options: options, owner: hex.EncodeToString(owner),
		running: map[int64]*runningBot{}, reported: map[int64]string{},
	}
	if options.InstanceToken != "" {
		id, ok := notify.BotID(options.InstanceToken)
		if !ok {
			return nil, errors.New("telegram instance bot token is malformed")
		}
		poller.instanceBot = &Bot{ID: id, Token: options.InstanceToken, Proxy: options.InstanceProxy}
	}
	return poller, nil
}

// InstanceBot reports whether an instance bot is configured, which personal
// messages need.
func (p *Poller) InstanceBot() bool {
	return p.instanceBot != nil
}

// InstanceBotUsername is the instance bot's @username without the @, once
// getMe has answered; "" until then or without an instance bot.
func (p *Poller) InstanceBotUsername() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.botUsername
}

// Run refreshes the set of bots until ctx ends, then stops every loop.
func (p *Poller) Run(ctx context.Context) {
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			p.stopAll()
			return
		case <-timer.C:
		}
		p.Refresh(ctx)
		timer.Reset(p.options.RefreshEvery)
	}
}

// Refresh starts a loop for each bot that should be polled and is not,
// restarts one whose token or proxy changed, and stops the rest.
func (p *Poller) Refresh(ctx context.Context) {
	wanted, err := p.wantedBots(ctx)
	if err != nil {
		p.options.ReportError(fmt.Errorf("list telegram bots: %w", err))
		return
	}
	p.learnInstanceUsername(ctx)
	p.mu.Lock()
	var stopping []*runningBot
	for id, current := range p.running {
		if bot, ok := wanted[id]; ok && bot == current.bot {
			delete(wanted, id)
			continue
		}
		stopping = append(stopping, current)
		delete(p.running, id)
	}
	p.mu.Unlock()
	// A loop reports its errors under p.mu, so it is waited for unlocked;
	// and before its replacement starts, so one instance never polls a bot
	// twice.
	waitStopped(stopping)
	p.mu.Lock()
	defer p.mu.Unlock()
	for id, bot := range wanted {
		loopCtx, cancel := context.WithCancel(ctx)
		current := &runningBot{bot: bot, cancel: cancel, done: make(chan struct{})}
		p.running[id] = current
		go func() {
			defer close(current.done)
			p.poll(loopCtx, bot)
		}()
	}
}

func waitStopped(stopping []*runningBot) {
	for _, current := range stopping {
		current.cancel()
	}
	for _, current := range stopping {
		<-current.done
	}
}

func (p *Poller) wantedBots(ctx context.Context) (map[int64]Bot, error) {
	bots, err := p.store.ChannelBots(ctx)
	if err != nil {
		return nil, err
	}
	wanted := make(map[int64]Bot, len(bots)+1)
	for _, bot := range bots {
		wanted[bot.ID] = bot
	}
	if p.instanceBot != nil {
		wanted[p.instanceBot.ID] = *p.instanceBot
	}
	return wanted, nil
}

func (p *Poller) learnInstanceUsername(ctx context.Context) {
	if p.instanceBot == nil || p.InstanceBotUsername() != "" {
		return
	}
	api, err := p.api(*p.instanceBot, requestTimeout)
	if err != nil {
		p.report(p.instanceBot.ID, err)
		return
	}
	me, err := api.getMe(ctx)
	if err != nil {
		p.report(p.instanceBot.ID, fmt.Errorf("instance bot: %w", err))
		return
	}
	p.mu.Lock()
	p.botUsername = me.Username
	p.mu.Unlock()
}

func (p *Poller) stopAll() {
	p.mu.Lock()
	stopping := make([]*runningBot, 0, len(p.running))
	for id, current := range p.running {
		stopping = append(stopping, current)
		delete(p.running, id)
	}
	p.mu.Unlock()
	waitStopped(stopping)
}

func (p *Poller) api(bot Bot, timeout time.Duration) (*botAPI, error) {
	client := p.options.Client
	if client == nil {
		var err error
		client, err = notify.TelegramClient(bot.Proxy, p.options.Network, timeout)
		if err != nil {
			return nil, fmt.Errorf("bot %d proxy: %w", bot.ID, err)
		}
	}
	return &botAPI{base: p.options.APIBase, token: bot.Token, client: client}, nil
}

// poll reads bot's updates until ctx ends. The offset is saved after each
// batch is handled, so an update is handled at least once; handling twice
// is harmless, since a status change is idempotent and a link code works
// once.
func (p *Poller) poll(ctx context.Context, bot Bot) {
	api, err := p.api(bot, p.options.PollTimeout+requestTimeout)
	if err != nil {
		p.report(bot.ID, err)
		return
	}
	failures := 0
	for ctx.Err() == nil {
		wait, err := p.pollOnce(ctx, api, bot)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			failures++
			p.report(bot.ID, err)
			wait = max(wait, retryDelay(failures))
		} else {
			failures = 0
			p.recovered(bot.ID)
		}
		if wait > 0 && !sleep(ctx, wait) {
			return
		}
	}
}

// pollOnce handles one getUpdates batch and returns how long to wait before
// the next one.
func (p *Poller) pollOnce(ctx context.Context, api *botAPI, bot Bot) (time.Duration, error) {
	now := p.options.Now()
	offset, held, err := p.store.AcquirePoll(ctx, bot.ID, p.owner, now, now.Add(p.options.Lease))
	if err != nil {
		return 0, fmt.Errorf("bot %d lease: %w", bot.ID, err)
	}
	if !held {
		return p.options.Lease / 3, nil
	}
	updates, err := api.getUpdates(ctx, offset, p.options.PollTimeout)
	if apiError, ok := errors.AsType[*APIError](err); ok && apiError.Code == conflictHTTPCode {
		return conflictDelay, fmt.Errorf("bot %d: %w; another program reads this bot's updates (a webhook or a second getUpdates client), so its buttons and /start do not reach Faultline", bot.ID, err)
	}
	if apiError, ok := errors.AsType[*APIError](err); ok && apiError.RetryAfter > 0 {
		return apiError.RetryAfter, fmt.Errorf("bot %d: %w", bot.ID, err)
	}
	if err != nil {
		return 0, fmt.Errorf("bot %d: %w", bot.ID, err)
	}
	if len(updates) == 0 {
		return 0, nil
	}
	next := offset
	for _, update := range updates {
		p.handler.handle(ctx, api, bot.ID, p.instanceBot != nil && bot.ID == p.instanceBot.ID, update)
		next = max(next, update.UpdateID+1)
	}
	if err := p.store.SaveOffset(ctx, bot.ID, p.owner, next); err != nil {
		return 0, fmt.Errorf("bot %d save offset: %w", bot.ID, err)
	}
	return 0, nil
}

// report passes on a bot's error once, not on every retry of the same
// failure.
func (p *Poller) report(botID int64, err error) {
	p.mu.Lock()
	repeated := p.reported[botID] == err.Error()
	p.reported[botID] = err.Error()
	p.mu.Unlock()
	if !repeated {
		p.options.ReportError(err)
	}
}

func (p *Poller) recovered(botID int64) {
	p.mu.Lock()
	delete(p.reported, botID)
	p.mu.Unlock()
}

func retryDelay(failures int) time.Duration {
	return min(minRetryDelay<<min(failures-1, 5), maxRetryDelay)
}

func sleep(ctx context.Context, wait time.Duration) bool {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
