package service

import (
	"testing"
	"time"
)

func TestRetryDelay(t *testing.T) {
	for attempts, want := range map[int]time.Duration{
		0:    10 * time.Second,
		1:    20 * time.Second,
		3:    80 * time.Second,
		8:    2560 * time.Second,
		9:    time.Hour,
		1000: time.Hour,
	} {
		if got := retryDelay(attempts); got != want {
			t.Errorf("retryDelay(%d) = %v, want %v", attempts, got, want)
		}
	}
}
