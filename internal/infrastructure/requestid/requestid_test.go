package requestid

import (
	"context"
	"strings"
	"testing"
)

func TestValid(t *testing.T) {
	cases := map[string]bool{
		"abc-123_DEF.4":           true,
		New():                     true,
		"":                        false,
		strings.Repeat("a", 64):   true,
		strings.Repeat("a", 65):   false,
		"line\nbreak":             false,
		`quote"`:                  false,
		"пробел и кириллица":      false,
		"a b":                     false,
		"injected\r\nlevel=ERROR": false,
	}
	for id, want := range cases {
		if got := Valid(id); got != want {
			t.Errorf("Valid(%q) = %v, want %v", id, got, want)
		}
	}
}

func TestContextRoundTrip(t *testing.T) {
	if _, ok := From(context.Background()); ok {
		t.Fatal("empty ctx must not contain id")
	}
	id, ok := From(With(context.Background(), "x1"))
	if !ok || id != "x1" {
		t.Fatalf("From() = %q, %v", id, ok)
	}
}
