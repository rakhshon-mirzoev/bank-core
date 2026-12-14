package auth

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

var testSecret = []byte("0123456789abcdef0123456789abcdef")

func newTestManager(t *testing.T, now time.Time) *TokenManager {
	t.Helper()
	m, err := NewTokenManager(TokenConfig{Secret: testSecret, Issuer: "bank-core", Audience: "bank-core-api", TTL: 15 * time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	m.now = func() time.Time { return now }
	return m
}

func TestIssueAndParse(t *testing.T) {
	now := time.Now()
	m := newTestManager(t, now)
	cid := int64(42)

	token, exp, err := m.Issue(Principal{UserID: 7, Role: "customer", CustomerID: &cid})
	if err != nil {
		t.Fatal(err)
	}
	if !exp.Equal(now.Add(15 * time.Minute)) {
		t.Errorf("expiresAt = %v", exp)
	}

	p, err := m.Parse(token)
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if p.UserID != 7 || p.Role != "customer" || p.CustomerID == nil || *p.CustomerID != 42 {
		t.Errorf("principal = %+v", p)
	}
}

func TestParseRejects(t *testing.T) {
	now := time.Now()
	m := newTestManager(t, now)
	valid, _, err := m.Issue(Principal{UserID: 1, Role: "admin"})
	if err != nil {
		t.Fatal(err)
	}

	other, err := NewTokenManager(TokenConfig{Secret: []byte(strings.Repeat("x", 32)), Issuer: "bank-core", Audience: "bank-core-api", TTL: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	foreign, _, _ := other.Issue(Principal{UserID: 1, Role: "admin"})

	none, _ := jwt.NewWithClaims(jwt.SigningMethodNone, jwt.MapClaims{
		"sub": "1", "role": "admin", "iss": "bank-core", "aud": "bank-core-api",
		"exp": now.Add(time.Hour).Unix(),
	}).SignedString(jwt.UnsafeAllowNoneSignatureType)

	wrongIssuer := newTestManager(t, now)
	wrongIssuer.cfg.Issuer = "evil"
	evil, _, _ := wrongIssuer.Issue(Principal{UserID: 1, Role: "admin"})

	parts := strings.Split(valid, ".")
	tampered := parts[0] + "." + parts[1] + "x." + parts[2]

	expired := newTestManager(t, now.Add(16*time.Minute))

	cases := map[string]struct {
		m     *TokenManager
		token string
	}{
		"garbage":       {m, "not-a-jwt"},
		"foreign key":   {m, foreign},
		"alg none":      {m, none},
		"wrong issuer":  {m, evil},
		"tampered body": {m, tampered},
		"expired":       {expired, valid},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := tc.m.Parse(tc.token); !errors.Is(err, ErrInvalidToken) {
				t.Fatalf("Parse() error = %v, want ErrInvalidToken", err)
			}
		})
	}
}

func TestNewTokenManagerRejectsShortSecret(t *testing.T) {
	if _, err := NewTokenManager(TokenConfig{Secret: []byte("short"), TTL: time.Minute}); err == nil {
		t.Fatal("want error for short secret")
	}
}
