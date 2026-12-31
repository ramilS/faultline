package command

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/agent"
	"github.com/ramilS/faultline/internal/apitoken"
	"github.com/ramilS/faultline/internal/artifactauth"
	"github.com/ramilS/faultline/internal/artifactcatalog"
	"github.com/ramilS/faultline/internal/auth"
	"github.com/ramilS/faultline/internal/digestlink"
	"github.com/ramilS/faultline/internal/feedback"
	"github.com/ramilS/faultline/internal/group"
	"github.com/ramilS/faultline/internal/grouping"
	"github.com/ramilS/faultline/internal/inboundfilter"
	"github.com/ramilS/faultline/internal/ingest"
	"github.com/ramilS/faultline/internal/issue"
	nativedebug "github.com/ramilS/faultline/internal/native"
	"github.com/ramilS/faultline/internal/notify"
	"github.com/ramilS/faultline/internal/oauth"
	"github.com/ramilS/faultline/internal/platform/config"
	platformpostgres "github.com/ramilS/faultline/internal/platform/postgres"
	"github.com/ramilS/faultline/internal/proguard"
	"github.com/ramilS/faultline/internal/project"
	"github.com/ramilS/faultline/internal/savedfilter"
	"github.com/ramilS/faultline/internal/scrub"
	"github.com/ramilS/faultline/internal/sentrycli"
	"github.com/ramilS/faultline/internal/sourcemap"
	"github.com/ramilS/faultline/internal/storage"
	storagepostgres "github.com/ramilS/faultline/internal/storage/postgres"
	"github.com/ramilS/faultline/internal/tracker"
)

type databasePool interface {
	storage.HealthChecker
	Close()
}

type runtimeDatabase struct {
	Pool             databasePool
	Users            auth.UserRepository
	Sessions         auth.SessionRepository
	SessionDirectory auth.SessionDirectory
	Identities       auth.IdentityRepository
	OIDCProviders    auth.OIDCProviderRepository
	MFA              auth.MFARepository
	Invites          auth.InviteRepository
	Projects         project.ProjectRepository
	Keys             project.KeyRepository
	Issues           issue.Repository
	Access           access.Repository
	ArtifactTokens   artifactauth.Repository
	APITokens        apitoken.Repository
	Agents           agent.Repository
	SavedFilters     savedfilter.Repository
	OAuth            oauth.Repository
	DigestLinks      digestlink.Repository
	// Feedback reads user feedback; nil in tests that run without it.
	Feedback        feedback.Repository
	ArtifactCatalog artifactcatalog.Repository
	Groups          group.Repository
	SourceMaps      sourcemap.Repository
	Proguard        proguard.Repository
	NativeDebug     nativedebug.Repository
	UploadChunks    sentrycli.ChunkStore
	Releases        sentrycli.ReleaseStore
	IngestKeys      ingest.KeyStore
	EventSink       storage.EventSink
	// ProjectSettings resolves per-project ingestion settings, shared by the
	// ingest handler's non-durable dispatch and the durable feeder's replay so
	// the two paths cannot disagree about a project's setting (see
	// ingest.SettingsLookup). Use settingsLookup, not this field
	// directly, wherever it feeds HandlerOptions or durable.Config: a nil
	// *ProjectSettingsCache's bound Lookup method panics on first call
	// rather than degrading, and tests construct runtimeDatabase without it.
	ProjectSettings *ingest.ProjectSettingsCache
	// Scrubbing reads and writes a project's data-scrubbing configuration.
	Scrubbing scrub.Repository
	// InboundFilters backs the filter editor and InboundFilterDrops stores
	// drop counts. Either may be nil in tests, which then run without them.
	InboundFilters     inboundfilter.Repository
	InboundFilterDrops inboundfilter.DropStore
	// Spikes holds spike protection's counts, spikes and settings; nil in
	// tests runs without spike protection.
	Spikes *storagepostgres.SpikeStore
	// NotificationChannels and NotificationQueue back issue notifications:
	// the dashboard's channel editor and the background delivery worker.
	// Either may be nil in tests, which then run without notifications.
	NotificationChannels notify.ChannelRepository
	NotificationQueue    notify.Queue
	// TrackerIntegrations and TrackerLinks back the issue trackers. Either may be
	// nil in tests, which then run without them.
	TrackerIntegrations tracker.IntegrationRepository
	TrackerLinks        tracker.LinkRepository
	// Telegram backs the bots' updates and users' Telegram links, and
	// TelegramDirectQueue builds the queue of personal messages sent through
	// the instance bot. Either may be nil in tests, which then run without
	// Telegram interactivity.
	Telegram            telegramStore
	TelegramDirectQueue func(token, proxy string) notify.Queue
	// IssueLabeller fills display labels after EventSink commits a batch. It
	// may be nil in tests, which then run without it.
	IssueLabeller *issue.Labeller
	// IssueEventPurges removes the events of deleted issues in the
	// background. It may be nil in tests, which then run without it.
	IssueEventPurges issue.EventPurgeStore
	// GroupingRules is the full CRUD repository backing the dashboard's
	// grouping-rule editor (grouping.NewRuleService). It is a separate handle
	// on the same underlying storage GroupingRuleCache reads through — not a
	// second store — since RuleService needs Create/Update/Move/Delete/
	// ListByProjectSlug, which RuleCache does not expose.
	GroupingRules grouping.RuleRepository
	// GroupingRuleCache is the one process-wide RuleCache instance: Issues'
	// merge invalidates it synchronously on merge commit (see
	// storagepostgres.NewIssueRepository), and it must be this exact instance
	// — not a second one — wherever ingest is wired to resolve grouping rules,
	// or invalidation silently invalidates a cache nothing reads from.
	GroupingRuleCache *grouping.RuleCache
	Retention         retentionChecker
	// PoolStat and NotificationBacklog feed the metrics endpoint. Either may
	// be nil in tests, which then publish no pool or backlog metrics.
	PoolStat            func() *pgxpool.Stat
	NotificationBacklog func(context.Context) (int64, error)
}

func (database *runtimeDatabase) Close() {
	if database != nil && database.Pool != nil {
		database.Pool.Close()
	}
}

// settingsLookup adapts ProjectSettings to ingest.SettingsLookup, resolving
// to a nil lookup when the database has none configured. DispatchEnvelope
// already treats a nil lookup as "fail closed" (see resolveSettings); a
// bound method value taken from a nil *ProjectSettingsCache would instead
// panic the first time it is called, which a test building a partial
// runtimeDatabase would only discover by crashing an ingest request.
func (database *runtimeDatabase) settingsLookup() ingest.SettingsLookup {
	if database.ProjectSettings == nil {
		return nil
	}
	return database.ProjectSettings.Lookup
}

// assembleDatabase wires the Postgres-backed adapters. reportError observes
// failures from best-effort background/post-commit steps that must not fail
// the operation that triggered them: the issue-merge sparkline refresh (see
// storagepostgres.IssueRepositoryOptions.ReportError) and issue labelling.
func assembleDatabase(ctx context.Context, configuration config.DatabaseConfig, reportError func(error)) (*runtimeDatabase, error) {
	pool, err := platformpostgres.Open(ctx, configuration)
	if err != nil {
		return nil, err
	}
	authRepositories := storagepostgres.NewAuthRepository(pool)
	projectRepositories := storagepostgres.NewProjectRepository(pool)
	groupingRules := storagepostgres.NewGroupingRuleRepository(pool)
	ruleCache := grouping.NewRuleCache(groupingRules, time.Now)
	issues := storagepostgres.NewIssueRepositoryWithOptions(pool, storagepostgres.IssueRepositoryOptions{
		Invalidator: ruleCache,
		ReportError: reportError,
	})
	projectSettings := storagepostgres.NewProjectSettingsStore(pool)
	inboundFilters := storagepostgres.NewInboundFilterStore(pool)
	labeller := issue.NewLabeller(storagepostgres.NewIssueLabelStore(pool), issue.LabellerOptions{ReportError: reportError})
	artifactLimits := []storagepostgres.ArtifactStoreOption{
		storagepostgres.WithArtifactQuota(configuration.ArtifactQuotaBytes),
		storagepostgres.WithDebugFileRetention(configuration.DebugFileRetention),
	}
	return &runtimeDatabase{
		Pool:                 pool,
		Users:                authRepositories.Users,
		Sessions:             authRepositories.Sessions,
		SessionDirectory:     authRepositories.SessionDirectory,
		Identities:           authRepositories.Identities,
		OIDCProviders:        storagepostgres.NewOIDCProviderRepository(pool),
		MFA:                  storagepostgres.NewMFARepository(pool),
		Invites:              storagepostgres.NewInviteRepository(pool),
		Projects:             projectRepositories.Projects,
		Keys:                 projectRepositories.Keys,
		Issues:               issues,
		Access:               storagepostgres.NewAccessRepository(pool),
		ArtifactTokens:       storagepostgres.NewArtifactTokenRepository(pool),
		APITokens:            storagepostgres.NewAPITokenRepository(pool),
		Agents:               storagepostgres.NewAgentRepository(pool),
		SavedFilters:         storagepostgres.NewSavedFilterStore(pool),
		OAuth:                storagepostgres.NewOAuthRepository(pool),
		DigestLinks:          storagepostgres.NewDigestLinkRepository(pool),
		Feedback:             storagepostgres.NewFeedbackRepository(pool),
		ArtifactCatalog:      storagepostgres.NewArtifactCatalogRepository(pool),
		Groups:               storagepostgres.NewGroupRepository(pool),
		SourceMaps:           storagepostgres.NewSourceMapRepository(pool, artifactLimits...),
		Proguard:             storagepostgres.NewProguardMappingRepository(pool, artifactLimits...),
		NativeDebug:          storagepostgres.NewNativeDebugFileRepository(pool, artifactLimits...),
		UploadChunks:         storagepostgres.NewUploadChunkStore(pool),
		Releases:             storagepostgres.NewReleaseStore(pool),
		GroupingRules:        groupingRules,
		IngestKeys:           storagepostgres.NewIngestKeyStore(pool),
		EventSink:            storagepostgres.NewEventSinkWithOptions(pool, storagepostgres.EventSinkOptions{AfterCommit: labeller.Offer, ReportError: reportError}),
		IssueLabeller:        labeller,
		IssueEventPurges:     storagepostgres.NewIssueEventPurgeStore(pool),
		GroupingRuleCache:    ruleCache,
		ProjectSettings:      ingest.NewProjectSettingsCache(projectSettings, time.Now),
		Scrubbing:            projectSettings,
		InboundFilters:       inboundFilters,
		InboundFilterDrops:   inboundFilters,
		Spikes:               storagepostgres.NewSpikeStore(pool),
		NotificationChannels: storagepostgres.NewNotificationChannelRepository(pool),
		NotificationQueue:    storagepostgres.NewNotificationQueue(pool),
		TrackerIntegrations:  storagepostgres.NewTrackerIntegrationRepository(pool),
		TrackerLinks:         storagepostgres.NewTrackerLinkRepository(pool),
		Telegram:             storagepostgres.NewTelegramStore(pool),
		TelegramDirectQueue: func(token, proxy string) notify.Queue {
			return storagepostgres.NewTelegramDirectQueue(pool, token, proxy)
		},
		Retention:           storagepostgres.NewRetentionStore(pool),
		PoolStat:            pool.Stat,
		NotificationBacklog: storagepostgres.NewNotificationBacklog(pool).Pending,
	}, nil
}
