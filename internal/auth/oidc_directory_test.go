package auth

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakeProviderRepository struct {
	providers map[string]StoredProvider
	deleted   []string
	now       time.Time
}

func newFakeProviderRepository(settings ...ProviderSettings) *fakeProviderRepository {
	repository := &fakeProviderRepository{providers: map[string]StoredProvider{}, now: serviceTestNow}
	for _, entry := range settings {
		repository.providers[entry.Slug] = StoredProvider{Settings: entry, CreatedAt: repository.now, UpdatedAt: repository.now}
	}
	return repository
}

func (r *fakeProviderRepository) List(context.Context) ([]StoredProvider, error) {
	providers := make([]StoredProvider, 0, len(r.providers))
	for _, provider := range r.providers {
		providers = append(providers, provider)
	}
	return providers, nil
}

func (r *fakeProviderRepository) Find(_ context.Context, slug string) (StoredProvider, error) {
	provider, ok := r.providers[slug]
	if !ok {
		return StoredProvider{}, ErrNotFound
	}
	return provider, nil
}

func (r *fakeProviderRepository) Create(_ context.Context, settings ProviderSettings) (StoredProvider, error) {
	if _, ok := r.providers[settings.Slug]; ok {
		return StoredProvider{}, ErrConflict
	}
	stored := StoredProvider{Settings: settings, CreatedAt: r.now, UpdatedAt: r.now}
	r.providers[settings.Slug] = stored
	return stored, nil
}

func (r *fakeProviderRepository) Update(_ context.Context, settings ProviderSettings) (StoredProvider, error) {
	current, ok := r.providers[settings.Slug]
	if !ok {
		return StoredProvider{}, ErrNotFound
	}
	r.now = r.now.Add(time.Second)
	stored := StoredProvider{Settings: settings, CreatedAt: current.CreatedAt, UpdatedAt: r.now}
	r.providers[settings.Slug] = stored
	return stored, nil
}

func (r *fakeProviderRepository) Delete(_ context.Context, slug string) error {
	if _, ok := r.providers[slug]; !ok {
		return ErrNotFound
	}
	delete(r.providers, slug)
	r.deleted = append(r.deleted, slug)
	return nil
}

type fakeConnector struct {
	calls int
	err   error
	last  ProviderSettings
}

func (c *fakeConnector) connect(_ context.Context, settings ProviderSettings, _ string) (*OIDCProvider, error) {
	c.calls++
	c.last = settings
	if c.err != nil {
		return nil, c.err
	}
	return &OIDCProvider{settings: settings}, nil
}

func storedSettings(slug string) ProviderSettings {
	return ProviderSettings{
		Slug: slug, DisplayName: "Corp " + slug, Issuer: "https://idp.example/" + slug,
		ClientID: "client", ClientSecret: "stored-secret", AllowedGroups: []string{"engineering"},
	}
}

func newTestDirectory(repository OIDCProviderRepository, connector *fakeConnector, clock Clock, redirect string) *ProviderDirectory {
	environment := []*OIDCProvider{{settings: GoogleSettings("google-client", "google-secret", []string{"example.com"})}}
	return NewProviderDirectory(environment, repository, redirect, DirectoryOptions{Clock: clock, Connect: connector.connect})
}

func TestDirectoryProviderResolvesEnvironmentAndStoredProviders(t *testing.T) {
	connector := &fakeConnector{}
	repository := newFakeProviderRepository(storedSettings("corp"))
	directory := newTestDirectory(repository, connector, &fakeClock{now: serviceTestNow}, "https://faultline.example/cb")

	google, err := directory.Provider(context.Background(), ProviderGoogle)
	if err != nil || google.Name() != ProviderGoogle {
		t.Fatalf("Provider(google) = %v, %v", google, err)
	}
	if _, err := directory.Provider(context.Background(), "corp"); err != nil {
		t.Fatalf("Provider(corp) error = %v", err)
	}
	if _, err := directory.Provider(context.Background(), "corp"); err != nil {
		t.Fatalf("second Provider(corp) error = %v", err)
	}
	if connector.calls != 1 {
		t.Fatalf("connected %d times, want 1: an unchanged provider is cached", connector.calls)
	}
	if _, err := directory.Provider(context.Background(), "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Provider(missing) error = %v, want ErrNotFound", err)
	}

	summaries, err := directory.Providers(context.Background())
	if err != nil {
		t.Fatalf("Providers() error = %v", err)
	}
	if len(summaries) != 2 || summaries[0].Slug != ProviderGoogle || summaries[1] != (ProviderSummary{Slug: "corp", DisplayName: "Corp corp"}) {
		t.Fatalf("Providers() = %+v, want google then corp", summaries)
	}
}

func TestDirectoryReconnectsAProviderWhoseSettingsChanged(t *testing.T) {
	connector := &fakeConnector{}
	repository := newFakeProviderRepository(storedSettings("corp"))
	directory := newTestDirectory(repository, connector, &fakeClock{now: serviceTestNow}, "https://faultline.example/cb")
	if _, err := directory.Provider(context.Background(), "corp"); err != nil {
		t.Fatalf("Provider() error = %v", err)
	}

	changed := storedSettings("corp")
	changed.ClientID = "rotated"
	if _, err := directory.Update(context.Background(), "corp", changed); err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	provider, err := directory.Provider(context.Background(), "corp")
	if err != nil {
		t.Fatalf("Provider() error = %v", err)
	}
	if provider.settings.ClientID != "rotated" {
		t.Fatalf("client id = %q, want the updated settings", provider.settings.ClientID)
	}
}

func TestDirectoryRetriesAFailedDiscoveryOnlyAfterABackoff(t *testing.T) {
	connector := &fakeConnector{err: errors.New("connection refused")}
	clock := &fakeClock{now: serviceTestNow}
	directory := newTestDirectory(newFakeProviderRepository(storedSettings("corp")), connector, clock, "https://faultline.example/cb")

	for range 3 {
		if _, err := directory.Provider(context.Background(), "corp"); !errors.Is(err, ErrProviderUnavailable) {
			t.Fatalf("Provider() error = %v, want ErrProviderUnavailable", err)
		}
	}
	if connector.calls != 1 {
		t.Fatalf("connected %d times within the backoff, want 1", connector.calls)
	}
	clock.now = clock.now.Add(providerRetryAfter)
	connector.err = nil
	if _, err := directory.Provider(context.Background(), "corp"); err != nil {
		t.Fatalf("Provider() after the backoff error = %v", err)
	}
	if connector.calls != 2 {
		t.Fatalf("connected %d times, want a retry after the backoff", connector.calls)
	}
}

func TestDirectoryIgnoresStoredProvidersWithoutACallbackURL(t *testing.T) {
	connector := &fakeConnector{}
	directory := newTestDirectory(newFakeProviderRepository(storedSettings("corp")), connector, &fakeClock{now: serviceTestNow}, "")

	if _, err := directory.Provider(context.Background(), "corp"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Provider() error = %v, want ErrNotFound", err)
	}
	summaries, _ := directory.Providers(context.Background())
	if len(summaries) != 1 {
		t.Fatalf("Providers() = %+v, want only the environment's", summaries)
	}
	if _, err := directory.Create(context.Background(), storedSettings("other")); !errors.Is(err, ErrCallbackURLUnknown) {
		t.Fatalf("Create() error = %v, want ErrCallbackURLUnknown", err)
	}
}

func TestDirectoryCreate(t *testing.T) {
	cases := map[string]struct {
		settings     ProviderSettings
		connectErr   error
		want         error
		wantConnects int
	}{
		"valid":                  {storedSettings("okta"), nil, nil, 1},
		"environment slug":       {storedSettings(ProviderGoogle), nil, ErrConflict, 0},
		"taken slug":             {storedSettings("corp"), nil, ErrConflict, 1},
		"no allowlist":           {func() ProviderSettings { s := storedSettings("okta"); s.AllowedGroups = nil; return s }(), nil, ErrInvalidProvider, 0},
		"discovery fails":        {storedSettings("okta"), errors.New("no such host"), ErrProviderUnavailable, 1},
		"slug normalized to key": {func() ProviderSettings { s := storedSettings("okta"); s.Slug = "  OKTA "; return s }(), nil, nil, 1},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			repository := newFakeProviderRepository(storedSettings("corp"))
			connector := &fakeConnector{err: testCase.connectErr}
			directory := newTestDirectory(repository, connector, &fakeClock{now: serviceTestNow}, "https://faultline.example/cb")

			view, err := directory.Create(context.Background(), testCase.settings)
			if !errors.Is(err, testCase.want) || (testCase.want == nil && err != nil) {
				t.Fatalf("Create() error = %v, want %v", err, testCase.want)
			}
			if connector.calls != testCase.wantConnects {
				t.Fatalf("connected %d times, want %d", connector.calls, testCase.wantConnects)
			}
			if testCase.want != nil {
				return
			}
			if view.Settings.ClientSecret != "" || !view.ClientSecretSet || view.Source != ProviderSourceAPI {
				t.Fatalf("view = %+v, want a secret-free API view", view)
			}
			if _, ok := repository.providers["okta"]; !ok {
				t.Fatalf("stored = %v, want okta", repository.providers)
			}
		})
	}
}

func TestDirectoryUpdateKeepsTheSecretAndTheIssuer(t *testing.T) {
	repository := newFakeProviderRepository(storedSettings("corp"))
	directory := newTestDirectory(repository, &fakeConnector{}, &fakeClock{now: serviceTestNow}, "https://faultline.example/cb")

	edited := storedSettings("corp")
	edited.ClientSecret = ""
	edited.DisplayName = "Renamed"
	if _, err := directory.Update(context.Background(), "corp", edited); err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	if stored := repository.providers["corp"].Settings; stored.ClientSecret != "stored-secret" || stored.DisplayName != "Renamed" {
		t.Fatalf("stored = %+v, want the old secret and the new name", stored)
	}

	moved := storedSettings("corp")
	moved.Issuer = "https://attacker.example"
	if _, err := directory.Update(context.Background(), "corp", moved); !errors.Is(err, ErrIssuerImmutable) {
		t.Fatalf("Update(new issuer) error = %v, want ErrIssuerImmutable", err)
	}
	if _, err := directory.Update(context.Background(), ProviderGoogle, storedSettings(ProviderGoogle)); !errors.Is(err, ErrProviderReadOnly) {
		t.Fatalf("Update(google) error = %v, want ErrProviderReadOnly", err)
	}
}

func TestDirectoryListNeverReturnsASecret(t *testing.T) {
	directory := newTestDirectory(newFakeProviderRepository(storedSettings("corp")), &fakeConnector{}, &fakeClock{now: serviceTestNow}, "https://faultline.example/cb")

	views, err := directory.List(context.Background())
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(views) != 2 || views[0].Source != ProviderSourceEnvironment || views[1].Source != ProviderSourceAPI {
		t.Fatalf("views = %+v, want the environment's provider then the stored one", views)
	}
	for _, view := range views {
		if view.Settings.ClientSecret != "" || !view.ClientSecretSet {
			t.Fatalf("view %q leaks or loses its secret: %+v", view.Settings.Slug, view)
		}
	}
}

func TestDirectoryDeleteDropsTheCachedProvider(t *testing.T) {
	repository := newFakeProviderRepository(storedSettings("corp"))
	directory := newTestDirectory(repository, &fakeConnector{}, &fakeClock{now: serviceTestNow}, "https://faultline.example/cb")
	if _, err := directory.Provider(context.Background(), "corp"); err != nil {
		t.Fatalf("Provider() error = %v", err)
	}

	if err := directory.Delete(context.Background(), "corp"); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if _, err := directory.Provider(context.Background(), "corp"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Provider() after delete error = %v, want ErrNotFound", err)
	}
	if err := directory.Delete(context.Background(), ProviderGoogle); !errors.Is(err, ErrProviderReadOnly) {
		t.Fatalf("Delete(google) error = %v, want ErrProviderReadOnly", err)
	}
}
