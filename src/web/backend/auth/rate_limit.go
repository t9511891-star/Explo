package auth

import (
	"sync"
	"time"
)

// FixedWindowRateLimiter bounds repeated authentication attempts per key.
// The caller should include both the remote address and normalized username.
type FixedWindowRateLimiter struct {
	mu sync.Mutex
	window time.Duration
	limit int
	now func() time.Time
	attempts map[string]attemptWindow
}

type attemptWindow struct {
	start time.Time
	count int
}

func NewFixedWindowRateLimiter(limit int, window time.Duration) *FixedWindowRateLimiter {
	if limit < 1 { limit = 5 }
	if window <= 0 { window = 15 * time.Minute }
	return &FixedWindowRateLimiter{limit: limit, window: window, now: time.Now, attempts: make(map[string]attemptWindow)}
}

func (l *FixedWindowRateLimiter) Allow(key string) bool {
	if l == nil || key == "" { return false }
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	entry, ok := l.attempts[key]
	if !ok || now.Sub(entry.start) >= l.window || now.Before(entry.start) {
		entry = attemptWindow{start: now}
	}
	if entry.count >= l.limit {
		l.attempts[key] = entry
		return false
	}
	entry.count++
	l.attempts[key] = entry
	// Bound memory use if many distinct usernames or addresses are submitted.
	if len(l.attempts) > 10000 {
		for k, v := range l.attempts {
			if now.Sub(v.start) >= l.window { delete(l.attempts, k) }
		}
	}
	return true
}
