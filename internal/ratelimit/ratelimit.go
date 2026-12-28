package ratelimit

import (
	"sync"
	"time"
)

type entry struct {
	count   int
	expires time.Time
}

type Limiter struct {
	limit     int
	window    time.Duration
	mu        sync.Mutex
	entries   map[string]entry
	nextSweep time.Time
}

func New(limit int, window time.Duration) *Limiter {
	return &Limiter{
		limit:   limit,
		window:  window,
		entries: make(map[string]entry),
	}
}

func (l *Limiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := time.Now()
	l.sweep(now)

	e := l.entries[key]
	if !now.Before(e.expires) {
		e = entry{expires: now.Add(l.window)}
	}
	if e.count >= l.limit {
		return false
	}
	e.count++
	l.entries[key] = e
	return true
}

func (l *Limiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, key)
}

func (l *Limiter) sweep(now time.Time) {
	if now.Before(l.nextSweep) {
		return
	}
	for key, e := range l.entries {
		if !now.Before(e.expires) {
			delete(l.entries, key)
		}
	}
	l.nextSweep = now.Add(l.window)
}
