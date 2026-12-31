package telegrambot

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ramilS/faultline/internal/access"
	"github.com/ramilS/faultline/internal/auth"
	"github.com/ramilS/faultline/internal/issue"
	"github.com/ramilS/faultline/internal/notify"
)

const (
	instanceToken = "111111111:AAEhBP0av28fsJz-2kqEs_a1b2c3d4e5f6g"
	channelToken  = "222222222:AAEhBP0av28fsJz-2kqEs_a1b2c3d4e5f6h"
	instanceBotID = int64(111111111)
	channelBotID  = int64(222222222)
)

type apiCall struct {
	token  string
	method string
	body   map[string]any
}

// fakeBotAPI is a Bot API server: getUpdates hands out queued updates past
// the requested offset, every other method answers ok unless failWith says
// otherwise.
type fakeBotAPI struct {
	server *httptest.Server

	mu       sync.Mutex
	calls    []apiCall
	updates  map[string][]Update
	failWith map[string]string
	username string
}

func newFakeBotAPI(t *testing.T) *fakeBotAPI {
	t.Helper()
	fake := &fakeBotAPI{updates: map[string][]Update{}, failWith: map[string]string{}, username: "faultline_test_bot"}
	fake.server = httptest.NewServer(http.HandlerFunc(fake.serve))
	t.Cleanup(fake.server.Close)
	return fake
}

func (f *fakeBotAPI) serve(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/bot")
	token, method, _ := strings.Cut(path, "/")
	raw, _ := io.ReadAll(r.Body)
	var body map[string]any
	_ = json.Unmarshal(raw, &body)

	f.mu.Lock()
	f.calls = append(f.calls, apiCall{token: token, method: method, body: body})
	failure := f.failWith[method]
	var result any = true
	switch method {
	case "getMe":
		result = User{ID: 1, IsBot: true, Username: f.username}
	case "getUpdates":
		offset := int64(body["offset"].(float64))
		pending := []Update{}
		for _, update := range f.updates[token] {
			if update.UpdateID >= offset {
				pending = append(pending, update)
			}
		}
		result = pending
	}
	f.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	if failure != "" {
		code, description, _ := strings.Cut(failure, " ")
		w.WriteHeader(map[string]int{"409": http.StatusConflict, "400": http.StatusBadRequest, "429": http.StatusTooManyRequests}[code])
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "description": description, "parameters": map[string]int{"retry_after": 3}})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": result})
}

func (f *fakeBotAPI) queue(token string, updates ...Update) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.updates[token] = append(f.updates[token], updates...)
}

func (f *fakeBotAPI) callsOf(method string) []apiCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	var matching []apiCall
	for _, call := range f.calls {
		if call.method == method {
			matching = append(matching, call)
		}
	}
	return matching
}

func (f *fakeBotAPI) api(token string) *botAPI {
	return &botAPI{base: f.server.URL, token: token, client: f.server.Client()}
}

type memoryStore struct {
	mu        sync.Mutex
	bots      []Bot
	polls     map[int64]*memoryPoll
	codes     map[string]memoryCode
	links     map[int64]Link
	codeCalls int
}

type memoryPoll struct {
	offset int64
	owner  string
	until  time.Time
}

type memoryCode struct {
	userID    int64
	expiresAt time.Time
}

func newMemoryStore() *memoryStore {
	return &memoryStore{polls: map[int64]*memoryPoll{}, codes: map[string]memoryCode{}, links: map[int64]Link{}}
}

func (m *memoryStore) ChannelBots(context.Context) ([]Bot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.bots), nil
}

func (m *memoryStore) AcquirePoll(_ context.Context, botID int64, owner string, now, until time.Time) (int64, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	poll, ok := m.polls[botID]
	if !ok {
		poll = &memoryPoll{}
		m.polls[botID] = poll
	}
	if poll.owner != "" && poll.owner != owner && poll.until.After(now) {
		return 0, false, nil
	}
	poll.owner, poll.until = owner, until
	return poll.offset, true, nil
}

func (m *memoryStore) SaveOffset(_ context.Context, botID int64, owner string, offset int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if poll := m.polls[botID]; poll != nil && poll.owner == owner {
		poll.offset = offset
	}
	return nil
}

func (m *memoryStore) ConsumeLinkCode(_ context.Context, codeHash []byte, now time.Time) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	code, ok := m.codes[string(codeHash)]
	delete(m.codes, string(codeHash))
	if !ok || !now.Before(code.expiresAt) {
		return 0, ErrInvalidCode
	}
	return code.userID, nil
}

func (m *memoryStore) SaveLink(_ context.Context, userID int64, account Account) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, link := range m.links {
		if link.Account.ID == account.ID && id != userID {
			delete(m.links, id)
		}
	}
	m.links[userID] = Link{Account: account, NotifyAssigned: true}
	return nil
}

func (m *memoryStore) LinkedUser(_ context.Context, telegramUserID int64) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for userID, link := range m.links {
		if link.Account.ID == telegramUserID {
			return userID, nil
		}
	}
	return 0, ErrNotLinked
}

func (m *memoryStore) ReplaceLinkCode(_ context.Context, userID int64, codeHash []byte, expiresAt time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.codeCalls++
	for hash, code := range m.codes {
		if code.userID == userID {
			delete(m.codes, hash)
		}
	}
	m.codes[string(codeHash)] = memoryCode{userID: userID, expiresAt: expiresAt}
	return nil
}

func (m *memoryStore) Link(_ context.Context, userID int64) (Link, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	link, ok := m.links[userID]
	if !ok {
		return Link{}, ErrNotLinked
	}
	return link, nil
}

func (m *memoryStore) Unlink(_ context.Context, userID int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.links, userID)
	return nil
}

func (m *memoryStore) SetPreferences(_ context.Context, userID int64, notifyAssigned bool, projectIDs []int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	link, ok := m.links[userID]
	if !ok {
		return ErrNotLinked
	}
	link.NotifyAssigned, link.ProjectIDs = notifyAssigned, projectIDs
	m.links[userID] = link
	return nil
}

type memoryUsers map[int64]auth.User

func (m memoryUsers) FindByID(_ context.Context, id int64) (auth.User, error) {
	user, ok := m[id]
	if !ok {
		return auth.User{}, auth.ErrNotFound
	}
	return user, nil
}

// groupAccess is access.Repository: the projects each user reaches through
// groups.
type groupAccess map[int64][]int64

func (g groupAccess) ProjectIDsForUser(_ context.Context, userID int64) ([]int64, error) {
	return g[userID], nil
}

// memoryIssues applies a status inside a scope the way the issue repository
// does: an issue outside the scope is not found.
type memoryIssues struct {
	mu       sync.Mutex
	projects map[int64]int64
	statuses map[int64]issue.Status
	actors   []issue.Actor
}

func (m *memoryIssues) SetStatus(_ context.Context, scope access.Scope, actor issue.Actor, id int64, status issue.Status) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	projectID, ok := m.projects[id]
	if !ok || (!scope.IsUnrestricted() && !slices.Contains(scope.ProjectIDs(), projectID)) {
		return issue.ErrNotFound
	}
	m.statuses[id] = status
	m.actors = append(m.actors, actor)
	return nil
}

func (m *memoryIssues) status(id int64) issue.Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.statuses[id]
}

func newSigner(t *testing.T) *notify.CallbackSigner {
	t.Helper()
	signer, err := notify.NewCallbackSigner(bytes.Repeat([]byte{3}, notify.CallbackKeyBytes))
	if err != nil {
		t.Fatal(err)
	}
	return signer
}
