// Package config loads and validates process configuration from the environment.
package config

import (
	"fmt"
	"math"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ramilS/faultline/internal/platform/netguard"
	"github.com/ramilS/faultline/internal/spike"
)

const (
	defaultAddress            = ":8080"
	defaultMaxConns           = int32(10)
	defaultMinConns           = int32(0)
	defaultMaxConnLifetime    = time.Hour
	defaultMaxConnIdleTime    = 30 * time.Minute
	defaultHealthCheckPeriod  = time.Minute
	defaultSpillDir           = "/var/lib/faultline/spill"
	defaultSpillSegmentBytes  = int64(16 << 20)
	defaultSpillSegmentMaxAge = 2 * time.Second
	defaultSpillFsyncInterval = 50 * time.Millisecond
	defaultSpillMaxBytes      = int64(2 << 30)
	defaultArtifactQuotaBytes = int64(1 << 30)
	// defaultDebugFileRetention keeps 30 mappings and 30 native debug files a
	// project: at a mobile app's ~7MB stored mapping and ~12MB dSYM that is
	// about half of the default quota.
	defaultDebugFileRetention = 30
	defaultEventRetentionDays = 30
	defaultSpanRetentionDays  = 7
	maxRetentionDays          = 3650
)

// DatabaseConfig controls PostgreSQL connectivity and pool lifecycle.
type DatabaseConfig struct {
	URL               string
	MaxConns          int32
	MinConns          int32
	MaxConnLifetime   time.Duration
	MaxConnIdleTime   time.Duration
	HealthCheckPeriod time.Duration
	// ArtifactQuotaBytes caps the stored (compressed) size of the source maps and
	// ProGuard/R8 mappings one project may store. Zero means no cap.
	ArtifactQuotaBytes int64
	// DebugFileRetention is how many of its most recently used ProGuard/R8
	// mappings, and separately native debug files, a project keeps; older ones
	// are deleted as new ones arrive. Zero keeps everything.
	DebugFileRetention int
}

// Validate reports whether database holds the invariants Load already
// enforces on the environment-sourced path. Load is not the only way a
// DatabaseConfig is built — tests and other callers construct one directly —
// so a caller that opens a pool from an arbitrary DatabaseConfig must check
// this itself rather than assume Load already ran. In particular, a
// non-positive HealthCheckPeriod reaches pgxpool's background health-check
// goroutine, where time.NewTicker panics: that panic surfaces asynchronously,
// after pool construction has already returned success, so it must be caught
// here instead.
func (database DatabaseConfig) Validate() error {
	if database.URL == "" {
		return fmt.Errorf("database URL is required")
	}
	if database.MaxConns <= 0 {
		return fmt.Errorf("database max conns must be greater than zero")
	}
	if database.MinConns < 0 {
		return fmt.Errorf("database min conns must not be negative")
	}
	if database.MinConns > database.MaxConns {
		return fmt.Errorf("database min conns must not exceed max conns")
	}
	if database.HealthCheckPeriod <= 0 {
		return fmt.Errorf("database health check period must be greater than zero")
	}
	if database.ArtifactQuotaBytes < 0 {
		return fmt.Errorf("artifact quota must not be negative")
	}
	if database.DebugFileRetention < 0 {
		return fmt.Errorf("debug file retention must not be negative")
	}
	return nil
}

// DurabilityConfig controls the optional pre-ack spill write-ahead log.
type DurabilityConfig struct {
	SpillEnabled       bool
	SpillDir           string
	SpillSegmentBytes  int64
	SpillSegmentMaxAge time.Duration
	SpillFsyncInterval time.Duration
	SpillMaxBytes      int64
}

// SSOConfig controls the OpenID Connect provider configured in the
// environment. It is off unless ClientID is set; when it is set, every
// connection field is required, and the provider's allowlist — AllowedDomains
// for Google, AllowedOrganizations for Zitadel, AllowedDomains or
// AllowedGroups for a generic provider — must be non-empty rather than "admit
// everyone". Providers added through the API need only CallbackURL.
type SSOConfig struct {
	Provider             string
	Slug                 string
	DisplayName          string
	Issuer               string
	ClientID             string
	ClientSecret         string
	RedirectURL          string
	Scopes               []string
	UseUserInfo          bool
	EmailClaim           string
	EmailVerifiedClaim   string
	NameClaim            string
	DomainClaim          string
	GroupsClaim          string
	AllowedDomains       []string
	AllowedOrganizations []string
	AllowedGroups        []string
	LinkByEmail          bool
	// OnlyMembers turns off password sign-in for members; owners keep it as
	// the way in when the identity provider is unreachable.
	OnlyMembers bool
	// CallbackURL is the redirect URI every provider uses:
	// FAULTLINE_OIDC_REDIRECT_URL, or the callback under FAULTLINE_PUBLIC_URL
	// when that is https or loopback. Empty means providers cannot be added
	// through the API.
	CallbackURL string
}

const (
	SSOProviderGoogle  = "google"
	SSOProviderZitadel = "zitadel"
	SSOProviderGeneric = "generic"

	ssoCallbackPath        = "/api/v1/auth/sso/callback"
	defaultGenericSSOSlug  = "oidc"
	defaultGenericSSOLabel = "SSO"
)

// Enabled reports whether an OIDC provider is configured in the environment.
func (c SSOConfig) Enabled() bool { return c.ClientID != "" }

// RetentionConfig is how many days of events and spans TimescaleDB keeps
// before its retention policies drop them.
type RetentionConfig struct {
	EventDays int
	SpanDays  int
}

// MetricsConfig controls the Prometheus endpoint. It is off unless Address is
// set, and served only on that listener, never on the public one. Token, when
// set, is the bearer token a scrape must present.
type MetricsConfig struct {
	Address string
	Token   string
}

func (c MetricsConfig) Enabled() bool { return c.Address != "" }

const minMetricsTokenLength = 16

// Config contains process-level configuration shared during application setup.
type Config struct {
	Address      string
	CookieSecure bool
	// PublicURL is the dashboard's external base URL, used to link to issues
	// from notifications. Empty means notifications carry no link.
	PublicURL string
	// NotifyNetwork is what notification webhooks and Telegram proxies may
	// reach beyond public addresses (FAULTLINE_NOTIFY_ALLOW_PRIVATE,
	// FAULTLINE_NOTIFY_ALLOWED_NETWORKS). Public only by default: the server
	// can reach what an outside caller cannot, so an owner-supplied URL must
	// not open that by default.
	NotifyNetwork   netguard.Policy
	OAuth           OAuthConfig
	Database        DatabaseConfig
	Durability      DurabilityConfig
	Retention       RetentionConfig
	SSO             SSOConfig
	Metrics         MetricsConfig
	Telegram        TelegramConfig
	SpikeProtection spike.Settings
}

// TelegramConfig is the instance bot: the bot Faultline users link their
// Telegram accounts through and receive personal messages from. Proxy, when
// set, carries its Bot API requests like a channel's proxy.
type TelegramConfig struct {
	BotToken string
	Proxy    string
}

func (c TelegramConfig) Enabled() bool { return c.BotToken != "" }

var telegramBotToken = regexp.MustCompile(`^\d{6,}:[A-Za-z0-9_-]{30,}$`)

// Load reads configuration from the environment and rejects invalid values.
func Load() (Config, error) {
	address := os.Getenv("FAULTLINE_ADDR")
	if address == "" {
		address = defaultAddress
	}

	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		return Config{}, fmt.Errorf("DATABASE_URL is required")
	}
	cookieSecure, err := boolValue("FAULTLINE_COOKIE_SECURE", true)
	if err != nil {
		return Config{}, err
	}

	maxConns, err := int32Value("DATABASE_MAX_CONNS", defaultMaxConns)
	if err != nil {
		return Config{}, err
	}
	if maxConns <= 0 {
		return Config{}, fmt.Errorf("DATABASE_MAX_CONNS must be greater than zero")
	}
	minConns, err := int32Value("DATABASE_MIN_CONNS", defaultMinConns)
	if err != nil {
		return Config{}, err
	}
	if minConns < 0 {
		return Config{}, fmt.Errorf("DATABASE_MIN_CONNS must not be negative")
	}
	if minConns > maxConns {
		return Config{}, fmt.Errorf("DATABASE_MIN_CONNS must not exceed DATABASE_MAX_CONNS")
	}

	maxLifetime, err := durationValue("DATABASE_MAX_CONN_LIFETIME", defaultMaxConnLifetime)
	if err != nil {
		return Config{}, err
	}
	maxIdleTime, err := durationValue("DATABASE_MAX_CONN_IDLE_TIME", defaultMaxConnIdleTime)
	if err != nil {
		return Config{}, err
	}
	healthPeriod, err := durationValue("DATABASE_HEALTH_CHECK_PERIOD", defaultHealthCheckPeriod)
	if err != nil {
		return Config{}, err
	}
	if healthPeriod == 0 {
		return Config{}, fmt.Errorf("DATABASE_HEALTH_CHECK_PERIOD must be greater than zero")
	}

	artifactQuota, err := int64Value("FAULTLINE_ARTIFACT_QUOTA_BYTES", defaultArtifactQuotaBytes)
	if err != nil {
		return Config{}, err
	}
	if artifactQuota < 0 {
		return Config{}, fmt.Errorf("FAULTLINE_ARTIFACT_QUOTA_BYTES must not be negative")
	}
	debugFileRetention, err := int64Value("FAULTLINE_DEBUG_FILE_RETENTION", defaultDebugFileRetention)
	if err != nil {
		return Config{}, err
	}
	if debugFileRetention < 0 || debugFileRetention > math.MaxInt32 {
		return Config{}, fmt.Errorf("FAULTLINE_DEBUG_FILE_RETENTION must be between 0 and %d", math.MaxInt32)
	}

	retention, err := loadRetention()
	if err != nil {
		return Config{}, err
	}

	spillEnabled, err := boolValue("FAULTLINE_SPILL_ENABLED", false)
	if err != nil {
		return Config{}, err
	}
	spillDir := os.Getenv("SPILL_DIR")
	if spillDir == "" {
		spillDir = defaultSpillDir
	}
	segmentBytes, err := int64Value("FAULTLINE_SPILL_SEGMENT_BYTES", defaultSpillSegmentBytes)
	if err != nil {
		return Config{}, err
	}
	segmentMaxAge, err := durationValue("FAULTLINE_SPILL_SEGMENT_MAX_AGE", defaultSpillSegmentMaxAge)
	if err != nil {
		return Config{}, err
	}
	fsyncInterval, err := durationValue("FAULTLINE_SPILL_FSYNC_INTERVAL", defaultSpillFsyncInterval)
	if err != nil {
		return Config{}, err
	}
	maxBytes, err := int64Value("FAULTLINE_SPILL_MAX_BYTES", defaultSpillMaxBytes)
	if err != nil {
		return Config{}, err
	}
	if spillEnabled {
		if segmentBytes <= 0 || maxBytes <= 0 || segmentMaxAge <= 0 || fsyncInterval <= 0 {
			return Config{}, fmt.Errorf("spill sizes and intervals must be positive when spill is enabled")
		}
		if maxBytes < segmentBytes {
			return Config{}, fmt.Errorf("FAULTLINE_SPILL_MAX_BYTES must be >= FAULTLINE_SPILL_SEGMENT_BYTES")
		}
	}

	publicURL, err := loadPublicURL()
	if err != nil {
		return Config{}, err
	}
	sso, err := loadSSO(publicURL)
	if err != nil {
		return Config{}, err
	}
	notifyNetwork, err := loadNotifyNetwork()
	if err != nil {
		return Config{}, err
	}
	metrics, err := loadMetrics(address)
	if err != nil {
		return Config{}, err
	}
	telegram, err := loadTelegram()
	if err != nil {
		return Config{}, err
	}
	metadataDocuments, err := boolValue("FAULTLINE_OAUTH_CLIENT_METADATA_DOCUMENTS", true)
	if err != nil {
		return Config{}, err
	}
	spikeProtection, err := loadSpikeProtection()
	if err != nil {
		return Config{}, err
	}

	return Config{
		Address:       address,
		CookieSecure:  cookieSecure,
		PublicURL:     publicURL,
		NotifyNetwork: notifyNetwork,
		OAuth:         oauthFor(publicURL, metadataDocuments),
		Database: DatabaseConfig{
			URL:                databaseURL,
			MaxConns:           maxConns,
			MinConns:           minConns,
			MaxConnLifetime:    maxLifetime,
			MaxConnIdleTime:    maxIdleTime,
			HealthCheckPeriod:  healthPeriod,
			ArtifactQuotaBytes: artifactQuota,
			DebugFileRetention: int(debugFileRetention),
		},
		Durability: DurabilityConfig{
			SpillEnabled:       spillEnabled,
			SpillDir:           spillDir,
			SpillSegmentBytes:  segmentBytes,
			SpillSegmentMaxAge: segmentMaxAge,
			SpillFsyncInterval: fsyncInterval,
			SpillMaxBytes:      maxBytes,
		},
		Retention:       retention,
		SSO:             sso,
		Metrics:         metrics,
		Telegram:        telegram,
		SpikeProtection: spikeProtection,
	}, nil
}

func loadSpikeProtection() (spike.Settings, error) {
	enabled, err := boolValue("FAULTLINE_SPIKE_PROTECTION_ENABLED", true)
	if err != nil {
		return spike.Settings{}, err
	}
	multiplier, err := int64Value("FAULTLINE_SPIKE_PROTECTION_MULTIPLIER", spike.DefaultMultiplier)
	if err != nil {
		return spike.Settings{}, err
	}
	if multiplier < spike.MinMultiplier || multiplier > spike.MaxMultiplier {
		return spike.Settings{}, fmt.Errorf("FAULTLINE_SPIKE_PROTECTION_MULTIPLIER must be between %d and %d", spike.MinMultiplier, spike.MaxMultiplier)
	}
	floor, err := int64Value("FAULTLINE_SPIKE_PROTECTION_FLOOR_PER_HOUR", spike.DefaultFloorPerHour)
	if err != nil {
		return spike.Settings{}, err
	}
	if floor < spike.MinFloorPerHour || floor > spike.MaxFloorPerHour {
		return spike.Settings{}, fmt.Errorf("FAULTLINE_SPIKE_PROTECTION_FLOOR_PER_HOUR must be between %d and %d", spike.MinFloorPerHour, spike.MaxFloorPerHour)
	}
	return spike.Settings{Enabled: enabled, Multiplier: int(multiplier), FloorPerHour: int(floor)}, nil
}

func loadRetention() (RetentionConfig, error) {
	eventDays, err := retentionDays("FAULTLINE_EVENT_RETENTION_DAYS", defaultEventRetentionDays)
	if err != nil {
		return RetentionConfig{}, err
	}
	spanDays, err := retentionDays("FAULTLINE_SPAN_RETENTION_DAYS", defaultSpanRetentionDays)
	if err != nil {
		return RetentionConfig{}, err
	}
	return RetentionConfig{EventDays: eventDays, SpanDays: spanDays}, nil
}

func retentionDays(name string, fallback int64) (int, error) {
	days, err := int64Value(name, fallback)
	if err != nil {
		return 0, err
	}
	if days < 1 || days > maxRetentionDays {
		return 0, fmt.Errorf("%s must be between 1 and %d", name, maxRetentionDays)
	}
	return int(days), nil
}

func loadMetrics(publicAddress string) (MetricsConfig, error) {
	metrics := MetricsConfig{
		Address: strings.TrimSpace(os.Getenv("FAULTLINE_METRICS_ADDR")),
		Token:   strings.TrimSpace(os.Getenv("FAULTLINE_METRICS_TOKEN")),
	}
	if metrics.Address == "" {
		if metrics.Token != "" {
			return MetricsConfig{}, fmt.Errorf("FAULTLINE_METRICS_TOKEN is set but FAULTLINE_METRICS_ADDR is not; metrics are only served on their own address")
		}
		return MetricsConfig{}, nil
	}
	if metrics.Address == publicAddress {
		return MetricsConfig{}, fmt.Errorf("FAULTLINE_METRICS_ADDR must differ from FAULTLINE_ADDR: metrics are never served on the public listener")
	}
	if metrics.Token != "" && len(metrics.Token) < minMetricsTokenLength {
		return MetricsConfig{}, fmt.Errorf("FAULTLINE_METRICS_TOKEN must be at least %d characters", minMetricsTokenLength)
	}
	return metrics, nil
}

// loadTelegram reads the optional instance bot. Whether the proxy's address
// may be reached is decided when it is dialled, as for a channel's proxy.
func loadTelegram() (TelegramConfig, error) {
	telegram := TelegramConfig{
		BotToken: strings.TrimSpace(os.Getenv("FAULTLINE_TELEGRAM_BOT_TOKEN")),
		Proxy:    strings.TrimSpace(os.Getenv("FAULTLINE_TELEGRAM_PROXY")),
	}
	if telegram.BotToken == "" {
		if telegram.Proxy != "" {
			return TelegramConfig{}, fmt.Errorf("FAULTLINE_TELEGRAM_PROXY is set but FAULTLINE_TELEGRAM_BOT_TOKEN is not")
		}
		return TelegramConfig{}, nil
	}
	if !telegramBotToken.MatchString(telegram.BotToken) {
		return TelegramConfig{}, fmt.Errorf("FAULTLINE_TELEGRAM_BOT_TOKEN must look like 123456789:AA... as issued by @BotFather")
	}
	if telegram.Proxy != "" {
		parsed, err := url.Parse(telegram.Proxy)
		if err != nil || !slices.Contains([]string{schemeHTTP, schemeHTTPS, "socks5", "socks5h"}, parsed.Scheme) || parsed.Hostname() == "" {
			return TelegramConfig{}, fmt.Errorf("FAULTLINE_TELEGRAM_PROXY must be an http://, https://, socks5:// or socks5h:// URL with a host")
		}
	}
	return telegram, nil
}

// loadPublicURL reads the optional FAULTLINE_PUBLIC_URL, without a trailing
// slash. It must be an absolute http(s) URL: it is pasted into links people
// click from a chat, so a relative or schemeless value would produce links
// that go nowhere.
func loadPublicURL() (string, error) {
	raw := strings.TrimRight(strings.TrimSpace(os.Getenv("FAULTLINE_PUBLIC_URL")), "/")
	if raw == "" {
		return "", nil
	}
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != schemeHTTPS && parsed.Scheme != schemeHTTP) || parsed.Host == "" {
		return "", fmt.Errorf("FAULTLINE_PUBLIC_URL must be an absolute http or https URL")
	}
	return raw, nil
}

const (
	schemeHTTPS = "https"
	schemeHTTP  = "http"
)

type OAuthConfig struct {
	Issuer                  string
	ClientMetadataDocuments bool
	DisabledReason          string
}

func (c OAuthConfig) Enabled() bool { return c.Issuer != "" }

func oauthFor(publicURL string, metadataDocuments bool) OAuthConfig {
	if publicURL == "" {
		return OAuthConfig{DisabledReason: "FAULTLINE_PUBLIC_URL is not set"}
	}
	parsed, err := url.Parse(publicURL)
	if err != nil {
		return OAuthConfig{DisabledReason: "FAULTLINE_PUBLIC_URL is not a valid URL"}
	}
	if parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.User != nil {
		return OAuthConfig{DisabledReason: "FAULTLINE_PUBLIC_URL has a path, query or credentials; MCP OAuth needs Faultline at the root of its host"}
	}
	if parsed.Scheme != schemeHTTPS && !isLoopbackHost(parsed.Hostname()) {
		return OAuthConfig{DisabledReason: "FAULTLINE_PUBLIC_URL is plain http on a non-loopback host; MCP OAuth needs https"}
	}
	return OAuthConfig{Issuer: parsed.Scheme + "://" + parsed.Host, ClientMetadataDocuments: metadataDocuments}
}

func isLoopbackHost(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

// loadSSO reads optional OIDC settings from the environment. It returns an
// SSOConfig with Enabled() == false when FAULTLINE_OIDC_CLIENT_ID is unset,
// and an error if SSO is configured but any required setting is missing.
func loadSSO(publicURL string) (SSOConfig, error) {
	onlyMembers, err := boolValue("FAULTLINE_SSO_ONLY_MEMBERS", false)
	if err != nil {
		return SSOConfig{}, err
	}
	redirectURL := strings.TrimSpace(os.Getenv("FAULTLINE_OIDC_REDIRECT_URL"))
	if redirectURL != "" {
		if err := requireSecureURL("FAULTLINE_OIDC_REDIRECT_URL", redirectURL); err != nil {
			return SSOConfig{}, err
		}
	}
	base := SSOConfig{OnlyMembers: onlyMembers, RedirectURL: redirectURL, CallbackURL: callbackURL(redirectURL, publicURL)}
	clientID := strings.TrimSpace(os.Getenv("FAULTLINE_OIDC_CLIENT_ID"))
	if clientID == "" {
		return base, nil
	}
	sso := base
	sso.Provider = strings.ToLower(strings.TrimSpace(os.Getenv("FAULTLINE_OIDC_PROVIDER")))
	sso.Issuer = strings.TrimSpace(os.Getenv("FAULTLINE_OIDC_ISSUER"))
	sso.ClientID = clientID
	sso.ClientSecret = os.Getenv("FAULTLINE_OIDC_CLIENT_SECRET")
	for name, value := range map[string]string{
		"FAULTLINE_OIDC_ISSUER":        sso.Issuer,
		"FAULTLINE_OIDC_CLIENT_SECRET": sso.ClientSecret,
		"FAULTLINE_OIDC_REDIRECT_URL":  sso.RedirectURL,
	} {
		if value == "" {
			return SSOConfig{}, fmt.Errorf("%s is required when FAULTLINE_OIDC_CLIENT_ID is set", name)
		}
	}
	if sso.Provider == "" {
		sso.Provider = SSOProviderGoogle
	}
	linkByEmail, err := boolValue("FAULTLINE_OIDC_LINK_BY_EMAIL", true)
	if err != nil {
		return SSOConfig{}, err
	}
	sso.LinkByEmail = linkByEmail
	useUserInfo, err := boolValue("FAULTLINE_OIDC_USERINFO", false)
	if err != nil {
		return SSOConfig{}, err
	}
	sso.UseUserInfo = useUserInfo
	sso.DisplayName = strings.TrimSpace(os.Getenv("FAULTLINE_OIDC_NAME"))
	sso.Slug = strings.ToLower(strings.TrimSpace(os.Getenv("FAULTLINE_OIDC_SLUG")))
	sso.EmailClaim = strings.TrimSpace(os.Getenv("FAULTLINE_OIDC_EMAIL_CLAIM"))
	sso.EmailVerifiedClaim = strings.TrimSpace(os.Getenv("FAULTLINE_OIDC_EMAIL_VERIFIED_CLAIM"))
	sso.NameClaim = strings.TrimSpace(os.Getenv("FAULTLINE_OIDC_NAME_CLAIM"))
	sso.DomainClaim = strings.TrimSpace(os.Getenv("FAULTLINE_OIDC_DOMAIN_CLAIM"))
	sso.GroupsClaim = strings.TrimSpace(os.Getenv("FAULTLINE_OIDC_GROUPS_CLAIM"))
	sso.Scopes = splitList(strings.ReplaceAll(os.Getenv("FAULTLINE_OIDC_SCOPES"), " ", ","), strings.TrimSpace)
	lower := func(value string) string { return strings.ToLower(strings.TrimSpace(value)) }
	switch sso.Provider {
	case SSOProviderGoogle:
		sso.AllowedDomains = splitList(os.Getenv("FAULTLINE_OIDC_ALLOWED_HD"), lower)
	case SSOProviderZitadel:
		sso.AllowedOrganizations = splitList(os.Getenv("FAULTLINE_OIDC_ALLOWED_ORGS"), strings.TrimSpace)
	case SSOProviderGeneric:
		sso.AllowedDomains = splitList(os.Getenv("FAULTLINE_OIDC_ALLOWED_DOMAINS"), lower)
		sso.AllowedGroups = splitList(os.Getenv("FAULTLINE_OIDC_ALLOWED_GROUPS"), strings.TrimSpace)
		if sso.Slug == "" {
			sso.Slug = defaultGenericSSOSlug
		}
		if sso.DisplayName == "" {
			sso.DisplayName = defaultGenericSSOLabel
		}
	}
	if err := sso.requireProviderAllowlist(); err != nil {
		return SSOConfig{}, err
	}
	if err := requireSecureURL("FAULTLINE_OIDC_ISSUER", sso.Issuer); err != nil {
		return SSOConfig{}, err
	}
	return sso, nil
}

// callbackURL picks the redirect URI. A derived one is used only when it is
// https or loopback, the same rule FAULTLINE_OIDC_REDIRECT_URL must meet.
func callbackURL(redirectURL, publicURL string) string {
	if redirectURL != "" {
		return redirectURL
	}
	if publicURL == "" {
		return ""
	}
	derived := publicURL + ssoCallbackPath
	if requireSecureURL("FAULTLINE_PUBLIC_URL", derived) != nil {
		return ""
	}
	return derived
}

func splitList(raw string, clean func(string) string) []string {
	var values []string
	for value := range strings.SplitSeq(raw, ",") {
		if value = clean(value); value != "" {
			values = append(values, value)
		}
	}
	return values
}

func (c SSOConfig) requireProviderAllowlist() error {
	genericOnly := map[string]bool{
		"FAULTLINE_OIDC_SLUG":                 c.Slug != "",
		"FAULTLINE_OIDC_SCOPES":               len(c.Scopes) > 0,
		"FAULTLINE_OIDC_USERINFO":             c.UseUserInfo,
		"FAULTLINE_OIDC_EMAIL_CLAIM":          c.EmailClaim != "",
		"FAULTLINE_OIDC_EMAIL_VERIFIED_CLAIM": c.EmailVerifiedClaim != "",
		"FAULTLINE_OIDC_NAME_CLAIM":           c.NameClaim != "",
		"FAULTLINE_OIDC_DOMAIN_CLAIM":         c.DomainClaim != "",
		"FAULTLINE_OIDC_GROUPS_CLAIM":         c.GroupsClaim != "",
		"FAULTLINE_OIDC_ALLOWED_DOMAINS":      strings.TrimSpace(os.Getenv("FAULTLINE_OIDC_ALLOWED_DOMAINS")) != "",
		"FAULTLINE_OIDC_ALLOWED_GROUPS":       strings.TrimSpace(os.Getenv("FAULTLINE_OIDC_ALLOWED_GROUPS")) != "",
	}
	hd := strings.TrimSpace(os.Getenv("FAULTLINE_OIDC_ALLOWED_HD")) != ""
	orgs := strings.TrimSpace(os.Getenv("FAULTLINE_OIDC_ALLOWED_ORGS")) != ""
	switch c.Provider {
	case SSOProviderGoogle:
		if orgs {
			return fmt.Errorf("FAULTLINE_OIDC_ALLOWED_ORGS applies only to FAULTLINE_OIDC_PROVIDER=zitadel")
		}
		if err := rejectGenericOnly(genericOnly); err != nil {
			return err
		}
		if len(c.AllowedDomains) == 0 {
			return fmt.Errorf("FAULTLINE_OIDC_ALLOWED_HD must list at least one domain when SSO is enabled")
		}
	case SSOProviderZitadel:
		if hd {
			return fmt.Errorf("FAULTLINE_OIDC_ALLOWED_HD applies only to FAULTLINE_OIDC_PROVIDER=google")
		}
		if err := rejectGenericOnly(genericOnly); err != nil {
			return err
		}
		if len(c.AllowedOrganizations) == 0 {
			return fmt.Errorf("FAULTLINE_OIDC_ALLOWED_ORGS must list at least one organization id when FAULTLINE_OIDC_PROVIDER=zitadel")
		}
	case SSOProviderGeneric:
		if hd || orgs {
			return fmt.Errorf("FAULTLINE_OIDC_ALLOWED_HD and FAULTLINE_OIDC_ALLOWED_ORGS do not apply to FAULTLINE_OIDC_PROVIDER=generic; use FAULTLINE_OIDC_ALLOWED_DOMAINS or FAULTLINE_OIDC_ALLOWED_GROUPS")
		}
		if len(c.AllowedDomains) == 0 && len(c.AllowedGroups) == 0 {
			return fmt.Errorf("FAULTLINE_OIDC_ALLOWED_DOMAINS or FAULTLINE_OIDC_ALLOWED_GROUPS must list at least one entry when FAULTLINE_OIDC_PROVIDER=generic")
		}
	default:
		return fmt.Errorf("FAULTLINE_OIDC_PROVIDER must be %q, %q or %q", SSOProviderGoogle, SSOProviderZitadel, SSOProviderGeneric)
	}
	return nil
}

func rejectGenericOnly(set map[string]bool) error {
	names := make([]string, 0, len(set))
	for name, present := range set {
		if present {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return nil
	}
	slices.Sort(names)
	return fmt.Errorf("%s applies only to FAULTLINE_OIDC_PROVIDER=generic", strings.Join(names, ", "))
}

// requireSecureURL rejects a credential-bearing URL that is not https. The
// authorization code and the client secret both travel over these two URLs,
// so plaintext would expose them. Loopback is exempt: an OIDC provider may
// legitimately be reached at http://localhost during development, and Google
// permits loopback redirect URIs for exactly that reason.
func requireSecureURL(name, value string) error {
	parsed, err := url.Parse(value)
	if err != nil {
		return fmt.Errorf("%s is not a valid URL: %w", name, err)
	}
	if parsed.Host == "" {
		return fmt.Errorf("%s must include a host", name)
	}
	if parsed.Scheme == "https" {
		return nil
	}
	host := parsed.Hostname()
	if parsed.Scheme == schemeHTTP && (host == "localhost" || host == "127.0.0.1" || host == "::1") {
		return nil
	}
	return fmt.Errorf("%s must use https (http is permitted only for localhost)", name)
}

func loadNotifyNetwork() (netguard.Policy, error) {
	allowPrivate, err := boolValue("FAULTLINE_NOTIFY_ALLOW_PRIVATE", false)
	if err != nil {
		return netguard.Policy{}, err
	}
	networks, err := netguard.ParseNetworks(os.Getenv("FAULTLINE_NOTIFY_ALLOWED_NETWORKS"))
	if err != nil {
		return netguard.Policy{}, fmt.Errorf("FAULTLINE_NOTIFY_ALLOWED_NETWORKS: %w", err)
	}
	return netguard.Policy{AllowPrivate: allowPrivate, Networks: networks}, nil
}

func boolValue(name string, fallback bool) (bool, error) {
	raw := os.Getenv(name)
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("%s must be a boolean: %w", name, err)
	}
	return value, nil
}

func int32Value(name string, fallback int32) (int32, error) {
	raw := os.Getenv(name)
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.ParseInt(raw, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("%s must be a 32-bit integer: %w", name, err)
	}
	return int32(value), nil
}

func int64Value(name string, fallback int64) (int64, error) {
	raw := os.Getenv(name)
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%s must be a 64-bit integer: %w", name, err)
	}
	return value, nil
}

func durationValue(name string, fallback time.Duration) (time.Duration, error) {
	raw := os.Getenv(name)
	if raw == "" {
		return fallback, nil
	}
	value, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("%s must be a Go duration: %w", name, err)
	}
	if value < 0 {
		return 0, fmt.Errorf("%s must not be negative", name)
	}
	return value, nil
}
