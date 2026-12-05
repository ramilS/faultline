package ingest

import (
	"testing"
	"time"
)

var limiterBase = time.Date(2026, 7, 15, 12, 0, 0, 0, time.UTC)

func TestLimiterChargesEventCountAndRejectsWhenExhausted(t *testing.T) {
	limiter := NewLimiter()
	info := KeyInfo{PublicKey: "public-key", RateLimitRPS: 1, RateLimitBurst: 10}

	retry, _, ok := limiter.Allow(info, 10, limiterBase)
	if !ok || retry != 0 {
		t.Fatalf("first charge retry = %v, ok = %v, want immediate allow", retry, ok)
	}

	retry, _, ok = limiter.Allow(info, 1, limiterBase)
	if ok {
		t.Fatal("expected rejection once the burst is exhausted")
	}
	if retry <= 0 || retry > time.Second {
		t.Fatalf("retry = %v, want a positive delay near one second", retry)
	}
}

func TestLimiterIsolatesKeys(t *testing.T) {
	limiter := NewLimiter()
	a := KeyInfo{PublicKey: "a", RateLimitRPS: 1, RateLimitBurst: 1}
	b := KeyInfo{PublicKey: "b", RateLimitRPS: 1, RateLimitBurst: 1}

	if _, _, ok := limiter.Allow(a, 1, limiterBase); !ok {
		t.Fatal("first request for a must be allowed")
	}
	if _, _, ok := limiter.Allow(a, 1, limiterBase); ok {
		t.Fatal("second request for a must be rejected")
	}
	if _, _, ok := limiter.Allow(b, 1, limiterBase); !ok {
		t.Fatal("b must have its own bucket")
	}
}

func TestLimiterRebuildsWhenSettingsChange(t *testing.T) {
	limiter := NewLimiter()
	info := KeyInfo{PublicKey: "public-key", RateLimitRPS: 1, RateLimitBurst: 1}

	if _, _, ok := limiter.Allow(info, 1, limiterBase); !ok {
		t.Fatal("first request must be allowed")
	}
	if _, _, ok := limiter.Allow(info, 1, limiterBase); ok {
		t.Fatal("burst of one must reject the second request")
	}

	updated := KeyInfo{PublicKey: "public-key", RateLimitRPS: 5, RateLimitBurst: 5}
	if _, _, ok := limiter.Allow(updated, 1, limiterBase); !ok {
		t.Fatal("changed settings must rebuild the limiter with a fresh burst")
	}
}

func TestLimiterRejectsCostAboveBurst(t *testing.T) {
	limiter := NewLimiter()
	info := KeyInfo{PublicKey: "public-key", RateLimitRPS: 1, RateLimitBurst: 10}

	if _, _, ok := limiter.Allow(info, 11, limiterBase); ok {
		t.Fatal("a cost above the burst can never be satisfied")
	}
}

func TestLimiterSharesTheProjectBudgetAcrossKeys(t *testing.T) {
	limiter := NewLimiter()
	a := KeyInfo{ProjectID: 7, PublicKey: "a", RateLimitRPS: 1000, RateLimitBurst: 1000, ProjectEventsPerMinute: 60}
	b := KeyInfo{ProjectID: 7, PublicKey: "b", RateLimitRPS: 1000, RateLimitBurst: 1000, ProjectEventsPerMinute: 60}

	if _, _, ok := limiter.Allow(a, 40, limiterBase); !ok {
		t.Fatal("a's first 40 events fit the project's 60 per minute")
	}
	retry, scope, ok := limiter.Allow(b, 30, limiterBase)
	if ok || scope != LimitScopeProject {
		t.Fatalf("b's 30 more events: ok = %v, scope = %q, want a project refusal", ok, scope)
	}
	if retry != 10*time.Second {
		t.Fatalf("retry = %v, want the 10 s that refills 10 events at one per second", retry)
	}
	if _, _, ok := limiter.Allow(b, 20, limiterBase); !ok {
		t.Fatal("the refused charge must not have taken b's tokens or the project's remaining 20")
	}
}

func TestLimiterReturnsTheKeysTokensWhenTheProjectRefuses(t *testing.T) {
	limiter := NewLimiter()
	info := KeyInfo{ProjectID: 7, PublicKey: "a", RateLimitRPS: 1, RateLimitBurst: 5, ProjectEventsPerMinute: 3}

	if _, _, ok := limiter.Allow(info, 3, limiterBase); !ok {
		t.Fatal("3 events fit both buckets")
	}
	if _, scope, ok := limiter.Allow(info, 2, limiterBase); ok || scope != LimitScopeProject {
		t.Fatalf("ok = %v, scope = %q, want a project refusal", ok, scope)
	}
	unlimited := info
	unlimited.ProjectEventsPerMinute = 0
	if _, _, ok := limiter.Allow(unlimited, 2, limiterBase); !ok {
		t.Fatal("with the project limit removed the key's last 2 tokens must still be there")
	}
}

func TestLimiterReportsTheKeyScopeWhenTheKeyRefuses(t *testing.T) {
	limiter := NewLimiter()
	info := KeyInfo{ProjectID: 7, PublicKey: "a", RateLimitRPS: 1, RateLimitBurst: 1, ProjectEventsPerMinute: 600}

	if _, _, ok := limiter.Allow(info, 1, limiterBase); !ok {
		t.Fatal("first event must be allowed")
	}
	if _, scope, ok := limiter.Allow(info, 1, limiterBase); ok || scope != LimitScopeKey {
		t.Fatalf("ok = %v, scope = %q, want a key refusal", ok, scope)
	}
}
