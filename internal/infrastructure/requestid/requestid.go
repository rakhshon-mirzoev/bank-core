// Package requestid хранит идентификатор запроса в context.Context.
// Пакет без зависимостей: его используют и HTTP-middleware, и логирование,
// а позже — фоновые задачи.
package requestid

import (
	"context"
	"crypto/rand"
)

const Header = "X-Request-ID"

const maxLen = 64

type ctxKey struct{}

func With(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, ctxKey{}, id)
}

func From(ctx context.Context) (string, bool) {
	id, ok := ctx.Value(ctxKey{}).(string)
	return id, ok
}

func New() string {
	return rand.Text()
}

func Valid(id string) bool {
	if id == "" || len(id) > maxLen {
		return false
	}
	for i := range len(id) {
		c := id[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '_', c == '.':
		default:
			return false
		}
	}
	return true
}
