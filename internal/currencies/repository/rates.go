package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rakhshon-mirzoev/bank-core/internal/currencies/model"
	"github.com/rakhshon-mirzoev/bank-core/internal/infrastructure/postgres"
)

type RateRepository struct {
	pool *pgxpool.Pool
}

func NewRateRepository(pool *pgxpool.Pool) *RateRepository {
	return &RateRepository{pool: pool}
}

func (r *RateRepository) IsActive(ctx context.Context, currency string) (bool, error) {
	var active bool
	err := postgres.Executor(ctx, r.pool).QueryRow(ctx,
		`SELECT is_active FROM currencies WHERE code = $1`, currency,
	).Scan(&active)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, model.ErrCurrencyNotFound
	}
	if err != nil {
		return false, fmt.Errorf("get currency: %w", err)
	}
	return active, nil
}

func (r *RateRepository) Save(ctx context.Context, rate model.ExchangeRate) (model.ExchangeRate, error) {
	err := postgres.Executor(ctx, r.pool).QueryRow(ctx, `
		INSERT INTO exchange_rates (currency_code, buy_rate, sell_rate)
		VALUES ($1, $2, $3)
		ON CONFLICT (currency_code) DO UPDATE
		SET buy_rate = EXCLUDED.buy_rate, sell_rate = EXCLUDED.sell_rate, updated_at = now()
		RETURNING trim_scale(buy_rate)::text, trim_scale(sell_rate)::text, updated_at
	`, rate.CurrencyCode, rate.BuyRate, rate.SellRate,
	).Scan(&rate.BuyRate, &rate.SellRate, &rate.UpdatedAt)
	if err != nil {
		return model.ExchangeRate{}, fmt.Errorf("save exchange rate: %w", err)
	}
	return rate, nil
}
