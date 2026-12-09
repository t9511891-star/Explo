package auth

import (
	"testing"
	"time"
)

func TestFixedWindowRateLimiterCapsDistinctKeysAndReclaimsExpiredEntries(t *testing.T) {
	limiter := NewFixedWindowRateLimiter(2, time.Minute)
	limiter.maxKeys = 1
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	limiter.now = func() time.Time { return now }

	if !limiter.Allow("client-a:user-a") {
		t.Fatal("first key should be allowed")
	}
	if limiter.Allow("client-b:user-b") {
		t.Fatal("new key should be rejected when the limiter is full")
	}
	if !limiter.Allow("client-a:user-a") {
		t.Fatal("existing key should continue to use its own window")
	}
	if len(limiter.attempts) != 1 {
		t.Fatalf("limiter retained %d keys, want 1", len(limiter.attempts))
	}

	now = now.Add(2 * time.Minute)
	if !limiter.Allow("client-b:user-b") {
		t.Fatal("expired keys should be reclaimed for a new client")
	}
	if len(limiter.attempts) != 1 {
		t.Fatalf("limiter retained %d keys after cleanup, want 1", len(limiter.attempts))
	}
}
