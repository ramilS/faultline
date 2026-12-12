package config

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ramilS/faultline/internal/spike"
)

func TestLoadUsesDatabaseDefaults(t *testing.T) {
	clearEnvironment(t)
	t.Setenv("DATABASE_URL", "postgres://faultline:secret@localhost/faultline")

	got, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if got.Address != ":8080" {
		t.Fatalf("Address = %q, want :8080", got.Address)
	}
	want := DatabaseConfig{
		URL:                "postgres://faultline:secret@localhost/faultline",
		MaxConns:           10,
		MinConns:           0,
		MaxConnLifetime:    time.Hour,
		MaxConnIdleTime:    30 * time.Minute,
		HealthCheckPeriod:  time.Minute,
		ArtifactQuotaBytes: 1 << 30,
		DebugFileRetention: 30,
	}
	if got.Database != want {
		t.Fatalf("Database = %#v, want %#v", got.Database, want)
	}
}

func TestLoadUsesConfiguredValues(t *testing.T) {
	clearEnvironment(t)
	t.Setenv("FAULTLINE_ADDR", "127.0.0.1:9090")
	t.Setenv("DATABASE_URL", "postgres://db/faultline")
	t.Setenv("DATABASE_MAX_CONNS", "24")
	t.Setenv("DATABASE_MIN_CONNS", "3")
	t.Setenv("DATABASE_MAX_CONN_LIFETIME", "45m")
	t.Setenv("DATABASE_MAX_CONN_IDLE_TIME", "10m")
	t.Setenv("DATABASE_HEALTH_CHECK_PERIOD", "15s")

	got, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if got.Address != "127.0.0.1:9090" {
		t.Fatalf("Address = %q", got.Address)
	}
	if got.Database.MaxConns != 24 || got.Database.MinConns != 3 {
		t.Fatalf("connection bounds = %d/%d", got.Database.MinConns, got.Database.MaxConns)
	}
	if got.Database.MaxConnLifetime != 45*time.Minute || got.Database.MaxConnIdleTime != 10*time.Minute || got.Database.HealthCheckPeriod != 15*time.Second {
		t.Fatalf("durations = %#v", got.Database)
	}
}

func TestLoadCookieSecureDefaultsToTrue(t *testing.T) {
	clearEnvironment(t)
	t.Setenv("DATABASE_URL", "postgres://db/faultline")

	got, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if !got.CookieSecure {
		t.Fatal("CookieSecure = false, want true")
	}
}

func TestLoadCookieSecureUsesExplicitBoolean(t *testing.T) {
	for _, value := range []string{"true", "false"} {
		t.Run(value, func(t *testing.T) {
			clearEnvironment(t)
			t.Setenv("DATABASE_URL", "postgres://db/faultline")
			t.Setenv("FAULTLINE_COOKIE_SECURE", value)

			got, err := Load()
			if err != nil {
				t.Fatalf("Load() error = %v", err)
			}
			want := value == "true"
			if got.CookieSecure != want {
				t.Fatalf("CookieSecure = %v, want %v", got.CookieSecure, want)
			}
		})
	}
}

func TestLoadCookieSecureRejectsInvalidBoolean(t *testing.T) {
	clearEnvironment(t)
	t.Setenv("DATABASE_URL", "postgres://db/faultline")
	t.Setenv("FAULTLINE_COOKIE_SECURE", "yes")

	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "FAULTLINE_COOKIE_SECURE must be a boolean") {
		t.Fatalf("Load() error = %v", err)
	}
}

func TestLoadRejectsInvalidDatabaseConfiguration(t *testing.T) {
	tests := []struct {
		name    string
		key     string
		value   string
		wantErr string
	}{
		{name: "missing URL", wantErr: "DATABASE_URL is required"},
		{name: "bad maximum", key: "DATABASE_MAX_CONNS", value: "many", wantErr: "DATABASE_MAX_CONNS"},
		{name: "non-positive maximum", key: "DATABASE_MAX_CONNS", value: "0", wantErr: "must be greater than zero"},
		{name: "negative minimum", key: "DATABASE_MIN_CONNS", value: "-1", wantErr: "must not be negative"},
		{name: "bad lifetime", key: "DATABASE_MAX_CONN_LIFETIME", value: "later", wantErr: "DATABASE_MAX_CONN_LIFETIME"},
		{name: "bad idle time", key: "DATABASE_MAX_CONN_IDLE_TIME", value: "later", wantErr: "DATABASE_MAX_CONN_IDLE_TIME"},
		{name: "bad health period", key: "DATABASE_HEALTH_CHECK_PERIOD", value: "later", wantErr: "DATABASE_HEALTH_CHECK_PERIOD"},
		{name: "zero health period", key: "DATABASE_HEALTH_CHECK_PERIOD", value: "0s", wantErr: "must be greater than zero"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clearEnvironment(t)
			if tt.name != "missing URL" {
				t.Setenv("DATABASE_URL", "postgres://db/faultline")
			}
			if tt.key != "" {
				t.Setenv(tt.key, tt.value)
			}

			_, err := Load()
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("Load() error = %v, want substring %q", err, tt.wantErr)
			}
		})
	}
}

func TestLoadRejectsMinimumAboveMaximum(t *testing.T) {
	clearEnvironment(t)
	t.Setenv("DATABASE_URL", "postgres://db/faultline")
	t.Setenv("DATABASE_MAX_CONNS", "2")
	t.Setenv("DATABASE_MIN_CONNS", "3")

	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "must not exceed") {
		t.Fatalf("Load() error = %v", err)
	}
}

func TestLoadDurabilityDefaults(t *testing.T) {
	clearEnvironment(t)
	t.Setenv("DATABASE_URL", "postgres://x")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	d := cfg.Durability
	if d.SpillEnabled {
		t.Fatal("spill should default to disabled")
	}
	if d.SpillDir != "/var/lib/faultline/spill" || d.SpillSegmentBytes != 16777216 ||
		d.SpillSegmentMaxAge != 2*time.Second || d.SpillFsyncInterval != 50*time.Millisecond ||
		d.SpillMaxBytes != 2147483648 {
		t.Fatalf("unexpected durability defaults: %+v", d)
	}
}

func TestLoadDurabilityFromEnv(t *testing.T) {
	clearEnvironment(t)
	t.Setenv("DATABASE_URL", "postgres://x")
	t.Setenv("FAULTLINE_SPILL_ENABLED", "true")
	t.Setenv("FAULTLINE_SPILL_SEGMENT_MAX_AGE", "5s")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Durability.SpillEnabled || cfg.Durability.SpillSegmentMaxAge != 5*time.Second {
		t.Fatalf("env not applied: %+v", cfg.Durability)
	}
}

func TestLoadSSODisabledByDefault(t *testing.T) {
	clearEnvironment(t)
	t.Setenv("DATABASE_URL", "postgres://localhost/faultline")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.SSO.Enabled() {
		t.Fatal("SSO must be disabled when FAULTLINE_OIDC_CLIENT_ID is unset")
	}
}

func TestLoadSSORejectsEmptyDomainAllowlist(t *testing.T) {
	clearEnvironment(t)
	t.Setenv("DATABASE_URL", "postgres://localhost/faultline")
	t.Setenv("FAULTLINE_OIDC_CLIENT_ID", "client")
	t.Setenv("FAULTLINE_OIDC_CLIENT_SECRET", "secret")
	t.Setenv("FAULTLINE_OIDC_ISSUER", "https://accounts.google.com")
	t.Setenv("FAULTLINE_OIDC_REDIRECT_URL", "https://faultline.example/api/v1/auth/sso/callback")
	t.Setenv("FAULTLINE_OIDC_ALLOWED_HD", "")

	if _, err := Load(); err == nil {
		t.Fatal("Load() must fail when SSO is configured with no allowed domain")
	}
}

func TestLoadSSONormalizesDomains(t *testing.T) {
	clearEnvironment(t)
	t.Setenv("DATABASE_URL", "postgres://localhost/faultline")
	t.Setenv("FAULTLINE_OIDC_CLIENT_ID", "client")
	t.Setenv("FAULTLINE_OIDC_CLIENT_SECRET", "secret")
	t.Setenv("FAULTLINE_OIDC_ISSUER", "https://accounts.google.com")
	t.Setenv("FAULTLINE_OIDC_REDIRECT_URL", "https://faultline.example/api/v1/auth/sso/callback")
	t.Setenv("FAULTLINE_OIDC_ALLOWED_HD", " Example.COM , second.example ")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	want := []string{"example.com", "second.example"}
	if !slices.Equal(cfg.SSO.AllowedDomains, want) {
		t.Fatalf("AllowedDomains = %v, want %v", cfg.SSO.AllowedDomains, want)
	}
}

func TestLoadSSOOnlyMembers(t *testing.T) {
	cases := map[string]struct {
		clientID string
		value    string
		want     bool
		wantErr  bool
	}{
		"on with sso":                          {clientID: "client", value: "true", want: true},
		"off by default":                       {clientID: "client"},
		"read without an environment provider": {value: "true", want: true},
		"not a boolean":                        {clientID: "client", value: "members", wantErr: true},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			clearEnvironment(t)
			t.Setenv("DATABASE_URL", "postgres://localhost/faultline")
			t.Setenv("FAULTLINE_SSO_ONLY_MEMBERS", testCase.value)
			if testCase.clientID != "" {
				t.Setenv("FAULTLINE_OIDC_CLIENT_ID", testCase.clientID)
				t.Setenv("FAULTLINE_OIDC_CLIENT_SECRET", "secret")
				t.Setenv("FAULTLINE_OIDC_ISSUER", "https://accounts.google.com")
				t.Setenv("FAULTLINE_OIDC_REDIRECT_URL", "https://faultline.example/api/v1/auth/sso/callback")
				t.Setenv("FAULTLINE_OIDC_ALLOWED_HD", "example.com")
			}

			cfg, err := Load()
			if (err != nil) != testCase.wantErr {
				t.Fatalf("Load() error = %v, wantErr %v", err, testCase.wantErr)
			}
			if cfg.SSO.OnlyMembers != testCase.want {
				t.Fatalf("OnlyMembers = %v, want %v", cfg.SSO.OnlyMembers, testCase.want)
			}
		})
	}
}

func TestLoadGenericSSO(t *testing.T) {
	base := map[string]string{
		"FAULTLINE_OIDC_PROVIDER":       "generic",
		"FAULTLINE_OIDC_ISSUER":         "https://idp.corp.example/realms/corp",
		"FAULTLINE_OIDC_SCOPES":         "groups offline_access",
		"FAULTLINE_OIDC_GROUPS_CLAIM":   "roles",
		"FAULTLINE_OIDC_ALLOWED_GROUPS": "Engineering Team, ops",
		"FAULTLINE_OIDC_USERINFO":       "true",
		"FAULTLINE_OIDC_LINK_BY_EMAIL":  "false",
	}
	cases := map[string]struct {
		override map[string]string
		wantErr  bool
	}{
		"groups allowlist":                {nil, false},
		"domains allowlist":               {map[string]string{"FAULTLINE_OIDC_ALLOWED_GROUPS": "", "FAULTLINE_OIDC_ALLOWED_DOMAINS": "Corp.Example"}, false},
		"no allowlist":                    {map[string]string{"FAULTLINE_OIDC_ALLOWED_GROUPS": ""}, true},
		"google allowlist on generic":     {map[string]string{"FAULTLINE_OIDC_ALLOWED_HD": "corp.example"}, true},
		"generic setting on google":       {map[string]string{"FAULTLINE_OIDC_PROVIDER": "google", "FAULTLINE_OIDC_ALLOWED_HD": "corp.example"}, true},
		"not a boolean for link by email": {map[string]string{"FAULTLINE_OIDC_LINK_BY_EMAIL": "maybe"}, true},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			clearEnvironment(t)
			t.Setenv("DATABASE_URL", "postgres://localhost/faultline")
			t.Setenv("FAULTLINE_OIDC_CLIENT_ID", "client")
			t.Setenv("FAULTLINE_OIDC_CLIENT_SECRET", "secret")
			t.Setenv("FAULTLINE_OIDC_REDIRECT_URL", "https://faultline.example/api/v1/auth/sso/callback")
			for key, value := range base {
				t.Setenv(key, value)
			}
			for key, value := range testCase.override {
				t.Setenv(key, value)
			}

			cfg, err := Load()
			if testCase.wantErr {
				if err == nil {
					t.Fatalf("Load() accepted %v", testCase.override)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load() error = %v", err)
			}
			sso := cfg.SSO
			if sso.Provider != SSOProviderGeneric || sso.Slug != "oidc" || sso.DisplayName != "SSO" || !sso.UseUserInfo || sso.LinkByEmail ||
				sso.GroupsClaim != "roles" || !slices.Equal(sso.Scopes, []string{"groups", "offline_access"}) {
				t.Fatalf("SSO = %+v", sso)
			}
			if name == "groups allowlist" && !slices.Equal(sso.AllowedGroups, []string{"Engineering Team", "ops"}) {
				t.Fatalf("AllowedGroups = %q, want group names kept whole", sso.AllowedGroups)
			}
			if name == "domains allowlist" && !slices.Equal(sso.AllowedDomains, []string{"corp.example"}) {
				t.Fatalf("AllowedDomains = %q", sso.AllowedDomains)
			}
		})
	}
}

func TestLoadSSOCallbackURL(t *testing.T) {
	cases := map[string]struct {
		redirect, public, want string
	}{
		"explicit redirect":       {"https://sso.example/api/v1/auth/sso/callback", "https://faultline.example", "https://sso.example/api/v1/auth/sso/callback"},
		"derived from public url": {"", "https://faultline.example", "https://faultline.example/api/v1/auth/sso/callback"},
		"plaintext public url":    {"", "http://faultline.example", ""},
		"loopback public url":     {"", "http://localhost:8080", "http://localhost:8080/api/v1/auth/sso/callback"},
		"neither":                 {"", "", ""},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			clearEnvironment(t)
			t.Setenv("DATABASE_URL", "postgres://localhost/faultline")
			t.Setenv("FAULTLINE_OIDC_REDIRECT_URL", testCase.redirect)
			t.Setenv("FAULTLINE_PUBLIC_URL", testCase.public)

			cfg, err := Load()
			if err != nil {
				t.Fatalf("Load() error = %v", err)
			}
			if cfg.SSO.CallbackURL != testCase.want || cfg.SSO.Enabled() {
				t.Fatalf("CallbackURL = %q (enabled %v), want %q without an environment provider", cfg.SSO.CallbackURL, cfg.SSO.Enabled(), testCase.want)
			}
		})
	}
}

func TestLoadSSORequiresEverySetting(t *testing.T) {
	for _, missing := range []string{
		"FAULTLINE_OIDC_CLIENT_SECRET",
		"FAULTLINE_OIDC_ISSUER",
		"FAULTLINE_OIDC_REDIRECT_URL",
	} {
		t.Run(missing, func(t *testing.T) {
			clearEnvironment(t)
			t.Setenv("DATABASE_URL", "postgres://localhost/faultline")
			t.Setenv("FAULTLINE_OIDC_CLIENT_ID", "client")
			t.Setenv("FAULTLINE_OIDC_CLIENT_SECRET", "secret")
			t.Setenv("FAULTLINE_OIDC_ISSUER", "https://accounts.google.com")
			t.Setenv("FAULTLINE_OIDC_REDIRECT_URL", "https://faultline.example/cb")
			t.Setenv("FAULTLINE_OIDC_ALLOWED_HD", "example.com")
			t.Setenv(missing, "")

			if _, err := Load(); err == nil {
				t.Fatalf("Load() must fail when %s is empty", missing)
			}
		})
	}
}

func TestLoadSSORejectsPlaintextURLs(t *testing.T) {
	cases := map[string]string{
		"FAULTLINE_OIDC_ISSUER":       "http://accounts.example.com",
		"FAULTLINE_OIDC_REDIRECT_URL": "http://faultline.example/cb",
	}
	for name, plaintext := range cases {
		t.Run(name, func(t *testing.T) {
			clearEnvironment(t)
			t.Setenv("DATABASE_URL", "postgres://localhost/faultline")
			t.Setenv("FAULTLINE_OIDC_CLIENT_ID", "client")
			t.Setenv("FAULTLINE_OIDC_CLIENT_SECRET", "secret")
			t.Setenv("FAULTLINE_OIDC_ISSUER", "https://accounts.google.com")
			t.Setenv("FAULTLINE_OIDC_REDIRECT_URL", "https://faultline.example/cb")
			t.Setenv("FAULTLINE_OIDC_ALLOWED_HD", "example.com")
			t.Setenv(name, plaintext)

			if _, err := Load(); err == nil {
				t.Fatalf("Load() accepted a plaintext %s", name)
			}
		})
	}
}

func TestLoadSSOPermitsLoopbackOverHTTP(t *testing.T) {
	clearEnvironment(t)
	t.Setenv("DATABASE_URL", "postgres://localhost/faultline")
	t.Setenv("FAULTLINE_OIDC_CLIENT_ID", "client")
	t.Setenv("FAULTLINE_OIDC_CLIENT_SECRET", "secret")
	t.Setenv("FAULTLINE_OIDC_ISSUER", "http://localhost:8081/realms/faultline")
	t.Setenv("FAULTLINE_OIDC_REDIRECT_URL", "http://localhost:8080/api/v1/auth/sso/callback")
	t.Setenv("FAULTLINE_OIDC_ALLOWED_HD", "example.com")

	if _, err := Load(); err != nil {
		t.Fatalf("Load() rejected a loopback development setup: %v", err)
	}
}

func TestLoadSSOProviderAllowlists(t *testing.T) {
	cases := map[string]struct {
		provider, domains, organizations string
		wantErr                          bool
	}{
		"google by default":            {"", "example.com", "", false},
		"zitadel with organizations":   {"Zitadel", "", " 123 , 456 ", false},
		"zitadel without organization": {"zitadel", "", "", true},
		"zitadel with hosted domains":  {"zitadel", "example.com", "123", true},
		"google with organizations":    {"google", "example.com", "123", true},
		"unknown provider":             {"okta", "example.com", "", true},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			clearEnvironment(t)
			t.Setenv("DATABASE_URL", "postgres://localhost/faultline")
			t.Setenv("FAULTLINE_OIDC_CLIENT_ID", "client")
			t.Setenv("FAULTLINE_OIDC_CLIENT_SECRET", "secret")
			t.Setenv("FAULTLINE_OIDC_ISSUER", "https://auth.example.com")
			t.Setenv("FAULTLINE_OIDC_REDIRECT_URL", "https://faultline.example/cb")
			t.Setenv("FAULTLINE_OIDC_PROVIDER", testCase.provider)
			t.Setenv("FAULTLINE_OIDC_ALLOWED_HD", testCase.domains)
			t.Setenv("FAULTLINE_OIDC_ALLOWED_ORGS", testCase.organizations)

			cfg, err := Load()
			if testCase.wantErr {
				if err == nil {
					t.Fatalf("Load() accepted provider %q with hd %q and orgs %q", testCase.provider, testCase.domains, testCase.organizations)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load() error = %v", err)
			}
			if name == "zitadel with organizations" {
				if cfg.SSO.Provider != SSOProviderZitadel || !slices.Equal(cfg.SSO.AllowedOrganizations, []string{"123", "456"}) {
					t.Fatalf("SSO = %+v", cfg.SSO)
				}
			} else if cfg.SSO.Provider != SSOProviderGoogle {
				t.Fatalf("Provider = %q, want google", cfg.SSO.Provider)
			}
		})
	}
}

func clearEnvironment(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"FAULTLINE_ADDR",
		"FAULTLINE_COOKIE_SECURE",
		"FAULTLINE_SSO_ONLY_MEMBERS",
		"FAULTLINE_TELEGRAM_BOT_TOKEN",
		"FAULTLINE_TELEGRAM_PROXY",
		"FAULTLINE_OAUTH_CLIENT_METADATA_DOCUMENTS",
		"DATABASE_URL",
		"DATABASE_MAX_CONNS",
		"DATABASE_MIN_CONNS",
		"DATABASE_MAX_CONN_LIFETIME",
		"DATABASE_MAX_CONN_IDLE_TIME",
		"DATABASE_HEALTH_CHECK_PERIOD",
		"FAULTLINE_DEBUG_FILE_RETENTION",
		"FAULTLINE_EVENT_RETENTION_DAYS",
		"FAULTLINE_SPAN_RETENTION_DAYS",
		"FAULTLINE_SPILL_ENABLED",
		"SPILL_DIR",
		"FAULTLINE_SPILL_SEGMENT_BYTES",
		"FAULTLINE_SPILL_SEGMENT_MAX_AGE",
		"FAULTLINE_SPILL_FSYNC_INTERVAL",
		"FAULTLINE_SPILL_MAX_BYTES",
		"FAULTLINE_PUBLIC_URL",
		"FAULTLINE_NOTIFY_ALLOW_PRIVATE",
		"FAULTLINE_NOTIFY_ALLOWED_NETWORKS",
		"FAULTLINE_METRICS_ADDR",
		"FAULTLINE_METRICS_TOKEN",
		"FAULTLINE_OIDC_CLIENT_ID",
		"FAULTLINE_OIDC_CLIENT_SECRET",
		"FAULTLINE_OIDC_ISSUER",
		"FAULTLINE_OIDC_REDIRECT_URL",
		"FAULTLINE_OIDC_ALLOWED_HD",
		"FAULTLINE_OIDC_PROVIDER",
		"FAULTLINE_OIDC_ALLOWED_ORGS",
		"FAULTLINE_OIDC_SLUG",
		"FAULTLINE_OIDC_NAME",
		"FAULTLINE_OIDC_SCOPES",
		"FAULTLINE_OIDC_USERINFO",
		"FAULTLINE_OIDC_EMAIL_CLAIM",
		"FAULTLINE_OIDC_EMAIL_VERIFIED_CLAIM",
		"FAULTLINE_OIDC_NAME_CLAIM",
		"FAULTLINE_OIDC_DOMAIN_CLAIM",
		"FAULTLINE_OIDC_GROUPS_CLAIM",
		"FAULTLINE_OIDC_ALLOWED_DOMAINS",
		"FAULTLINE_OIDC_ALLOWED_GROUPS",
		"FAULTLINE_OIDC_LINK_BY_EMAIL",
	} {
		t.Setenv(key, "")
	}
}

func TestLoadArtifactQuotaFromEnv(t *testing.T) {
	cases := map[string]struct {
		value   string
		want    int64
		wantErr bool
	}{
		"explicit":      {"5000", 5000, false},
		"zero disables": {"0", 0, false},
		"negative":      {"-1", 0, true},
		"not a number":  {"lots", 0, true},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			clearEnvironment(t)
			t.Setenv("DATABASE_URL", "postgres://db/faultline")
			t.Setenv("FAULTLINE_ARTIFACT_QUOTA_BYTES", testCase.value)

			got, err := Load()

			if (err != nil) != testCase.wantErr {
				t.Fatalf("Load() error = %v, wantErr %v", err, testCase.wantErr)
			}
			if err == nil && got.Database.ArtifactQuotaBytes != testCase.want {
				t.Fatalf("ArtifactQuotaBytes = %d, want %d", got.Database.ArtifactQuotaBytes, testCase.want)
			}
		})
	}
}

func TestLoadDebugFileRetentionFromEnv(t *testing.T) {
	cases := map[string]struct {
		value   string
		want    int
		wantErr bool
	}{
		"explicit":      {"12", 12, false},
		"zero disables": {"0", 0, false},
		"negative":      {"-1", 0, true},
		"not a number":  {"many", 0, true},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			clearEnvironment(t)
			t.Setenv("DATABASE_URL", "postgres://db/faultline")
			t.Setenv("FAULTLINE_DEBUG_FILE_RETENTION", testCase.value)

			got, err := Load()

			if (err != nil) != testCase.wantErr {
				t.Fatalf("Load() error = %v, wantErr %v", err, testCase.wantErr)
			}
			if err == nil && got.Database.DebugFileRetention != testCase.want {
				t.Fatalf("DebugFileRetention = %d, want %d", got.Database.DebugFileRetention, testCase.want)
			}
		})
	}
}

func TestLoadRetentionDefaults(t *testing.T) {
	clearEnvironment(t)
	t.Setenv("DATABASE_URL", "postgres://db/faultline")

	got, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if want := (RetentionConfig{EventDays: 30, SpanDays: 7}); got.Retention != want {
		t.Fatalf("Retention = %#v, want %#v", got.Retention, want)
	}
}

func TestLoadRetentionFromEnv(t *testing.T) {
	for _, name := range []string{"FAULTLINE_EVENT_RETENTION_DAYS", "FAULTLINE_SPAN_RETENTION_DAYS"} {
		cases := map[string]struct {
			value   string
			want    int
			wantErr bool
		}{
			"explicit":       {"14", 14, false},
			"one day":        {"1", 1, false},
			"ten years":      {"3650", 3650, false},
			"zero":           {"0", 0, true},
			"negative":       {"-3", 0, true},
			"over ten years": {"3651", 0, true},
			"not a number":   {"week", 0, true},
		}
		for caseName, testCase := range cases {
			t.Run(name+"/"+caseName, func(t *testing.T) {
				clearEnvironment(t)
				t.Setenv("DATABASE_URL", "postgres://db/faultline")
				t.Setenv(name, testCase.value)

				got, err := Load()

				if (err != nil) != testCase.wantErr {
					t.Fatalf("Load() error = %v, wantErr %v", err, testCase.wantErr)
				}
				if err != nil {
					if !strings.Contains(err.Error(), name) {
						t.Fatalf("error %q does not name %s", err, name)
					}
					return
				}
				days := got.Retention.EventDays
				if name == "FAULTLINE_SPAN_RETENTION_DAYS" {
					days = got.Retention.SpanDays
				}
				if days != testCase.want {
					t.Fatalf("%s = %d, want %d", name, days, testCase.want)
				}
			})
		}
	}
}

func TestLoadPublicURL(t *testing.T) {
	cases := map[string]struct {
		value   string
		want    string
		wantErr bool
	}{
		"unset means no links":         {"", "", false},
		"https is kept":                {"https://faultline.example", "https://faultline.example", false},
		"trailing slashes are trimmed": {"https://faultline.example/errors//", "https://faultline.example/errors", false},
		"http is allowed":              {"http://faultline.internal:8080", "http://faultline.internal:8080", false},
		"a bare host is rejected":      {"faultline.example", "", true},
		"another scheme is rejected":   {"ftp://faultline.example", "", true},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			clearEnvironment(t)
			t.Setenv("DATABASE_URL", "postgres://db/faultline")
			t.Setenv("FAULTLINE_PUBLIC_URL", testCase.value)

			got, err := Load()

			if (err != nil) != testCase.wantErr {
				t.Fatalf("Load() error = %v, wantErr %v", err, testCase.wantErr)
			}
			if err == nil && got.PublicURL != testCase.want {
				t.Fatalf("PublicURL = %q, want %q", got.PublicURL, testCase.want)
			}
		})
	}
}

func TestLoadDerivesOAuthFromThePublicURL(t *testing.T) {
	cases := map[string]struct {
		value      string
		wantIssuer string
		wantReason string
	}{
		"https root":               {"https://faultline.example/", "https://faultline.example", ""},
		"http on loopback":         {"http://127.0.0.1:8080", "http://127.0.0.1:8080", ""},
		"http on localhost":        {"http://localhost:8080", "http://localhost:8080", ""},
		"http on ipv6 loopback":    {"http://[::1]:8080", "http://[::1]:8080", ""},
		"unset":                    {"", "", "FAULTLINE_PUBLIC_URL is not set"},
		"a path":                   {"https://example.com/faultline", "", "FAULTLINE_PUBLIC_URL has a path, query or credentials; MCP OAuth needs Faultline at the root of its host"},
		"plain http on a hostname": {"http://faultline.internal", "", "FAULTLINE_PUBLIC_URL is plain http on a non-loopback host; MCP OAuth needs https"},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			clearEnvironment(t)
			t.Setenv("DATABASE_URL", "postgres://db/faultline")
			t.Setenv("FAULTLINE_PUBLIC_URL", testCase.value)

			got, err := Load()
			if err != nil {
				t.Fatalf("Load() error = %v", err)
			}
			if got.OAuth.Issuer != testCase.wantIssuer || got.OAuth.DisabledReason != testCase.wantReason {
				t.Fatalf("OAuth = %+v, want issuer %q reason %q", got.OAuth, testCase.wantIssuer, testCase.wantReason)
			}
			if got.OAuth.Enabled() != (testCase.wantIssuer != "") {
				t.Fatalf("Enabled() = %v", got.OAuth.Enabled())
			}
		})
	}
}

func TestLoadOAuthClientMetadataDocuments(t *testing.T) {
	cases := map[string]struct {
		value   string
		want    bool
		wantErr bool
	}{
		"default on": {"", true, false},
		"off":        {"false", false, false},
		"on":         {"true", true, false},
		"invalid":    {"sometimes", false, true},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			clearEnvironment(t)
			t.Setenv("DATABASE_URL", "postgres://db/faultline")
			t.Setenv("FAULTLINE_PUBLIC_URL", "https://faultline.example")
			t.Setenv("FAULTLINE_OAUTH_CLIENT_METADATA_DOCUMENTS", testCase.value)

			got, err := Load()
			if testCase.wantErr {
				if err == nil {
					t.Fatal("Load() error = nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("Load() error = %v", err)
			}
			if got.OAuth.ClientMetadataDocuments != testCase.want {
				t.Fatalf("ClientMetadataDocuments = %v, want %v", got.OAuth.ClientMetadataDocuments, testCase.want)
			}
		})
	}
}

func TestLoadNotifyAllowPrivate(t *testing.T) {
	cases := map[string]struct {
		value   string
		want    bool
		wantErr bool
	}{
		"off by default":      {"", false, false},
		"explicitly on":       {"true", true, false},
		"explicitly off":      {"false", false, false},
		"garbage is rejected": {"sometimes", false, true},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			clearEnvironment(t)
			t.Setenv("DATABASE_URL", "postgres://db/faultline")
			t.Setenv("FAULTLINE_NOTIFY_ALLOW_PRIVATE", testCase.value)

			got, err := Load()

			if (err != nil) != testCase.wantErr {
				t.Fatalf("Load() error = %v, wantErr %v", err, testCase.wantErr)
			}
			if err == nil && got.NotifyNetwork.AllowPrivate != testCase.want {
				t.Fatalf("NotifyNetwork.AllowPrivate = %v, want %v", got.NotifyNetwork.AllowPrivate, testCase.want)
			}
		})
	}
}

func TestLoadNotifyAllowedNetworks(t *testing.T) {
	cases := map[string]struct {
		value   string
		want    []string
		wantErr bool
	}{
		"none by default":           {"", nil, false},
		"comma separated":           {"10.20.0.0/16, 127.0.0.1", []string{"10.20.0.0/16", "127.0.0.1/32"}, false},
		"host bits set are refused": {"10.20.0.1/16", nil, true},
		"a hostname is refused":     {"internal.example.com", nil, true},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			clearEnvironment(t)
			t.Setenv("DATABASE_URL", "postgres://db/faultline")
			t.Setenv("FAULTLINE_NOTIFY_ALLOWED_NETWORKS", testCase.value)

			got, err := Load()

			if (err != nil) != testCase.wantErr {
				t.Fatalf("Load() error = %v, wantErr %v", err, testCase.wantErr)
			}
			if err != nil {
				return
			}
			networks := make([]string, 0, len(got.NotifyNetwork.Networks))
			for _, network := range got.NotifyNetwork.Networks {
				networks = append(networks, network.String())
			}
			if !slices.Equal(networks, testCase.want) && (len(networks) != 0 || testCase.want != nil) {
				t.Fatalf("NotifyNetwork.Networks = %v, want %v", networks, testCase.want)
			}
		})
	}
}

func TestLoadMetrics(t *testing.T) {
	cases := map[string]struct {
		address string
		token   string
		want    MetricsConfig
		wantErr bool
	}{
		"off by default":                     {"", "", MetricsConfig{}, false},
		"own address without a token":        {"127.0.0.1:9090", "", MetricsConfig{Address: "127.0.0.1:9090"}, false},
		"own address with a token":           {":9090", "0123456789abcdef", MetricsConfig{Address: ":9090", Token: "0123456789abcdef"}, false},
		"a token without an address":         {"", "0123456789abcdef", MetricsConfig{}, true},
		"the public address is refused":      {":8080", "", MetricsConfig{}, true},
		"a token shorter than 16 is refused": {":9090", "short", MetricsConfig{}, true},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			clearEnvironment(t)
			t.Setenv("DATABASE_URL", "postgres://db/faultline")
			t.Setenv("FAULTLINE_METRICS_ADDR", testCase.address)
			t.Setenv("FAULTLINE_METRICS_TOKEN", testCase.token)

			got, err := Load()

			if (err != nil) != testCase.wantErr {
				t.Fatalf("Load() error = %v, wantErr %v", err, testCase.wantErr)
			}
			if err == nil && got.Metrics != testCase.want {
				t.Fatalf("Metrics = %+v, want %+v", got.Metrics, testCase.want)
			}
		})
	}
}

func TestLoadTelegram(t *testing.T) {
	const token = "123456789:AAEhBP0av28fsJz-2kqEs_a1b2c3d4e5f6g"
	cases := map[string]struct {
		token   string
		proxy   string
		want    TelegramConfig
		wantErr bool
	}{
		"off by default":                   {"", "", TelegramConfig{}, false},
		"a token":                          {token, "", TelegramConfig{BotToken: token}, false},
		"a token through a socks5 proxy":   {token, "socks5://u:p@proxy.example:1080", TelegramConfig{BotToken: token, Proxy: "socks5://u:p@proxy.example:1080"}, false},
		"a malformed token":                {"not-a-token", "", TelegramConfig{}, true},
		"a proxy without a token":          {"", "socks5://proxy.example:1080", TelegramConfig{}, true},
		"an mtproto proxy link is refused": {token, "tg://proxy?server=x", TelegramConfig{}, true},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			clearEnvironment(t)
			t.Setenv("DATABASE_URL", "postgres://db/faultline")
			t.Setenv("FAULTLINE_TELEGRAM_BOT_TOKEN", testCase.token)
			t.Setenv("FAULTLINE_TELEGRAM_PROXY", testCase.proxy)

			got, err := Load()

			if (err != nil) != testCase.wantErr {
				t.Fatalf("Load() error = %v, wantErr %v", err, testCase.wantErr)
			}
			if err == nil && got.Telegram != testCase.want {
				t.Fatalf("Telegram = %+v, want %+v", got.Telegram, testCase.want)
			}
		})
	}
}

func TestLoadSpikeProtection(t *testing.T) {
	cases := map[string]struct {
		env     map[string]string
		want    spike.Settings
		wantErr string
	}{
		"defaults": {want: spike.Settings{Enabled: true, Multiplier: 10, FloorPerHour: 1000}},
		"configured": {
			env:  map[string]string{"FAULTLINE_SPIKE_PROTECTION_ENABLED": "false", "FAULTLINE_SPIKE_PROTECTION_MULTIPLIER": "5", "FAULTLINE_SPIKE_PROTECTION_FLOOR_PER_HOUR": "200"},
			want: spike.Settings{Enabled: false, Multiplier: 5, FloorPerHour: 200},
		},
		"multiplier too low": {env: map[string]string{"FAULTLINE_SPIKE_PROTECTION_MULTIPLIER": "1"}, wantErr: "FAULTLINE_SPIKE_PROTECTION_MULTIPLIER must be between 2 and 1000"},
		"floor zero":         {env: map[string]string{"FAULTLINE_SPIKE_PROTECTION_FLOOR_PER_HOUR": "0"}, wantErr: "FAULTLINE_SPIKE_PROTECTION_FLOOR_PER_HOUR must be between 1 and 10000000"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Setenv("DATABASE_URL", "postgres://db/faultline")
			for key, value := range tc.env {
				t.Setenv(key, value)
			}
			got, err := Load()
			if tc.wantErr != "" {
				if err == nil || err.Error() != tc.wantErr {
					t.Fatalf("error = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got.SpikeProtection != tc.want {
				t.Fatalf("spike protection = %+v, want %+v", got.SpikeProtection, tc.want)
			}
		})
	}
}
