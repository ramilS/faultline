package command

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/api"
	"github.com/ramilS/faultline/internal/auth"
	"github.com/ramilS/faultline/internal/notify"
	"github.com/ramilS/faultline/internal/platform/config"
	"github.com/ramilS/faultline/internal/telegrambot"
)

type telegramStore interface {
	telegrambot.Store
	telegrambot.LinkStore
	CallbackKey(ctx context.Context) ([]byte, error)
}

// telegramRuntime is what the rest of the server needs from Telegram
// interactivity: the signer for message buttons, the dashboard's link
// service, and a stop for the pollers. A zero value runs without it.
type telegramRuntime struct {
	signer *notify.CallbackSigner
	linker api.TelegramLinkService
	stop   func()
}

func startTelegram(ctx context.Context, configuration config.Config, database *runtimeDatabase, users auth.UserRepository, scopes *access.Resolver, issues telegrambot.Issues, stderr io.Writer) (telegramRuntime, error) {
	if database.Telegram == nil {
		return telegramRuntime{stop: func() {}}, nil
	}
	key, err := database.Telegram.CallbackKey(ctx)
	if err != nil {
		return telegramRuntime{}, err
	}
	signer, err := notify.NewCallbackSigner(key)
	if err != nil {
		return telegramRuntime{}, err
	}
	report := func(err error) {
		fmt.Fprintf(stderr, "faultline: telegram: %v\n", err)
	}
	handler := telegrambot.NewHandler(database.Telegram, users, scopes, issues, signer, telegrambot.HandlerOptions{ReportError: report})
	poller, err := telegrambot.NewPoller(database.Telegram, handler, telegrambot.PollerOptions{
		InstanceToken:        configuration.Telegram.BotToken,
		InstanceProxy:        configuration.Telegram.Proxy,
		AllowPrivateNetworks: configuration.NotifyAllowPrivate,
		ReportError:          report,
	})
	if err != nil {
		return telegramRuntime{}, err
	}
	pollerCtx, stopPoller := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		poller.Run(pollerCtx)
	}()
	return telegramRuntime{
		signer: signer,
		linker: telegrambot.NewLinker(database.Telegram, poller, time.Now),
		stop: func() {
			stopPoller()
			<-done
		},
	}, nil
}

// reportingQueue reports each personal message dropped for good: unlike a
// channel, a personal message has nowhere to show its last error.
type reportingQueue struct {
	notify.Queue
	report func(error)
}

func (q reportingQueue) Abandon(ctx context.Context, delivery notify.PendingDelivery, message string, at time.Time) error {
	q.report(fmt.Errorf("personal message %d dropped: %s", delivery.ID, message))
	return q.Queue.Abandon(ctx, delivery, message, at)
}
