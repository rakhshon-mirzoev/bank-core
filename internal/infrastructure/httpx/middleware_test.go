package httpx

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rakhshon-mirzoev/bank-core/internal/infrastructure/logging"
	"github.com/rakhshon-mirzoev/bank-core/internal/infrastructure/requestid"
)

// newLogger пишет JSON-логи в буфер через тот же ContextHandler, что и в проде.
func newLogger() (*slog.Logger, *bytes.Buffer) {
	var buf bytes.Buffer
	return slog.New(logging.NewContextHandler(slog.NewJSONHandler(&buf, nil))), &buf
}

func logLines(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if line == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("decode %q: %v", line, err)
		}
		out = append(out, m)
	}
	return out
}

func findLog(t *testing.T, lines []map[string]any, msg string) map[string]any {
	t.Helper()
	for _, l := range lines {
		if l["msg"] == msg {
			return l
		}
	}
	t.Fatalf("no log %q in %v", msg, lines)
	return nil
}

// stack собирает ту же цепочку, что и в app.routes, вокруг настоящего ServeMux.
func stack(logger *slog.Logger, register func(*http.ServeMux)) http.Handler {
	mux := http.NewServeMux()
	register(mux)
	return Chain(mux, RequestID, AccessLog(logger), Recover(logger))
}

func TestRequestID(t *testing.T) {
	var seen string
	h := RequestID(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		seen, _ = requestid.From(r.Context())
	}))

	cases := []struct {
		name, incoming string
		keep           bool
	}{
		{"generated when absent", "", false},
		{"kept when valid", "client-id-42", true},
		{"replaced when invalid", "bad\nid", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if tc.incoming != "" {
				req.Header.Set(requestid.Header, tc.incoming)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			got := rec.Header().Get(requestid.Header)
			if !requestid.Valid(got) {
				t.Fatalf("response id %q is not valid", got)
			}
			if got != seen {
				t.Fatalf("ctx id %q != response id %q", seen, got)
			}
			if tc.keep && got != tc.incoming {
				t.Fatalf("id = %q, want incoming %q", got, tc.incoming)
			}
			if !tc.keep && got == tc.incoming {
				t.Fatalf("invalid incoming id %q must be replaced", tc.incoming)
			}
		})
	}
}

func TestAccessLog(t *testing.T) {
	logger, buf := newLogger()
	h := stack(logger, func(mux *http.ServeMux) {
		mux.HandleFunc("GET /items/{id}", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("hello")) // без WriteHeader → 200
		})
	})

	req := httptest.NewRequest(http.MethodGet, "/items/42?secret=x", nil)
	req.Header.Set(requestid.Header, "req-77")
	h.ServeHTTP(httptest.NewRecorder(), req)

	l := findLog(t, logLines(t, buf), "http request")
	if l["route"] != "GET /items/{id}" {
		t.Errorf("route = %v, want pattern, not raw path", l["route"])
	}
	if l["status"] != float64(200) || l["bytes"] != float64(5) {
		t.Errorf("status/bytes = %v/%v, want 200/5", l["status"], l["bytes"])
	}
	if l["request_id"] != "req-77" {
		t.Errorf("request_id = %v, want req-77", l["request_id"])
	}
	if strings.Contains(buf.String(), "secret") {
		t.Error("query string must not be logged")
	}
}

func TestAccessLogUnmatched(t *testing.T) {
	logger, buf := newLogger()
	h := stack(logger, func(*http.ServeMux) {})

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/nope", nil))

	l := findLog(t, logLines(t, buf), "http request")
	if l["route"] != "unmatched" || l["status"] != float64(404) {
		t.Errorf("route/status = %v/%v, want unmatched/404", l["route"], l["status"])
	}
}

func TestRecover(t *testing.T) {
	logger, buf := newLogger()
	h := stack(logger, func(mux *http.ServeMux) {
		mux.HandleFunc("GET /boom", func(http.ResponseWriter, *http.Request) { panic("boom") })
	})

	req := httptest.NewRequest(http.MethodGet, "/boom", nil)
	req.Header.Set(requestid.Header, "req-panic")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "boom") {
		t.Error("panic details must not leak to the client")
	}

	lines := logLines(t, buf)
	p := findLog(t, lines, "panic recovered")
	if p["panic"] != "boom" || p["request_id"] != "req-panic" || p["stack"] == "" {
		t.Errorf("panic log = %v", p)
	}
	a := findLog(t, lines, "http request")
	if a["status"] != float64(500) || a["level"] != "ERROR" {
		t.Errorf("access log = %v, want status 500 at ERROR", a)
	}
}

func TestRecoverAfterHeadersSent(t *testing.T) {
	logger, _ := newLogger()
	h := stack(logger, func(mux *http.ServeMux) {
		mux.HandleFunc("GET /partial", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusAccepted)
			panic("late")
		})
	})

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/partial", nil))

	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d: headers were already sent, must stay 202", rec.Code)
	}
}

func TestRecoverRepanicsAbortHandler(t *testing.T) {
	logger, _ := newLogger()
	h := Recover(logger)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic(http.ErrAbortHandler)
	}))

	defer func() {
		if p := recover(); p != http.ErrAbortHandler { //nolint:errorlint // проверяем само значение паники
			t.Fatalf("recovered %v, want http.ErrAbortHandler re-panicked", p)
		}
	}()
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
}

func TestChainOrder(t *testing.T) {
	var order []string
	mw := func(name string) Middleware {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				order = append(order, name)
				next.ServeHTTP(w, r)
			})
		}
	}
	h := Chain(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { order = append(order, "h") }),
		mw("A"), mw("B"), mw("C"))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))

	if got := strings.Join(order, ""); got != "ABCh" {
		t.Fatalf("order = %s, want ABCh", got)
	}
}
