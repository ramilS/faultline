package auth

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"
)

const (
	providerConnectTimeout = 10 * time.Second
	providerRetryAfter     = 30 * time.Second
)

var (
	ErrProviderUnavailable = errors.New("identity provider unavailable")
	ErrProviderReadOnly    = errors.New("identity provider is configured in the environment")
	ErrCallbackURLUnknown  = errors.New("sign-in callback URL is not configured")
	// ErrIssuerImmutable reports an update that changes a provider's issuer.
	// Linked identities are keyed by provider slug and subject, and subjects
	// are unique only within one issuer.
	ErrIssuerImmutable = errors.New("identity provider issuer cannot change")
)

type StoredProvider struct {
	Settings  ProviderSettings
	CreatedAt time.Time
	UpdatedAt time.Time
}

type OIDCProviderRepository interface {
	List(context.Context) ([]StoredProvider, error)
	Find(ctx context.Context, slug string) (StoredProvider, error)
	Create(context.Context, ProviderSettings) (StoredProvider, error)
	// Update replaces every field but the slug and the issuer, and returns
	// ErrNotFound for an unknown slug.
	Update(context.Context, ProviderSettings) (StoredProvider, error)
	// Delete removes the provider and the identities linked through it in
	// one transaction, so a provider later created with the same slug cannot
	// sign in as those accounts. It returns ErrNotFound for an unknown slug.
	Delete(ctx context.Context, slug string) error
}

type ProviderSource string

const (
	ProviderSourceEnvironment ProviderSource = "environment"
	ProviderSourceAPI         ProviderSource = "api"
)

type ProviderView struct {
	Settings        ProviderSettings
	ClientSecretSet bool
	Source          ProviderSource
	CreatedAt       *time.Time
	UpdatedAt       *time.Time
}

type ProviderSummary struct {
	Slug        string
	DisplayName string
}

type ProviderConnector func(ctx context.Context, settings ProviderSettings, redirectURL string) (*OIDCProvider, error)

type DirectoryOptions struct {
	Clock   Clock
	Connect ProviderConnector
	Audit   func(string)
}

type cachedProvider struct {
	updatedAt time.Time
	provider  *OIDCProvider
	failedAt  time.Time
}

type ProviderDirectory struct {
	environment []*OIDCProvider
	repository  OIDCProviderRepository
	redirectURL string
	connect     ProviderConnector
	clock       Clock
	audit       func(string)

	mu    sync.Mutex
	cache map[string]cachedProvider
}

func NewProviderDirectory(environment []*OIDCProvider, repository OIDCProviderRepository, redirectURL string, options DirectoryOptions) *ProviderDirectory {
	connect := options.Connect
	if connect == nil {
		connect = NewOIDCProvider
	}
	clock := options.Clock
	if clock == nil {
		clock = systemClock{}
	}
	audit := options.Audit
	if audit == nil {
		audit = func(string) {}
	}
	return &ProviderDirectory{
		environment: environment,
		repository:  repository,
		redirectURL: redirectURL,
		connect:     connect,
		clock:       clock,
		audit:       audit,
		cache:       map[string]cachedProvider{},
	}
}

func (d *ProviderDirectory) storedProvidersUsable() bool {
	return d.repository != nil && d.redirectURL != ""
}

func (d *ProviderDirectory) Providers(ctx context.Context) ([]ProviderSummary, error) {
	summaries := make([]ProviderSummary, 0, len(d.environment))
	for _, provider := range d.environment {
		summaries = append(summaries, ProviderSummary{Slug: provider.Name(), DisplayName: provider.DisplayName()})
	}
	if !d.storedProvidersUsable() {
		return summaries, nil
	}
	stored, err := d.repository.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list identity providers: %w", err)
	}
	slices.SortFunc(stored, func(a, b StoredProvider) int {
		return cmp.Or(cmp.Compare(a.Settings.DisplayName, b.Settings.DisplayName), cmp.Compare(a.Settings.Slug, b.Settings.Slug))
	})
	for _, provider := range stored {
		summaries = append(summaries, ProviderSummary{Slug: provider.Settings.Slug, DisplayName: provider.Settings.DisplayName})
	}
	return summaries, nil
}

// Provider does not retry a failed discovery for providerRetryAfter, so an
// unauthenticated caller cannot turn sign-in attempts into a stream of
// outbound requests.
func (d *ProviderDirectory) Provider(ctx context.Context, slug string) (*OIDCProvider, error) {
	for _, provider := range d.environment {
		if provider.Name() == slug {
			return provider, nil
		}
	}
	if !d.storedProvidersUsable() || !providerSlugPattern.MatchString(slug) {
		return nil, ErrNotFound
	}
	stored, err := d.repository.Find(ctx, slug)
	if err != nil {
		return nil, err
	}
	now := d.clock.Now()
	d.mu.Lock()
	cached, ok := d.cache[slug]
	d.mu.Unlock()
	if ok && cached.updatedAt.Equal(stored.UpdatedAt) {
		if cached.provider != nil {
			return cached.provider, nil
		}
		if now.Sub(cached.failedAt) < providerRetryAfter {
			return nil, ErrProviderUnavailable
		}
	}
	connectCtx, cancel := context.WithTimeout(ctx, providerConnectTimeout)
	defer cancel()
	provider, err := d.connect(connectCtx, stored.Settings, d.redirectURL)
	d.mu.Lock()
	defer d.mu.Unlock()
	if err != nil {
		d.cache[slug] = cachedProvider{updatedAt: stored.UpdatedAt, failedAt: now}
		return nil, fmt.Errorf("%w: %w", ErrProviderUnavailable, err)
	}
	d.cache[slug] = cachedProvider{updatedAt: stored.UpdatedAt, provider: provider}
	return provider, nil
}

func (d *ProviderDirectory) List(ctx context.Context) ([]ProviderView, error) {
	views := make([]ProviderView, 0, len(d.environment))
	for _, provider := range d.environment {
		views = append(views, environmentView(provider.settings))
	}
	if d.repository == nil {
		return views, nil
	}
	stored, err := d.repository.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list identity providers: %w", err)
	}
	slices.SortFunc(stored, func(a, b StoredProvider) int { return cmp.Compare(a.Settings.Slug, b.Settings.Slug) })
	for _, provider := range stored {
		views = append(views, storedView(provider))
	}
	return views, nil
}

func (d *ProviderDirectory) CallbackURL() string { return d.redirectURL }

func (d *ProviderDirectory) Create(ctx context.Context, settings ProviderSettings) (ProviderView, error) {
	if d.repository == nil {
		return ProviderView{}, ErrProviderReadOnly
	}
	settings = settings.Normalized()
	if err := settings.Validate(); err != nil {
		return ProviderView{}, err
	}
	if d.isEnvironment(settings.Slug) {
		return ProviderView{}, fmt.Errorf("%w: slug %q is used by the environment's provider", ErrConflict, settings.Slug)
	}
	if err := d.checkConnects(ctx, settings); err != nil {
		return ProviderView{}, err
	}
	stored, err := d.repository.Create(ctx, settings)
	if err != nil {
		return ProviderView{}, fmt.Errorf("create identity provider: %w", err)
	}
	d.audit(fmt.Sprintf("identity provider %q created (issuer %s)", stored.Settings.Slug, stored.Settings.Issuer))
	return storedView(stored), nil
}

func (d *ProviderDirectory) Update(ctx context.Context, slug string, settings ProviderSettings) (ProviderView, error) {
	if d.isEnvironment(slug) || d.repository == nil {
		return ProviderView{}, ErrProviderReadOnly
	}
	current, err := d.repository.Find(ctx, slug)
	if err != nil {
		return ProviderView{}, err
	}
	settings.Slug = current.Settings.Slug
	if settings.ClientSecret == "" {
		settings.ClientSecret = current.Settings.ClientSecret
	}
	settings = settings.Normalized()
	if err := settings.Validate(); err != nil {
		return ProviderView{}, err
	}
	if settings.Issuer != current.Settings.Issuer {
		return ProviderView{}, ErrIssuerImmutable
	}
	if err := d.checkConnects(ctx, settings); err != nil {
		return ProviderView{}, err
	}
	stored, err := d.repository.Update(ctx, settings)
	if err != nil {
		return ProviderView{}, fmt.Errorf("update identity provider: %w", err)
	}
	d.audit(fmt.Sprintf("identity provider %q updated", slug))
	return storedView(stored), nil
}

func (d *ProviderDirectory) Delete(ctx context.Context, slug string) error {
	if d.isEnvironment(slug) || d.repository == nil {
		return ErrProviderReadOnly
	}
	if err := d.repository.Delete(ctx, slug); err != nil {
		return err
	}
	d.mu.Lock()
	delete(d.cache, slug)
	d.mu.Unlock()
	d.audit(fmt.Sprintf("identity provider %q deleted with its linked identities", slug))
	return nil
}

func (d *ProviderDirectory) isEnvironment(slug string) bool {
	return slices.ContainsFunc(d.environment, func(provider *OIDCProvider) bool { return provider.Name() == slug })
}

func (d *ProviderDirectory) checkConnects(ctx context.Context, settings ProviderSettings) error {
	if d.redirectURL == "" {
		return ErrCallbackURLUnknown
	}
	connectCtx, cancel := context.WithTimeout(ctx, providerConnectTimeout)
	defer cancel()
	if _, err := d.connect(connectCtx, settings, d.redirectURL); err != nil {
		return fmt.Errorf("%w: %w", ErrProviderUnavailable, err)
	}
	return nil
}

func environmentView(settings ProviderSettings) ProviderView {
	view := ProviderView{Settings: settings, ClientSecretSet: settings.ClientSecret != "", Source: ProviderSourceEnvironment}
	view.Settings.ClientSecret = ""
	return view
}

func storedView(stored StoredProvider) ProviderView {
	view := ProviderView{
		Settings:        stored.Settings,
		ClientSecretSet: stored.Settings.ClientSecret != "",
		Source:          ProviderSourceAPI,
		CreatedAt:       &stored.CreatedAt,
		UpdatedAt:       &stored.UpdatedAt,
	}
	view.Settings.ClientSecret = ""
	return view
}
