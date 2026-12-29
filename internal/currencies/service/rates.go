package service

import (
	"context"
	"fmt"
	"math/big"
	"regexp"

	"github.com/rakhshon-mirzoev/bank-core/internal/currencies/model"
)

var ratePattern = regexp.MustCompile(`^[0-9]{1,10}(\.[0-9]{1,10})?$`)

type RateRepository interface {
	IsActive(ctx context.Context, currency string) (bool, error)
	Save(ctx context.Context, rate model.ExchangeRate) (model.ExchangeRate, error)
}

type RateService struct {
	r RateRepository
}

func NewRateService(r RateRepository) *RateService {
	return &RateService{r: r}
}

func (s *RateService) SetRate(ctx context.Context, rate model.ExchangeRate) (model.ExchangeRate, error) {
	if err := checkRate(rate); err != nil {
		return model.ExchangeRate{}, fmt.Errorf("set rate: %w", err)
	}

	active, err := s.r.IsActive(ctx, rate.CurrencyCode)
	if err != nil {
		return model.ExchangeRate{}, fmt.Errorf("set rate: %w", err)
	}
	if !active {
		return model.ExchangeRate{}, fmt.Errorf("set rate: %w", model.ErrCurrencyNotActive)
	}

	saved, err := s.r.Save(ctx, rate)
	if err != nil {
		return model.ExchangeRate{}, fmt.Errorf("set rate: %w", err)
	}
	return saved, nil
}

func checkRate(rate model.ExchangeRate) error {
	if rate.CurrencyCode == model.BaseCurrency {
		return model.ErrBaseCurrency
	}
	buy, err := parseRate(rate.BuyRate)
	if err != nil {
		return err
	}
	sell, err := parseRate(rate.SellRate)
	if err != nil {
		return err
	}
	if sell.Cmp(buy) < 0 {
		return model.ErrSellBelowBuy
	}
	return nil
}

func parseRate(s string) (*big.Rat, error) {
	if !ratePattern.MatchString(s) {
		return nil, model.ErrInvalidRate
	}
	rate, ok := new(big.Rat).SetString(s)
	if !ok || rate.Sign() <= 0 {
		return nil, model.ErrInvalidRate
	}
	return rate, nil
}
