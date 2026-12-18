package app

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

type fakePinger struct{ err error }

func (f fakePinger) Ping(context.Context) error { return f.err }

func TestHealth(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))

	cases := []struct {
		name    string
		handler http.HandlerFunc
		want    int
	}{
		{"healthz", healthz, http.StatusOK},
		{"readyz ok", readyz(fakePinger{}, logger), http.StatusOK},
		{"readyz db down", readyz(fakePinger{err: errors.New("down")}, logger), http.StatusServiceUnavailable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			tc.handler(rec, httptest.NewRequest(http.MethodGet, "/", nil))
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d", rec.Code, tc.want)
			}
		})
	}
}
