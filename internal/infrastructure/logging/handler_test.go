package logging

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"testing"

	"github.com/rakhshon-mirzoev/bank-core/internal/infrastructure/requestid"
)

func decode(t *testing.T, buf *bytes.Buffer) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(buf.Bytes(), &m); err != nil {
		t.Fatalf("decode log %q: %v", buf.String(), err)
	}
	return m
}

func TestContextHandlerAddsRequestID(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(NewContextHandler(slog.NewJSONHandler(&buf, nil)))

	logger.InfoContext(requestid.With(context.Background(), "req-1"), "hello")

	if got := decode(t, &buf)["request_id"]; got != "req-1" {
		t.Fatalf("request_id = %v, want req-1", got)
	}
}

func TestContextHandlerSurvivesWith(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(NewContextHandler(slog.NewJSONHandler(&buf, nil))).With("component", "test")

	logger.InfoContext(requestid.With(context.Background(), "req-2"), "hello")

	m := decode(t, &buf)
	if m["request_id"] != "req-2" || m["component"] != "test" {
		t.Fatalf("log = %v, want request_id and component", m)
	}
}

func TestContextHandlerWithoutID(t *testing.T) {
	var buf bytes.Buffer
	slog.New(NewContextHandler(slog.NewJSONHandler(&buf, nil))).Info("hello")

	if _, ok := decode(t, &buf)["request_id"]; ok {
		t.Fatal("request_id must be absent when ctx has none")
	}
}
