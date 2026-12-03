//go:build integration

package postgres_test

import (
	"crypto/sha256"
	"errors"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ramilS/faultline/internal/auth"
	"github.com/ramilS/faultline/internal/oauth"
	storagepostgres "github.com/ramilS/faultline/internal/storage/postgres"
	"github.com/ramilS/faultline/internal/testdatabase"
)

func TestOAuthRepositoryRedeemsACodeAndSpendsARefreshTokenOnce(t *testing.T) {
	pool := testdatabase.Migrated(t)
	ctx := t.Context()
	user, err := storagepostgres.NewAuthRepository(pool).Users.Create(ctx, auth.NewUser{Email: "alice@example.com", Name: "Alice", PasswordHash: "hash", Role: auth.RoleMember})
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	repository := storagepostgres.NewOAuthRepository(pool)
	client, err := repository.CreateDynamicClient(ctx, oauth.Client{ClientID: "client-1", Kind: oauth.ClientKindDynamic, Name: "CLI", RedirectURIs: []string{"http://127.0.0.1/cb"}})
	if err != nil {
		t.Fatalf("create client: %v", err)
	}
	codeHash := sha256.Sum256([]byte("code"))
	if err := repository.CreateCode(ctx, oauth.Code{Hash: codeHash, ClientRowID: client.ID, UserID: user.ID, RedirectURI: "http://127.0.0.1/cb", CodeChallenge: "c", Resource: "r", Scope: oauth.ScopeRead, ExpiresAt: time.Now().Add(time.Minute)}); err != nil {
		t.Fatalf("create code: %v", err)
	}
	record, err := repository.FindCode(ctx, codeHash)
	if err != nil || record.Client.ClientID != "client-1" || record.User.ID != user.ID || record.Code.RedirectURI != "http://127.0.0.1/cb" {
		t.Fatalf("find code = %+v, %v", record, err)
	}

	var attempt atomic.Int64
	if wins := concurrentWins(t, func() (bool, error) {
		label := "refresh-" + strconv.FormatInt(attempt.Add(1), 10)
		refresh := oauth.Token{Kind: oauth.TokenKindRefresh, Prefix: label, Hash: sha256.Sum256([]byte(label)), ExpiresAt: time.Now().Add(time.Hour)}
		return repository.RedeemCode(ctx, record.Code.ID, oauth.Grant{UserID: user.ID, ClientRowID: client.ID, Scope: oauth.ScopeRead, Resource: "r"}, []oauth.Token{refresh})
	}); wins != 1 {
		t.Fatalf("code redeemed %d times concurrently, want 1", wins)
	}
	var grantCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM oauth_grants`).Scan(&grantCount); err != nil || grantCount != 1 {
		t.Fatalf("grants after concurrent redemption = %d, %v; want 1", grantCount, err)
	}
	relinked, err := repository.FindCode(ctx, codeHash)
	if err != nil || relinked.Code.GrantID == nil || relinked.Code.RedeemedAt == nil {
		t.Fatalf("code after redemption = %+v, %v; want it redeemed and linked to its grant", relinked.Code, err)
	}
	var winnerPrefix string
	if err := pool.QueryRow(ctx, `SELECT token_prefix FROM oauth_tokens`).Scan(&winnerPrefix); err != nil {
		t.Fatalf("winning token: %v", err)
	}
	token, err := repository.FindToken(ctx, winnerPrefix)
	if err != nil || token.Token.Hash != sha256.Sum256([]byte(winnerPrefix)) || token.Grant.ID != *relinked.Code.GrantID || token.Client.ID != client.ID || token.User.Email != "alice@example.com" {
		t.Fatalf("find token = %+v, %v", token, err)
	}
	grant := token.Grant
	if wins := concurrentWins(t, func() (bool, error) { return repository.SpendRefreshToken(ctx, token.Token.ID) }); wins != 1 {
		t.Fatalf("refresh token spent %d times concurrently, want 1", wins)
	}

	apps, err := repository.ListConnectedApps(ctx, user.ID, time.Now())
	if err != nil || len(apps) != 0 {
		t.Fatalf("connected apps with only a spent refresh token = %+v, %v; want none", apps, err)
	}
	live := oauth.Token{GrantID: grant.ID, Kind: oauth.TokenKindRefresh, Prefix: "live-prefix", Hash: sha256.Sum256([]byte("live")), ExpiresAt: time.Now().Add(time.Hour)}
	if err := repository.CreateTokens(ctx, []oauth.Token{live}); err != nil {
		t.Fatalf("create tokens: %v", err)
	}
	apps, err = repository.ListConnectedApps(ctx, user.ID, time.Now())
	if err != nil || len(apps) != 1 || apps[0].GrantID != grant.ID || apps[0].Client.Name != "CLI" {
		t.Fatalf("connected apps = %+v, %v; want the grant", apps, err)
	}
	if err := repository.RevokeUserGrant(ctx, user.ID+1, grant.ID); !errors.Is(err, oauth.ErrNotFound) {
		t.Fatalf("revoke by another user = %v, want ErrNotFound", err)
	}
	if err := repository.RevokeUserGrant(ctx, user.ID, grant.ID); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if apps, _ := repository.ListConnectedApps(ctx, user.ID, time.Now()); len(apps) != 0 {
		t.Fatalf("connected apps after revoke = %+v", apps)
	}

	if err := repository.DeleteExpired(ctx, time.Now().Add(2*time.Hour)); err != nil {
		t.Fatalf("delete expired: %v", err)
	}
	var grants, codes int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM oauth_grants), (SELECT count(*) FROM oauth_codes)`).Scan(&grants, &codes); err != nil {
		t.Fatalf("count after cleanup: %v", err)
	}
	if grants != 0 || codes != 0 {
		t.Fatalf("after every token expired: %d grants, %d codes; want the grant and its redeemed code gone", grants, codes)
	}
}

func TestOAuthRepositoryBoundsUnclaimedRequests(t *testing.T) {
	pool := testdatabase.Migrated(t)
	ctx := t.Context()
	user, err := storagepostgres.NewAuthRepository(pool).Users.Create(ctx, auth.NewUser{Email: "alice@example.com", Name: "Alice", PasswordHash: "hash", Role: auth.RoleMember})
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	repository := storagepostgres.NewOAuthRepository(pool)
	hashes := make([][32]byte, 5)
	for index := range hashes {
		hashes[index] = sha256.Sum256([]byte("request-" + strconv.Itoa(index)))
		if err := repository.CreateRequest(ctx, oauth.Request{Hash: hashes[index], Query: "client_id=x", ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
			t.Fatalf("create request %d: %v", index, err)
		}
	}
	if _, err := repository.ClaimRequest(ctx, hashes[0], user.ID, time.Now()); err != nil {
		t.Fatalf("claim the oldest request: %v", err)
	}
	if err := repository.EvictUnclaimedRequests(ctx, 2); err != nil {
		t.Fatalf("evict: %v", err)
	}
	for index, wantKept := range []bool{true, false, false, true, true} {
		_, err := repository.ClaimRequest(ctx, hashes[index], user.ID, time.Now())
		if kept := err == nil; kept != wantKept {
			t.Fatalf("request %d kept = %v, want %v (claimed kept, oldest unclaimed evicted)", index, kept, wantKept)
		}
	}
}

func concurrentWins(t *testing.T, attempt func() (bool, error)) int {
	t.Helper()
	var (
		group sync.WaitGroup
		mutex sync.Mutex
		wins  int
	)
	for range 8 {
		group.Go(func() {
			won, err := attempt()
			if err != nil {
				t.Errorf("attempt: %v", err)
			}
			if won {
				mutex.Lock()
				wins++
				mutex.Unlock()
			}
		})
	}
	group.Wait()
	return wins
}

func TestOAuthRepositoryBoundsPendingDynamicClients(t *testing.T) {
	pool := testdatabase.Migrated(t)
	ctx := t.Context()
	repository := storagepostgres.NewOAuthRepository(pool)
	for index := range 5 {
		if _, err := repository.CreateDynamicClient(ctx, oauth.Client{ClientID: "c" + strconv.Itoa(index), Name: "c", RedirectURIs: []string{"https://a.example/cb"}}); err != nil {
			t.Fatalf("create client %d: %v", index, err)
		}
	}
	if err := repository.EvictPendingDynamicClients(ctx, 3); err != nil {
		t.Fatalf("evict: %v", err)
	}
	for index, wantKept := range []bool{false, false, true, true, true} {
		_, err := repository.FindClient(ctx, "c"+strconv.Itoa(index))
		if kept := err == nil; kept != wantKept {
			t.Fatalf("client c%d kept = %v, want %v (oldest evicted first)", index, kept, wantKept)
		}
	}
	if err := repository.DeletePendingDynamicClients(ctx, time.Now().Add(time.Minute)); err != nil {
		t.Fatalf("delete pending: %v", err)
	}
	if _, err := repository.FindClient(ctx, "c4"); !errors.Is(err, oauth.ErrNotFound) {
		t.Fatalf("pending client after its cutoff = %v, want ErrNotFound", err)
	}
}
