package auth

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestStoredUserAgentIsTrimmedBoundedAndValidUTF8(t *testing.T) {
	cutRune := strings.Repeat("a", maxUserAgentBytes-1) + "é"
	for name, test := range map[string]struct {
		input string
		want  string
	}{
		"kept as sent":            {"Mozilla/5.0 Chrome/131", "Mozilla/5.0 Chrome/131"},
		"surrounding space":       {"  curl/8.7 \t", "curl/8.7"},
		"absent":                  {"", ""},
		"invalid bytes dropped":   {"agent\xff/1", "agent/1"},
		"cut at the byte limit":   {strings.Repeat("x", maxUserAgentBytes+10), strings.Repeat("x", maxUserAgentBytes)},
		"rune split by the limit": {cutRune, strings.Repeat("a", maxUserAgentBytes-1)},
	} {
		t.Run(name, func(t *testing.T) {
			got := SessionClient{UserAgent: test.input}.storedUserAgent()
			if got != test.want {
				t.Fatalf("storedUserAgent() = %q, want %q", got, test.want)
			}
			if !utf8.ValidString(got) {
				t.Fatalf("storedUserAgent() = %q is not valid UTF-8", got)
			}
		})
	}
}

func TestLoginStoresTheClientsUserAgentOnTheSession(t *testing.T) {
	hash, err := HashPassword("correct horse", bytes.NewReader(make([]byte, 16)))
	if err != nil {
		t.Fatalf("HashPassword() error = %v", err)
	}
	sessions := &fakeSessions{}
	users := &fakeUsers{user: User{ID: 7, Email: "admin@example.com", PasswordHash: hash, Role: RoleOwner}}
	service := newServiceForTest(users, sessions, bytes.NewReader(make([]byte, 32)), nil)

	if _, _, err := service.Login(t.Context(), "admin@example.com", "correct horse", SessionClient{UserAgent: " Firefox/133 "}); err != nil {
		t.Fatalf("Login() error = %v", err)
	}
	if len(sessions.creates) != 1 || sessions.creates[0].UserAgent != "Firefox/133" {
		t.Fatalf("created sessions = %+v, want one with user agent Firefox/133", sessions.creates)
	}
}

type memorySessionDirectory struct {
	sessions []Session
	listedAt time.Time
}

func (d *memorySessionDirectory) ListActiveByUserID(_ context.Context, userID int64, now time.Time) ([]Session, error) {
	d.listedAt = now
	var listed []Session
	for _, session := range d.sessions {
		if session.UserID == userID {
			listed = append(listed, session)
		}
	}
	return listed, nil
}

func (d *memorySessionDirectory) DeleteByIDForUser(_ context.Context, userID, sessionID int64) error {
	for i, session := range d.sessions {
		if session.ID == sessionID && session.UserID == userID {
			d.sessions = append(d.sessions[:i], d.sessions[i+1:]...)
			return nil
		}
	}
	return ErrNotFound
}

func (d *memorySessionDirectory) DeleteByUserIDExcept(_ context.Context, userID int64, keep [32]byte) error {
	var kept []Session
	for _, session := range d.sessions {
		if session.UserID != userID || session.TokenHash == keep {
			kept = append(kept, session)
		}
	}
	d.sessions = kept
	return nil
}

func remainingSessionIDs(d *memorySessionDirectory) []int64 {
	ids := make([]int64, 0, len(d.sessions))
	for _, session := range d.sessions {
		ids = append(ids, session.ID)
	}
	return ids
}

func TestRevokeEndsAnotherSessionButRefusesTheCurrentOne(t *testing.T) {
	current := Session{ID: 1, UserID: 5, TokenHash: [32]byte{1}}
	directory := &memorySessionDirectory{sessions: []Session{current, {ID: 2, UserID: 5, TokenHash: [32]byte{2}}}}
	service := NewAccountSessions(directory, &fakeClock{now: serviceTestNow})

	if err := service.Revoke(t.Context(), 5, current, 1); !errors.Is(err, ErrCurrentSession) {
		t.Fatalf("Revoke(current) error = %v, want ErrCurrentSession", err)
	}
	if got := remainingSessionIDs(directory); len(got) != 2 {
		t.Fatalf("sessions after refused revoke = %v, want both", got)
	}

	if err := service.Revoke(t.Context(), 5, current, 2); err != nil {
		t.Fatalf("Revoke(other) error = %v", err)
	}
	if got := remainingSessionIDs(directory); len(got) != 1 || got[0] != 1 {
		t.Fatalf("sessions after revoke = %v, want [1]", got)
	}

	if err := service.Revoke(t.Context(), 5, current, 2); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Revoke(missing) error = %v, want ErrNotFound", err)
	}
}

func TestRevokeOthersKeepsTheCurrentSessionAndOtherUsers(t *testing.T) {
	current := Session{ID: 1, UserID: 5, TokenHash: [32]byte{1}}
	directory := &memorySessionDirectory{sessions: []Session{
		current,
		{ID: 2, UserID: 5, TokenHash: [32]byte{2}},
		{ID: 3, UserID: 9, TokenHash: [32]byte{3}},
	}}

	if err := NewAccountSessions(directory, nil).RevokeOthers(t.Context(), 5, current); err != nil {
		t.Fatalf("RevokeOthers() error = %v", err)
	}
	if got := remainingSessionIDs(directory); len(got) != 2 || got[0] != 1 || got[1] != 3 {
		t.Fatalf("sessions after RevokeOthers = %v, want [1 3]", got)
	}
}

func TestListAsksForSessionsLiveAtTheClocksNow(t *testing.T) {
	directory := &memorySessionDirectory{sessions: []Session{{ID: 1, UserID: 5}, {ID: 2, UserID: 9}}}

	sessions, err := NewAccountSessions(directory, &fakeClock{now: serviceTestNow}).List(t.Context(), 5)
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(sessions) != 1 || sessions[0].ID != 1 {
		t.Fatalf("List() = %+v, want only session 1", sessions)
	}
	if !directory.listedAt.Equal(serviceTestNow) {
		t.Fatalf("listed at %v, want the clock's %v", directory.listedAt, serviceTestNow)
	}
}
