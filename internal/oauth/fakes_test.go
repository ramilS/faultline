package oauth

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/ramilS/faultline/internal/auth"
)

type fakeRepository struct {
	clients     []Client
	requests    []Request
	codes       []Code
	grants      []Grant
	tokens      []Token
	users       map[int64]auth.User
	evictedKeep []int
	requestKeep []int
	nextID      int64
	raceWinner  func(codeID int64)
}

func newFakeRepository() *fakeRepository {
	return &fakeRepository{users: map[int64]auth.User{}}
}

func (f *fakeRepository) id() int64 {
	f.nextID++
	return f.nextID
}

func (f *fakeRepository) FindClient(_ context.Context, clientID string) (Client, error) {
	for _, client := range f.clients {
		if client.ClientID == clientID {
			return client, nil
		}
	}
	return Client{}, ErrNotFound
}

func (f *fakeRepository) clientByRow(id int64) Client {
	for _, client := range f.clients {
		if client.ID == id {
			return client
		}
	}
	panic("no client row")
}

func (f *fakeRepository) SaveMetadataClient(_ context.Context, client Client) (Client, error) {
	for index, existing := range f.clients {
		if existing.ClientID == client.ClientID {
			client.ID = existing.ID
			f.clients[index] = client
			return client, nil
		}
	}
	client.ID = f.id()
	f.clients = append(f.clients, client)
	return client, nil
}

func (f *fakeRepository) CreateDynamicClient(_ context.Context, client Client) (Client, error) {
	client.ID = f.id()
	f.clients = append(f.clients, client)
	return client, nil
}

func (f *fakeRepository) DeletePendingDynamicClients(context.Context, time.Time) error { return nil }

func (f *fakeRepository) EvictPendingDynamicClients(_ context.Context, keep int) error {
	f.evictedKeep = append(f.evictedKeep, keep)
	return nil
}

func (f *fakeRepository) CreateRequest(_ context.Context, request Request) error {
	request.ID = f.id()
	f.requests = append(f.requests, request)
	return nil
}

func (f *fakeRepository) EvictUnclaimedRequests(_ context.Context, keep int) error {
	f.requestKeep = append(f.requestKeep, keep)
	return nil
}

func (f *fakeRepository) ClaimRequest(_ context.Context, hash [32]byte, userID int64, now time.Time) (Request, error) {
	for index, request := range f.requests {
		if request.Hash == hash && now.Before(request.ExpiresAt) && (request.UserID == nil || *request.UserID == userID) {
			f.requests[index].UserID = &userID
			return f.requests[index], nil
		}
	}
	return Request{}, ErrNotFound
}

func (f *fakeRepository) ConsumeRequest(ctx context.Context, hash [32]byte, userID int64, now time.Time) (Request, error) {
	request, err := f.ClaimRequest(ctx, hash, userID, now)
	if err != nil {
		return Request{}, err
	}
	f.requests = slices.DeleteFunc(f.requests, func(candidate Request) bool { return candidate.ID == request.ID })
	return request, nil
}

func (f *fakeRepository) CreateCode(_ context.Context, code Code) error {
	code.ID = f.id()
	f.codes = append(f.codes, code)
	return nil
}

func (f *fakeRepository) FindCode(_ context.Context, hash [32]byte) (CodeRecord, error) {
	for _, code := range f.codes {
		if code.Hash == hash {
			return CodeRecord{Code: code, Client: f.clientByRow(code.ClientRowID), User: f.users[code.UserID]}, nil
		}
	}
	return CodeRecord{}, ErrNotFound
}

func (f *fakeRepository) RedeemCode(_ context.Context, codeID int64, grant Grant, tokens []Token) (bool, error) {
	if f.raceWinner != nil {
		winner := f.raceWinner
		f.raceWinner = nil
		winner(codeID)
	}
	for index, code := range f.codes {
		if code.ID != codeID || code.RedeemedAt != nil {
			continue
		}
		now := time.Now()
		grant.ID = f.id()
		f.grants = append(f.grants, grant)
		f.codes[index].RedeemedAt = &now
		f.codes[index].GrantID = &grant.ID
		for _, token := range tokens {
			token.GrantID = grant.ID
			token.ID = f.id()
			f.tokens = append(f.tokens, token)
		}
		return true, nil
	}
	return false, nil
}

func (f *fakeRepository) grant(id int64) *Grant {
	for index := range f.grants {
		if f.grants[index].ID == id {
			return &f.grants[index]
		}
	}
	return nil
}

func (f *fakeRepository) FindToken(_ context.Context, prefix string) (TokenRecord, error) {
	for _, token := range f.tokens {
		if token.Prefix == prefix {
			grant := *f.grant(token.GrantID)
			return TokenRecord{Token: token, Grant: grant, Client: f.clientByRow(grant.ClientRowID), User: f.users[grant.UserID]}, nil
		}
	}
	return TokenRecord{}, ErrNotFound
}

func (f *fakeRepository) SpendRefreshToken(_ context.Context, tokenID int64) (bool, error) {
	for index, token := range f.tokens {
		if token.ID == tokenID && token.SpentAt == nil {
			now := time.Now()
			f.tokens[index].SpentAt = &now
			return true, nil
		}
	}
	return false, nil
}

func (f *fakeRepository) CreateTokens(_ context.Context, tokens []Token) error {
	for _, token := range tokens {
		token.ID = f.id()
		f.tokens = append(f.tokens, token)
	}
	return nil
}

func (f *fakeRepository) TouchGrant(_ context.Context, grantID int64) error {
	now := time.Now()
	f.grant(grantID).LastUsedAt = &now
	return nil
}

func (f *fakeRepository) RevokeGrant(_ context.Context, grantID int64) error {
	now := time.Now()
	f.grant(grantID).RevokedAt = &now
	return nil
}

func (f *fakeRepository) RevokeUserGrant(ctx context.Context, userID, grantID int64) error {
	grant := f.grant(grantID)
	if grant == nil || grant.UserID != userID {
		return ErrNotFound
	}
	return f.RevokeGrant(ctx, grantID)
}

func (f *fakeRepository) ListConnectedApps(context.Context, int64, time.Time) ([]ConnectedApp, error) {
	return nil, errors.New("not used")
}

func (f *fakeRepository) DeleteExpired(context.Context, time.Time) error { return nil }

type fakeFetcher struct {
	documents map[string]string
	fetched   []string
}

func (f *fakeFetcher) Fetch(_ context.Context, documentURL string) ([]byte, error) {
	f.fetched = append(f.fetched, documentURL)
	body, ok := f.documents[documentURL]
	if !ok {
		return nil, errors.New("connection refused")
	}
	return []byte(body), nil
}
