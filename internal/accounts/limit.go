package accounts

import (
	"sync"
	"time"
)

const limitWindow = 15 * time.Minute

// limiter counts login attempts per name and per client address.
type limiter struct {
	mu       sync.Mutex
	attempts map[string][]time.Time
}

func newLimiter() *limiter { return &limiter{attempts: map[string][]time.Time{}} }

func (l *limiter) take(key string, maximum int) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	cutoff := time.Now().Add(-limitWindow)
	if len(l.attempts) > 1000 {
		for k, times := range l.attempts {
			if len(times) == 0 || times[len(times)-1].Before(cutoff) {
				delete(l.attempts, k)
			}
		}
	}
	recent := l.attempts[key]
	for len(recent) > 0 && recent[0].Before(cutoff) {
		recent = recent[1:]
	}
	if len(recent) >= maximum {
		l.attempts[key] = recent
		return false
	}
	l.attempts[key] = append(recent, time.Now())
	return true
}

func (l *limiter) forget(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.attempts, key)
}

func (l *limiter) giveBack(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if n := len(l.attempts[key]); n > 0 {
		l.attempts[key] = l.attempts[key][:n-1]
	}
}
