package auth

import (
	"sync"
	"time"
)

const limitWindow = 15 * time.Minute

// Limiter counts failures per key within 15 minutes and then blocks that key
// for 15 minutes. What a key is decides what is limited: account and address
// for passwords, the account alone for one-time codes (design 7.3).
type Limiter struct {
	max int
	now func() time.Time

	mu   sync.Mutex
	keys map[string]*limitState
}

type limitState struct {
	failures     []time.Time
	blockedUntil time.Time
}

func NewLimiter(max int, now func() time.Time) *Limiter {
	return &Limiter{max: max, now: now, keys: map[string]*limitState{}}
}

func (l *Limiter) Allowed(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	s := l.keys[key]
	return s == nil || !l.now().Before(s.blockedUntil)
}

func (l *Limiter) Fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.dropStale(now)
	s := l.keys[key]
	if s == nil {
		s = &limitState{}
		l.keys[key] = s
	}
	s.failures = append(recent(s.failures, now), now)
	if len(s.failures) >= l.max {
		s.blockedUntil = now.Add(limitWindow)
		s.failures = nil
	}
}

func (l *Limiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.keys, key)
}

// dropStale keeps the map from growing when someone tries many names.
func (l *Limiter) dropStale(now time.Time) {
	for key, s := range l.keys {
		if !now.Before(s.blockedUntil) && len(recent(s.failures, now)) == 0 {
			delete(l.keys, key)
		}
	}
}

func recent(failures []time.Time, now time.Time) []time.Time {
	for len(failures) > 0 && now.Sub(failures[0]) >= limitWindow {
		failures = failures[1:]
	}
	return failures
}
