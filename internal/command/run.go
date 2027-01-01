// Package command assembles and dispatches Polundra's single-binary commands.
package command

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime/debug"
	"time"

	"golang.org/x/term"

	"github.com/ramilS/polundra/internal/access"
	"github.com/ramilS/polundra/internal/agent"
	"github.com/ramilS/polundra/internal/api"
	"github.com/ramilS/polundra/internal/apitoken"
	"github.com/ramilS/polundra/internal/app"
	"github.com/ramilS/polundra/internal/artifactauth"
	"github.com/ramilS/polundra/internal/auth"
	"github.com/ramilS/polundra/internal/digestlink"
	"github.com/ramilS/polundra/internal/durable"
	"github.com/ramilS/polundra/internal/group"
	"github.com/ramilS/polundra/internal/grouping"
	"github.com/ramilS/polundra/internal/inboundfilter"
	"github.com/ramilS/polundra/internal/ingest"
	"github.com/ramilS/polundra/internal/issue"
	"github.com/ramilS/polundra/internal/metrics"
	nativedebug "github.com/ramilS/polundra/internal/native"
	"github.com/ramilS/polundra/internal/notify"
	"github.com/ramilS/polundra/internal/oauth"
	"github.com/ramilS/polundra/internal/pipeline"
	"github.com/ramilS/polundra/internal/platform/config"
	"github.com/ramilS/polundra/internal/platform/httpserver"
	"github.com/ramilS/polundra/internal/platform/memlimit"
	migrate "github.com/ramilS/polundra/internal/platform/migrate"
	"github.com/ramilS/polundra/internal/platform/netguard"
	"github.com/ramilS/polundra/internal/proguard"
	"github.com/ramilS/polundra/internal/project"
	"github.com/ramilS/polundra/internal/savedfilter"
	"github.com/ramilS/polundra/internal/scrub"
	"github.com/ramilS/polundra/internal/sourcemap"
	"github.com/ramilS/polundra/internal/spike"
	"github.com/ramilS/polundra/internal/spill"
	storagepostgres "github.com/ramilS/polundra/internal/storage/postgres"
	"github.com/ramilS/polundra/internal/tracker"
)

// persistenceShutdownTimeout bounds the final pipeline drain during shutdown.
const persistenceShutdownTimeout = 5 * time.Second

// parsedMapCacheBudget caps the resident uncompressed source-map bytes held by
// the read-time symbolication cache.
const parsedMapCacheBudget = 128 << 20

// reportingResolver wraps a source-map resolver so a symbolication failure is
// reported once here and then degrades to an unsymbolicated event, keeping the
// issue read path unaware of transient source-map errors. The exception tree
// itself is still returned on failure: the underlying resolver keeps every
// frame it did manage to map, and a bad map for one frame should not throw
// away symbolication that already succeeded for the rest of the stack.
type reportingResolver struct {
	resolver sourcemap.Resolver
	report   func(error)
}

func (r reportingResolver) Resolve(ctx context.Context, input sourcemap.EventInput) (*sourcemap.Exception, error) {
	exception, err := r.resolver.Resolve(ctx, input)
	if err != nil {
		r.report(fmt.Errorf("symbolicate event: %w", err))
	}
	return exception, nil
}

const inboundFilterDropFlushInterval = 10 * time.Second

// spikeFlushInterval bounds how stale one instance's view of the other
// instances' events is.
const spikeFlushInterval = 10 * time.Second

// feederDrainGrace bounds how long shutdown waits for the feeder to exit on
// its own (DB healthy) before cancelling durable retries to unwedge it.
const feederDrainGrace = 2 * time.Second

type passwordReader func(int) ([]byte, error)

type userCreator interface {
	CreateUser(context.Context, string, string, string, auth.Role) (auth.User, error)
}

// userAdmin is the subset of auth.Administration the CLI's list, deactivate,
// and password commands need. It is deliberately narrower than the concrete
// type for the same reason internal/api/users.go's UserAdminService is: it
// keeps this package from accidentally reaching Create, Rename, or SetRole.
type userAdmin interface {
	List(context.Context) ([]auth.User, error)
	SetDeactivated(ctx context.Context, actorID, id int64, deactivated bool) (auth.User, error)
	SetPassword(ctx context.Context, id int64, password string) error
}

type commandDependencies struct {
	loadConfiguration func() (config.Config, error)
	openDatabase      func(context.Context, config.DatabaseConfig, func(error)) (*runtimeDatabase, error)
	serveHTTP         func(context.Context, string, http.Handler) error
	runMigration      func(string, migrate.Action, io.Writer) error
	applyRetention    func(context.Context, config.Config, io.Writer) error
	newUserCreator    func(auth.UserRepository, auth.SessionRepository) userCreator
	newUserAdmin      func(auth.UserRepository, auth.SessionRepository) userAdmin
	readPassword      passwordReader
	passwordFD        int
}

func defaultDependencies(passwordFD int) commandDependencies {
	return commandDependencies{
		loadConfiguration: config.Load,
		openDatabase:      assembleDatabase,
		serveHTTP:         httpserver.Run,
		runMigration:      migrate.Run,
		applyRetention:    applyRetention,
		newUserCreator: func(users auth.UserRepository, sessions auth.SessionRepository) userCreator {
			return auth.NewService(users, sessions, auth.ServiceOptions{})
		},
		newUserAdmin: func(users auth.UserRepository, sessions auth.SessionRepository) userAdmin {
			return auth.NewAdministration(users, sessions, auth.ServiceOptions{})
		},
		readPassword: term.ReadPassword,
		passwordFD:   passwordFD,
	}
}

// Run dispatches server, migration, and administrator bootstrap modes and
// returns a process exit code. passwordFD is the terminal descriptor used for
// hidden password input in administrator bootstrap mode.
func Run(ctx context.Context, args []string, passwordFD int, stdout, stderr io.Writer) int {
	return run(ctx, args, stdout, stderr, defaultDependencies(passwordFD))
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer, dependencies commandDependencies) int {
	mode, action, userOptions, groupOptions, valid := parseArguments(args)
	if !valid {
		printUsage(stderr)
		return 2
	}

	configuration, err := dependencies.loadConfiguration()
	if err != nil {
		fmt.Fprintf(stderr, "polundra: configuration: %v\n", err)
		return 1
	}

	if mode == "migrate" {
		if err := dependencies.runMigration(configuration.Database.URL, action, stdout); err != nil {
			fmt.Fprintf(stderr, "polundra: %v\n", err)
			return 1
		}
		if action != migrate.Up {
			return 0
		}
		if err := dependencies.applyRetention(ctx, configuration, stdout); err != nil {
			fmt.Fprintf(stderr, "polundra: retention: %v\n", err)
			return 1
		}
		return 0
	}

	reportPersistenceError := func(err error) {
		fmt.Fprintf(stderr, "polundra: persistence: %v\n", err)
	}

	database, err := dependencies.openDatabase(ctx, configuration.Database, reportPersistenceError)
	if err != nil {
		fmt.Fprintf(stderr, "polundra: database: %v\n", err)
		return 1
	}
	defer database.Close()

	switch mode {
	case "user-create":
		return runUserCreate(ctx, userOptions, stdout, stderr, database, dependencies)
	case "user-list":
		return runUserList(ctx, stdout, stderr, database, dependencies)
	case "user-deactivate":
		return runUserDeactivate(ctx, userOptions, stdout, stderr, database, dependencies)
	case "user-password":
		return runUserPassword(ctx, userOptions, stdout, stderr, database, dependencies)
	case "user-mfa-reset":
		return runUserMFAReset(ctx, userOptions, stdout, stderr, database)
	case "group-list":
		return runGroupList(ctx, stdout, stderr, database)
	case "group-create":
		return runGroupCreate(ctx, groupOptions, stdout, stderr, database)
	case "group-delete":
		return runGroupDelete(ctx, groupOptions, stdout, stderr, database)
	case "group-members":
		return runGroupMembers(ctx, groupOptions, stdout, stderr, database)
	case "group-projects":
		return runGroupProjects(ctx, groupOptions, stdout, stderr, database)
	}

	warnRetentionDrift(ctx, database, configuration.Retention, stderr)

	if limit, ok := memlimit.FromCgroup(os.Getenv("GOMEMLIMIT"), os.ReadFile); ok {
		debug.SetMemoryLimit(limit)
		fmt.Fprintf(stderr, "polundra: memory: soft limit %d MiB from the container's limit\n", limit>>20)
	}

	reportAuthError := func(err error) {
		fmt.Fprintf(stderr, "polundra: authentication: %v\n", err)
	}

	// One limiter instance for both sign-in paths: the SSO callback and the
	// password login share the leaky bucket rather than each getting its own
	// allowance per address.
	loginLimiter := auth.NewLoginLimiter(nil)
	reportAudit := func(event string) {
		fmt.Fprintf(stderr, "polundra: audit: %s\n", event)
	}

	ssoDirectory, err := newSSODirectory(ctx, configuration.SSO, database.OIDCProviders, reportAudit)
	if err != nil {
		fmt.Fprintf(stderr, "polundra: sso: %v\n", err)
		return 1
	}
	membersUseSSOOnly, err := ssoRequiredForMembers(ctx, configuration.SSO, ssoDirectory)
	if err != nil {
		fmt.Fprintf(stderr, "polundra: sso: %v\n", err)
		return 1
	}
	authService := auth.NewService(database.Users, database.Sessions, auth.ServiceOptions{
		Identities:        database.Identities,
		ReportError:       reportAuthError,
		MFA:               database.MFA,
		MFALimiter:        loginLimiter,
		Invites:           database.Invites,
		Audit:             reportAudit,
		MembersUseSSOOnly: membersUseSSOOnly,
	})
	var mfaService api.MFAService
	if database.MFA != nil {
		mfaService = auth.NewMFA(database.Users, database.Sessions, database.MFA, auth.ServiceOptions{Audit: reportAudit, MembersUseSSOOnly: membersUseSSOOnly})
	}
	userAdminService := auth.NewAdministration(database.Users, database.Sessions, auth.ServiceOptions{Invites: database.Invites, MembersUseSSOOnly: membersUseSSOOnly, Audit: reportAudit})
	apiTokenService := apitoken.NewService(database.APITokens, apitoken.Options{})
	scopeResolver := access.NewResolver(database.Access)
	projectService := project.NewService(database.Projects, database.Keys)
	artifactService := artifactauth.NewService(database.ArtifactTokens, artifactauth.Options{})
	groupingRuleService := grouping.NewRuleService(database.GroupingRules)
	groupService := group.NewService(database.Groups)

	proguardResolver := proguard.NewResolver(
		database.Proguard,
		sourcemap.NewResolver(database.SourceMaps, sourcemap.NewParsedMapCache(parsedMapCacheBudget)),
	)
	nativeResolver := nativedebug.NewResolver(database.NativeDebug, proguardResolver)
	forgetDebugFile := func(projectID int64, debugID string) {
		proguardResolver.Forget(projectID, debugID)
		nativeResolver.Forget(projectID, debugID)
	}
	symbolicationResolver := reportingResolver{resolver: nativeResolver, report: reportPersistenceError}
	issueService := issue.NewServiceWithOptions(database.Issues, issue.ServiceOptions{
		Resolver:    symbolicationResolver,
		ReportError: reportPersistenceError,
	})
	if database.IssueLabeller != nil {
		labellerCtx, stopLabeller := context.WithCancel(ctx)
		defer stopLabeller()
		go database.IssueLabeller.Run(labellerCtx, symbolicationResolver)
	}
	if database.IssueEventPurges != nil {
		purger := issue.NewEventPurger(database.IssueEventPurges, issue.EventPurgerOptions{
			ReportError: func(err error) {
				fmt.Fprintf(stderr, "polundra: issue deletion: %v\n", err)
			},
		})
		purgerCtx, stopPurger := context.WithCancel(ctx)
		defer stopPurger()
		go purger.Run(purgerCtx)
	}
	reportIngestError := func(err error) {
		fmt.Fprintf(stderr, "polundra: ingestion: %v\n", err)
	}

	var registry *metrics.Registry
	var ingestObserver ingest.Observer
	var observeDelivery func(notify.DeliveryOutcome)
	var observeTask func(tracker.Kind, tracker.Outcome, time.Duration)
	if configuration.Metrics.Enabled() {
		registry = metricsRegistry(database)
		ingestObserver = registry
		observeDelivery = registry.DeliveryObserved
		observeTask = registry.TaskCreated
	}

	// Started before the persistence pipeline so its deferred stop runs after
	// the pipeline's: the feeder's drain at shutdown can still drop events.
	recordDrop := startInboundFilterDropCounter(database.InboundFilterDrops, stderr)
	if recordDrop.stop != nil {
		defer recordDrop.stop()
	}

	spikeGuard := startSpikeGuard(database.Spikes, configuration.SpikeProtection, stderr)
	if spikeGuard.stop != nil {
		defer spikeGuard.stop()
	}

	var persistence *pipeline.Pipeline
	var envelopeHandler *ingest.Handler

	if configuration.Durability.SpillEnabled {
		cfg := configuration.Durability
		dedup := ingest.NewDeduplicator()
		store, err := spill.Open(spill.Options{
			Dir:           cfg.SpillDir,
			SegmentBytes:  cfg.SpillSegmentBytes,
			SegmentMaxAge: cfg.SpillSegmentMaxAge,
			FsyncInterval: cfg.SpillFsyncInterval,
			MaxBytes:      cfg.SpillMaxBytes,
		})
		if err != nil {
			fmt.Fprintf(stderr, "polundra: spill: %v\n", err)
			return 1
		}
		if registry != nil {
			registry.Register(metrics.SpillCollector(store.Stats))
		}

		persistence = pipeline.NewWithOptions(database.EventSink, pipeline.Options{Now: time.Now, ReportError: reportPersistenceError, Durable: true})
		persistence.Start()

		feeder := durable.New(durable.Config{
			Store:            store,
			Dedup:            dedup,
			Dispatch:         persistence.Dispatch,
			DispatchSpans:    persistence.DispatchSpans,
			DispatchFeedback: persistence.DispatchFeedback,
			Flush:            persistence.Flush,
			ReportError:      reportPersistenceError,
			Rules:            database.GroupingRuleCache.Get,
			Settings:         database.settingsLookup(),
			Symbols:          nativeResolver.FunctionNames,
			Drops:            recordDrop.record,
		})
		feederCtx, stopFeeder := context.WithCancel(context.Background())
		feederDone := make(chan struct{})
		go func() {
			defer close(feederDone)
			feeder.Run(feederCtx)
		}()

		defer func() {
			stopFeeder()
			// Let the feeder drain and exit on its own (healthy DB). If it can't within the
			// grace window, the shard workers are wedged retrying a failed DB — cancel those
			// retries so the wedged shard resumes draining, unblocking the feeder's in-flight
			// dispatch so it can exit. The feeder is the sole producer in durable mode, so once
			// it has returned no send can race Stop closing the shard channels.
			select {
			case <-feederDone:
			case <-time.After(feederDrainGrace):
				persistence.CancelRetries()
				<-feederDone // unbounded, but CancelRetries → lifeCtx cancel guarantees the wedged
				// shard's PersistBatch returns (pgx honors ctx cancellation), so the feeder exits
			}
			stopCtx, cancel := context.WithTimeout(context.Background(), persistenceShutdownTimeout)
			defer cancel()
			if err := persistence.Stop(stopCtx); err != nil {
				fmt.Fprintf(stderr, "polundra: persistence shutdown: %v\n", err)
			}
			if err := store.Close(); err != nil {
				fmt.Fprintf(stderr, "polundra: spill close: %v\n", err)
			}
		}()

		// No Rules, Settings or Symbols here: Durable: true makes ServeSentry take its
		// spill branch, which never calls DispatchEnvelope — so a lookup set on
		// this handler would never be read. The feeder wired above (with its
		// own Rules, Settings and Symbols) is what applies grouping rules, the
		// ip-identity gate and data scrubbing in durable mode, once envelopes are replayed out of
		// the spill log.
		envelopeHandler = ingest.NewHandlerWithOptions(ingest.HandlerOptions{
			Store:            database.IngestKeys,
			Now:              time.Now,
			ReportError:      reportIngestError,
			Dispatch:         persistence.Dispatch,
			DispatchSpans:    persistence.DispatchSpans,
			DispatchFeedback: persistence.DispatchFeedback,
			Dedup:            dedup,
			Spiller:          storeSpiller{store},
			Durable:          true,
			Spikes:           spikeGuard.guard,
			Observer:         ingestObserver,
		})
	} else {
		persistence = pipeline.New(database.EventSink, 0, time.Now, reportPersistenceError)
		persistence.Start()
		defer func() {
			stopCtx, cancel := context.WithTimeout(context.Background(), persistenceShutdownTimeout)
			defer cancel()
			if err := persistence.Stop(stopCtx); err != nil {
				fmt.Fprintf(stderr, "polundra: persistence shutdown: %v\n", err)
			}
		}()

		envelopeHandler = ingest.NewHandlerWithOptions(ingest.HandlerOptions{
			Store:            database.IngestKeys,
			Now:              time.Now,
			ReportError:      reportIngestError,
			Dispatch:         persistence.Dispatch,
			DispatchSpans:    persistence.DispatchSpans,
			DispatchFeedback: persistence.DispatchFeedback,
			Rules:            database.GroupingRuleCache.Get,
			Settings:         database.settingsLookup(),
			Symbols:          nativeResolver.FunctionNames,
			Spikes:           spikeGuard.guard,
			Observer:         ingestObserver,
			Drops:            recordDrop.record,
		})
	}

	ssoProviders := api.DirectoryProviders(ssoDirectory)
	ssoHandler := api.NewSSOHandler(ssoProviders, authService, loginLimiter, api.Options{
		CookieSecure: configuration.CookieSecure,
		ReportError:  reportAuthError,
	})
	var ssoAdministration api.SSOProviderAdministration
	if database.OIDCProviders != nil {
		ssoAdministration = ssoDirectory
	}

	scrubService := scrub.NewService(database.Scrubbing)
	var inboundFilterService api.InboundFilterService
	if database.InboundFilters != nil {
		inboundFilterService = inboundfilter.NewService(database.InboundFilters)
	}
	var spikeProtectionService api.SpikeProtectionService
	if database.Spikes != nil {
		spikeProtectionService = spike.NewService(database.Spikes, configuration.SpikeProtection, time.Now)
	}

	telegram, err := startTelegram(ctx, configuration, database, database.Users, scopeResolver, issueService, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "polundra: telegram: %v\n", err)
		return 1
	}
	defer telegram.stop()

	notificationSender := notify.NewSender(notify.SenderOptions{Network: configuration.NotifyNetwork, Buttons: telegram.signer})
	var notificationService api.NotificationService
	if database.NotificationChannels != nil {
		notificationService = notify.NewService(database.NotificationChannels, notificationSender, notify.ServiceOptions{
			PublicURL: configuration.PublicURL,
			Network:   configuration.NotifyNetwork,
		})
	}
	var trackerService api.TrackerService
	if database.TrackerIntegrations != nil && database.TrackerLinks != nil {
		client := netguard.NewClient(netguard.Transport(configuration.NotifyNetwork), tracker.RequestTimeout)
		trackerService = tracker.NewService(database.TrackerIntegrations, database.TrackerLinks, tracker.NewHTTPProvider(client), tracker.Options{
			PublicURL: configuration.PublicURL,
			Network:   configuration.NotifyNetwork,
			ReportFailure: func(err error) {
				fmt.Fprintf(stderr, "polundra: trackers: %v\n", err)
			},
			Observe: observeTask,
		})
	}
	if database.NotificationQueue != nil {
		defer startWorker(notify.NewWorker(database.NotificationQueue, notificationSender, notify.WorkerOptions{
			PublicURL: configuration.PublicURL,
			ReportError: func(err error) {
				fmt.Fprintf(stderr, "polundra: notifications: %v\n", err)
			},
			ObserveDelivery: observeDelivery,
			Log:             database.NotificationChannels,
		}))()
	}
	if database.TelegramDirectQueue != nil {
		reportTelegram := func(err error) {
			fmt.Fprintf(stderr, "polundra: telegram: %v\n", err)
		}
		queue := reportingQueue{Queue: database.TelegramDirectQueue(configuration.Telegram.BotToken, configuration.Telegram.Proxy), report: reportTelegram}
		defer startWorker(notify.NewWorker(queue, notificationSender, notify.WorkerOptions{
			PublicURL:   configuration.PublicURL,
			ReportError: reportTelegram,
		}))()
	}

	var oauthService api.OAuthService
	switch {
	case !configuration.OAuth.Enabled():
		fmt.Fprintf(stderr, "polundra: mcp oauth is off: %s\n", configuration.OAuth.DisabledReason)
	case database.OAuth != nil:
		oauthService = oauth.NewService(database.OAuth, oauth.Options{
			Issuer:                   configuration.OAuth.Issuer,
			WithoutMetadataDocuments: !configuration.OAuth.ClientMetadataDocuments,
			ReportError: func(err error) {
				fmt.Fprintf(stderr, "polundra: mcp oauth: %v\n", err)
			},
		})
	}

	var digestLinkService api.DigestLinkService
	if database.DigestLinks != nil {
		digestLinkService = digestlink.NewService(database.DigestLinks, digestlink.Options{})
	}

	handler := app.New(app.Dependencies{
		Database:                   database.Pool,
		AuthService:                authService,
		UserAdminService:           userAdminService,
		InviteAdminService:         userAdminService,
		InviteAcceptService:        authService,
		AccountSessionService:      auth.NewAccountSessions(database.SessionDirectory, nil),
		MFAService:                 mfaService,
		APITokenService:            apiTokenService,
		AgentService:               agent.NewService(database.Agents, apiTokenService, reportAudit),
		OAuthService:               oauthService,
		ProjectService:             projectService,
		ArtifactService:            artifactService,
		ArtifactCatalog:            database.ArtifactCatalog,
		ForgetDebugFile:            forgetDebugFile,
		SourceMaps:                 database.SourceMaps,
		ProguardMappings:           database.Proguard,
		NativeDebugFiles:           database.NativeDebug,
		UploadChunks:               database.UploadChunks,
		Releases:                   database.Releases,
		IssueService:               issueService,
		DigestLinkService:          digestLinkService,
		Feedback:                   database.Feedback,
		PublicURL:                  configuration.PublicURL,
		GroupingRuleService:        groupingRuleService,
		DataScrubbingService:       scrubService,
		GlobalDataScrubbingService: scrubService,
		InboundFilterService:       inboundFilterService,
		SpikeProtectionService:     spikeProtectionService,
		SavedFilterService:         savedfilter.NewService(database.SavedFilters),
		NotificationService:        notificationService,
		TrackerService:             trackerService,
		TelegramLinkService:        telegram.linker,
		GroupService:               groupService,
		EnvelopeHandler:            http.HandlerFunc(envelopeHandler.ServeSentry),
		StoreHandler:               http.HandlerFunc(envelopeHandler.ServeStore),
		SecurityHandler:            http.HandlerFunc(envelopeHandler.ServeSecurity),
		IngestOriginGate:           envelopeHandler.RefusesOrigin,
		LoginLimiter:               loginLimiter,
		ScopeResolver:              scopeResolver,
		SSOHandler:                 ssoHandler,
		SSOProviders:               ssoProviders,
		SSOProviderAdministration:  ssoAdministration,
		MembersUseSSOOnly:          membersUseSSOOnly,
		CookieSecure:               configuration.CookieSecure,
		ReportError:                reportAuthError,
		Audit:                      reportAudit,
	})
	var metricsHandler http.Handler
	if registry != nil {
		metricsHandler = registry.Handler(metrics.HandlerOptions{
			Token: configuration.Metrics.Token,
			ReportError: func(err error) {
				fmt.Fprintf(stderr, "polundra: metrics: %v\n", err)
			},
		})
	}
	return serve(ctx, dependencies.serveHTTP, configuration, handler, metricsHandler, stderr)
}

func metricsRegistry(database *runtimeDatabase) *metrics.Registry {
	registry := metrics.New()
	if database.PoolStat != nil {
		registry.Register(metrics.PoolCollector(database.PoolStat))
	}
	if database.NotificationBacklog != nil {
		registry.Register(metrics.NotificationBacklogCollector(database.NotificationBacklog))
	}
	return registry
}

func serve(ctx context.Context, serveHTTP func(context.Context, string, http.Handler) error, configuration config.Config, handler, metricsHandler http.Handler, stderr io.Writer) int {
	serveCtx, stopServing := context.WithCancel(ctx)
	defer stopServing()

	metricsDone := make(chan error, 1)
	if metricsHandler == nil {
		metricsDone <- nil
	} else {
		go func() {
			err := serveHTTP(serveCtx, configuration.Metrics.Address, metricsHandler)
			if err != nil {
				stopServing()
			}
			metricsDone <- err
		}()
	}

	exitCode := 0
	if err := serveHTTP(serveCtx, configuration.Address, handler); err != nil {
		fmt.Fprintf(stderr, "polundra: server: %v\n", err)
		exitCode = 1
	}
	stopServing()
	if err := <-metricsDone; err != nil {
		fmt.Fprintf(stderr, "polundra: metrics server: %v\n", err)
		exitCode = 1
	}
	return exitCode
}

// storeSpiller adapts *spill.Store to ingest.Spiller, keeping internal/spill
// free of an ingest import.
type storeSpiller struct{ store *spill.Store }

func (s storeSpiller) Append(projectID int64, receivedAt time.Time, envelope []byte) error {
	return s.store.Append(spill.Record{ProjectID: projectID, ReceivedAt: receivedAt, Payload: envelope})
}

func parseArguments(args []string) (string, migrate.Action, userOptions, groupOptions, bool) {
	if len(args) == 0 {
		return "server", "", userOptions{}, groupOptions{}, true
	}
	if args[0] == "user" {
		mode, options, valid := ParseUserArguments(args[1:])
		return mode, "", options, groupOptions{}, valid
	}
	if args[0] == "group" {
		mode, options, valid := ParseGroupArguments(args[1:])
		return mode, "", userOptions{}, options, valid
	}
	if len(args) != 2 || args[0] != "migrate" {
		return "", "", userOptions{}, groupOptions{}, false
	}
	action := migrate.Action(args[1])
	switch action {
	case migrate.Up, migrate.Down, migrate.Version:
		return "migrate", action, userOptions{}, groupOptions{}, true
	default:
		return "", "", userOptions{}, groupOptions{}, false
	}
}

func printUsage(output io.Writer) {
	fmt.Fprintln(output, "usage: polundra [migrate up|down|version]")
	fmt.Fprintln(output, "usage: polundra user create --email <email> --name <name>")
	fmt.Fprintln(output, "       polundra user list")
	fmt.Fprintln(output, "       polundra user deactivate --email <email>")
	fmt.Fprintln(output, "       polundra user password --email <email>")
	fmt.Fprintln(output, "       polundra user mfa-reset --email <email>")
	fmt.Fprintln(output, "       polundra group create --name <name>")
	fmt.Fprintln(output, "       polundra group list")
	fmt.Fprintln(output, "       polundra group delete --name <name>")
	fmt.Fprintln(output, "       polundra group members --name <name> (--add|--remove) <email>")
	fmt.Fprintln(output, "       polundra group projects --name <name> (--add|--remove) <project slug>")
}

// startWorker runs worker in the background and returns its stop. A send
// cut off by the stop is retried by whichever instance claims it once its
// lease expires, so stopping does not wait for in-flight sends.
func startWorker(worker *notify.Worker) func() {
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		worker.Run(ctx)
	}()
	return func() {
		stop()
		<-done
	}
}

type runningSpikeGuard struct {
	guard *spike.Guard
	stop  func()
}

func startSpikeGuard(store *storagepostgres.SpikeStore, defaults spike.Settings, stderr io.Writer) runningSpikeGuard {
	if store == nil {
		return runningSpikeGuard{}
	}
	guard := spike.NewGuard(defaults, time.Now)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		guard.Run(ctx, store, spikeFlushInterval, persistenceShutdownTimeout, func(err error) {
			fmt.Fprintf(stderr, "polundra: spike protection: %v\n", err)
		})
	}()
	return runningSpikeGuard{guard: guard, stop: func() {
		cancel()
		<-done
	}}
}

type inboundFilterDropCounter struct {
	record ingest.DropRecorder
	stop   func()
}

func startInboundFilterDropCounter(store inboundfilter.DropStore, stderr io.Writer) inboundFilterDropCounter {
	if store == nil {
		return inboundFilterDropCounter{}
	}
	counter := inboundfilter.NewDropCounter(time.Now)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		counter.Run(ctx, store, inboundFilterDropFlushInterval, persistenceShutdownTimeout, func(err error) {
			fmt.Fprintf(stderr, "polundra: inbound filters: %v\n", err)
		})
	}()
	return inboundFilterDropCounter{record: counter.Record, stop: func() {
		cancel()
		<-done
	}}
}
