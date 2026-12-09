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
	maxKeys int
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
	return &FixedWindowRateLimiter{limit: limit, maxKeys: 10000, window: window, now: time.Now, attempts: make(map[string]attemptWindow)}
}

func (l *FixedWindowRateLimiter) Allow(key string) bool {
	if l == nil || key == "" { return false }
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	entry, ok := l.attempts[key]
	if !ok {
		maxKeys := l.maxKeys
		if maxKeys < 1 {
			maxKeys = 10000
		}
		if len(l.attempts) >= maxKeys {
			for existingKey, existing := range l.attempts {
				if now.Sub(existing.start) >= l.window || now.Before(existing.start) {
					delete(l.attempts, existingKey)
				}
			}
			if len(l.attempts) >= maxKeys {
				// Fail closed rather than allowing attacker-controlled unique
				// keys to grow the in-memory limiter without bound.
				return false
			}
		}
		entry = attemptWindow{start: now}
	} else if now.Sub(entry.start) >= l.window || now.Before(entry.start) {
		entry = attemptWindow{start: now}
	}
	if entry.count >= l.limit {
		l.attempts[key] = entry
		return false
	}
	entry.count++
	l.attempts[key] = entry
	return true
}
