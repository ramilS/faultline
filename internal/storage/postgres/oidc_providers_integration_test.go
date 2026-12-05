//go:build integration

package postgres_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/ramilS/faultline/internal/auth"
	storagepostgres "github.com/ramilS/faultline/internal/storage/postgres"
	"github.com/ramilS/faultline/internal/testdatabase"
)

func TestOIDCProviderRepository(t *testing.T) {
	pool := testdatabase.Migrated(t)
	ctx := t.Context()
	providers := storagepostgres.NewOIDCProviderRepository(pool)
	identities := storagepostgres.NewAuthRepository(pool).Identities
	settings := auth.ProviderSettings{
		Slug: "corp", DisplayName: "Corp", Issuer: "https://idp.corp.example", ClientID: "client", ClientSecret: "secret",
		Scopes: []string{"groups"}, UseUserInfo: true,
		Claims:         auth.ClaimMapping{Email: "mail", EmailVerified: "mail_ok", Name: "display", Domain: "hd", Groups: "roles"},
		AllowedDomains: []string{"corp.example"}, AllowedGroups: []string{"Engineering Team"}, LinkByEmail: true,
	}

	created, err := providers.Create(ctx, settings)
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if !reflect.DeepEqual(created.Settings, settings) {
		t.Fatalf("created = %+v, want %+v", created.Settings, settings)
	}
	if _, err := providers.Create(ctx, settings); !errors.Is(err, auth.ErrConflict) {
		t.Fatalf("second Create() error = %v, want ErrConflict", err)
	}

	edited := settings
	edited.DisplayName, edited.ClientSecret, edited.Scopes, edited.LinkByEmail = "Corp SSO", "rotated", nil, false
	updated, err := providers.Update(ctx, edited)
	if err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	if updated.Settings.DisplayName != "Corp SSO" || updated.Settings.ClientSecret != "rotated" || len(updated.Settings.Scopes) != 0 || updated.Settings.LinkByEmail {
		t.Fatalf("updated = %+v", updated.Settings)
	}
	if !updated.UpdatedAt.After(created.UpdatedAt) {
		t.Fatalf("updated_at %s did not move past %s; the directory keys its cache on it", updated.UpdatedAt, created.UpdatedAt)
	}
	moved := edited
	moved.Issuer = "https://attacker.example"
	if _, err := providers.Update(ctx, moved); !errors.Is(err, auth.ErrNotFound) {
		t.Fatalf("Update(another issuer) error = %v, want ErrNotFound", err)
	}

	found, err := providers.Find(ctx, "corp")
	if err != nil || found.Settings.DisplayName != "Corp SSO" {
		t.Fatalf("Find() = %+v, %v", found.Settings, err)
	}
	listed, err := providers.List(ctx)
	if err != nil || len(listed) != 1 {
		t.Fatalf("List() = %d providers, %v", len(listed), err)
	}

	member, err := identities.CreateWithIdentity(ctx, "corp", "subject-1", auth.NewIdentityUser{Email: "p@corp.example", Name: "P", Role: auth.RoleMember})
	if err != nil {
		t.Fatalf("CreateWithIdentity() error = %v", err)
	}
	if err := identities.Link(ctx, auth.ProviderGoogle, "google-subject", member.ID); err != nil {
		t.Fatalf("Link(google) error = %v", err)
	}
	if err := providers.Delete(ctx, "corp"); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if _, err := identities.FindUserBySubject(ctx, "corp", "subject-1"); !errors.Is(err, auth.ErrNotFound) {
		t.Fatalf("FindUserBySubject(corp) after delete error = %v, want ErrNotFound: a provider recreated under this slug must not inherit the account", err)
	}
	if _, err := identities.FindUserBySubject(ctx, auth.ProviderGoogle, "google-subject"); err != nil {
		t.Fatalf("FindUserBySubject(google) after delete error = %v, want the other provider's identity kept", err)
	}
	if _, err := providers.Find(ctx, "corp"); !errors.Is(err, auth.ErrNotFound) {
		t.Fatalf("Find() after delete error = %v, want ErrNotFound", err)
	}
	if err := providers.Delete(ctx, "corp"); !errors.Is(err, auth.ErrNotFound) {
		t.Fatalf("second Delete() error = %v, want ErrNotFound", err)
	}
}
