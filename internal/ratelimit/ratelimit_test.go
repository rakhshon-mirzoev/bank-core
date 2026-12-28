package ratelimit

import (
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestAllow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := New(2, time.Minute)

		for i := range 2 {
			if !l.Allow("ali") {
				t.Fatalf("attempt %d must be allowed", i+1)
			}
		}
		if l.Allow("ali") {
			t.Error("third attempt must be rejected")
		}
		if !l.Allow("vali") {
			t.Error("another key must not be affected")
		}

		time.Sleep(time.Minute)
		if !l.Allow("ali") {
			t.Error("attempt after the window must be allowed")
		}
		if len(l.entries) != 1 {
			t.Errorf("entries = %d, want 1: expired keys must be removed", len(l.entries))
		}
	})
}

func TestReset(t *testing.T) {
	l := New(1, time.Minute)
	l.Allow("ali")
	l.Reset("ali")

	if !l.Allow("ali") {
		t.Error("attempt after reset must be allowed")
	}
}

func TestAllowConcurrent(t *testing.T) {
	l := New(5, time.Minute)

	var allowed atomic.Int64
	var wg sync.WaitGroup
	for range 1000 {
		wg.Go(func() {
			if l.Allow("ali") {
				allowed.Add(1)
			}
		})
	}
	wg.Wait()

	if got := allowed.Load(); got != 5 {
		t.Errorf("allowed = %d, want 5", got)
	}
}
