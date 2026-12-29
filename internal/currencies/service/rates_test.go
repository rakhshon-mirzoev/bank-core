package service_test

import (
	"context"
	"errors"
	"log"
	"os"
	"testing"
	"time"

	"github.com/rakhshon-mirzoev/bank-core/internal/currencies/model"
	"github.com/rakhshon-mirzoev/bank-core/internal/currencies/repository"
	"github.com/rakhshon-mirzoev/bank-core/internal/currencies/service"
	"github.com/rakhshon-mirzoev/bank-core/internal/testutil/pgtest"
)

var env *pgtest.Env

func TestMain(m *testing.M) {
	startCtx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	var err error
	env, err = pgtest.Start(startCtx)
	cancel()
	if err != nil {
		log.Fatalf("start test postgres: %v", err)
	}

	code := m.Run()

	if err := env.Close(context.Background()); err != nil {
		log.Printf("close test postgres: %v", err)
	}
	os.Exit(code)
}

func TestSetRate(t *testing.T) {
	pool := pgtest.NewPool(t, env.AppDSN)
	svc := service.NewRateService(repository.NewRateRepository(pool))
	// Валюта есть, а курса у неё ещё нет.
	if _, err := pool.Exec(context.Background(), `DELETE FROM exchange_rates WHERE currency_code = 'RUB'`); err != nil {
		t.Fatal(err)
	}

	for _, currency := range []string{"USD", "RUB"} {
		rate, err := svc.SetRate(context.Background(), model.ExchangeRate{CurrencyCode: currency, BuyRate: "10.80", SellRate: "10.90"})
		if err != nil {
			t.Fatalf("SetRate(%s) error = %v", currency, err)
		}
		if rate.BuyRate != "10.8" || rate.SellRate != "10.9" || time.Since(rate.UpdatedAt).Abs() > time.Minute {
			t.Errorf("unexpected rate: %+v", rate)
		}

		var saved bool
		if err := pool.QueryRow(context.Background(),
			`SELECT buy_rate = 10.80 AND sell_rate = 10.90 FROM exchange_rates WHERE currency_code = $1`, currency,
		).Scan(&saved); err != nil || !saved {
			t.Errorf("%s: saved = %v, error = %v", currency, saved, err)
		}
	}
}

func TestSetRateRejected(t *testing.T) {
	pool := pgtest.NewPool(t, env.AppDSN)
	svc := service.NewRateService(repository.NewRateRepository(pool))
	if _, err := pool.Exec(context.Background(),
		`INSERT INTO currencies (code, name, minor_unit_digits, is_active) VALUES ('EUR', 'Евро', 2, false)`); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name, currency, buy, sell string
		want                      error
	}{
		{"sell below buy", "USD", "10.50", "10.40", model.ErrSellBelowBuy},
		{"zero", "USD", "0", "10.40", model.ErrInvalidRate},
		{"negative", "USD", "-1", "10.40", model.ErrInvalidRate},
		{"empty", "USD", "10.50", "", model.ErrInvalidRate},
		{"fraction", "USD", "1/3", "10.40", model.ErrInvalidRate},
		{"exponent", "USD", "1e5", "1e6", model.ErrInvalidRate},
		{"too precise", "USD", "0.00000000001", "10.40", model.ErrInvalidRate},
		{"base currency", "TJS", "1", "1", model.ErrBaseCurrency},
		{"unknown currency", "XXX", "1", "1", model.ErrCurrencyNotFound},
		{"inactive currency", "EUR", "1", "1", model.ErrCurrencyNotActive},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := svc.SetRate(context.Background(), model.ExchangeRate{CurrencyCode: tt.currency, BuyRate: tt.buy, SellRate: tt.sell})
			if !errors.Is(err, tt.want) {
				t.Errorf("SetRate() error = %v, want %v", err, tt.want)
			}
		})
	}
}
