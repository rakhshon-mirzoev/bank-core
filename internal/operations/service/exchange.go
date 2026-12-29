package service

import (
	"context"
	"errors"
	"fmt"
	"math/big"

	ledgermodel "github.com/rakhshon-mirzoev/bank-core/internal/ledger/model"
	"github.com/rakhshon-mirzoev/bank-core/internal/operations/model"
)

type ExchangeRepository interface {
	LockAccounts(ctx context.Context, ids ...int64) (map[int64]model.Account, error)
	Rates(ctx context.Context, currency string) (model.Rates, error)
	CreateExchange(ctx context.Context, ex model.Exchange) (model.Exchange, error)
	ClaimKey(ctx context.Context, userID int64, key string) (bool, error)
	LinkKey(ctx context.Context, userID int64, key string, operationID int64) error
	ExchangeByKey(ctx context.Context, userID int64, key string) (model.Exchange, error)
}

type ExchangeService struct {
	r      ExchangeRepository
	ledger Ledger
	tx     TxManager
}

func NewExchangeService(r ExchangeRepository, ledger Ledger, tx TxManager) *ExchangeService {
	return &ExchangeService{r: r, ledger: ledger, tx: tx}
}

type ExchangeInput struct {
	UserID               int64
	IdempotencyKey       string
	CustomerID           int64
	SourceAccountID      int64
	DestinationAccountID int64
	AmountMinor          int64
}

func (s *ExchangeService) Exchange(ctx context.Context, in ExchangeInput) (model.Exchange, error) {
	if in.AmountMinor <= 0 || in.AmountMinor > ledgermodel.MaxAmountMinor {
		return model.Exchange{}, fmt.Errorf("exchange: %w", model.ErrInvalidAmount)
	}

	if in.SourceAccountID == in.DestinationAccountID {
		return model.Exchange{}, fmt.Errorf("exchange: %w", model.ErrSameAccount)
	}

	var ex model.Exchange
	err := s.tx.WithinTx(ctx, func(ctx context.Context) error {
		claimed, err := s.r.ClaimKey(ctx, in.UserID, in.IdempotencyKey)
		if err != nil {
			return err
		}
		if !claimed {
			ex, err = s.replay(ctx, in)
			return err
		}
		accounts, err := s.r.LockAccounts(ctx, in.SourceAccountID, in.DestinationAccountID)
		if err != nil {
			return err
		}

		source, destination := accounts[in.SourceAccountID], accounts[in.DestinationAccountID]
		if err := checkExchange(in.CustomerID, source, destination); err != nil {
			return err
		}

		received, rate, err := s.quote(ctx, source.CurrencyCode, destination.CurrencyCode, in.AmountMinor)
		if err != nil {
			return err
		}

		ex, err = s.r.CreateExchange(ctx, model.Exchange{
			SourceAccountID:        source.ID,
			DestinationAccountID:   destination.ID,
			SourceAmountMinor:      in.AmountMinor,
			DestinationAmountMinor: received,
			Rate:                   rate,
		})
		if err != nil {
			return err
		}
		if err := s.r.LinkKey(ctx, in.UserID, in.IdempotencyKey, ex.ID); err != nil {
			return err
		}
		return s.post(ctx, ex, source.CurrencyCode, destination.CurrencyCode)
	})
	if err != nil {
		return model.Exchange{}, fmt.Errorf("exchange: %w", err)
	}
	return ex, nil
}

func (s *ExchangeService) quote(ctx context.Context, from, to string, amountMinor int64) (int64, string, error) {
	currency := from
	if from == model.CurrencyTJS {
		currency = to
	}
	rates, err := s.r.Rates(ctx, currency)
	if err != nil {
		return 0, "", err
	}

	rate, convert := rates.Buy, convertToTJS
	if from == model.CurrencyTJS {
		rate, convert = rates.Sell, convertFromTJS
	}
	parsed, ok := new(big.Rat).SetString(rate)
	if !ok {
		return 0, "", fmt.Errorf("parse rate %q", rate)
	}
	received, err := convert(amountMinor, parsed)
	return received, rate, err
}

func checkExchange(customerID int64, source, destination model.Account) error {
	switch {
	case source.ID == 0 || source.CustomerID != customerID:
		return model.ErrAccountNotFound
	case destination.ID == 0 || destination.CustomerID != customerID:
		return model.ErrAccountNotFound
	case source.Status != model.AccountStatusActive || destination.Status != model.AccountStatusActive:
		return model.ErrAccountInactive
	case source.CustomerStatus != model.CustomerStatusActive:
		return model.ErrCustomerInactive
	case (source.CurrencyCode == model.CurrencyTJS) == (destination.CurrencyCode == model.CurrencyTJS):
		return model.ErrUnsupportedPair
	}
	return nil
}

func (s *ExchangeService) replay(ctx context.Context, in ExchangeInput) (model.Exchange, error) {
	ex, err := s.r.ExchangeByKey(ctx, in.UserID, in.IdempotencyKey)
	if err != nil {
		return model.Exchange{}, err
	}
	same := ex.SourceAccountID == in.SourceAccountID &&
		ex.DestinationAccountID == in.DestinationAccountID &&
		ex.SourceAmountMinor == in.AmountMinor
	if !same {
		return model.Exchange{}, model.ErrIdempotencyKeyReused
	}
	return ex, nil
}

func (s *ExchangeService) post(ctx context.Context, ex model.Exchange, from, to string) error {
	source, err := s.ledger.CustomerAccountID(ctx, ex.SourceAccountID)
	if err != nil {
		return err
	}
	destination, err := s.ledger.CustomerAccountID(ctx, ex.DestinationAccountID)
	if err != nil {
		return err
	}
	clearingFrom, err := s.ledger.SystemAccountID(ctx, ledgermodel.AccountTypeFXClearing, from)
	if err != nil {
		return err
	}
	clearingTo, err := s.ledger.SystemAccountID(ctx, ledgermodel.AccountTypeFXClearing, to)
	if err != nil {
		return err
	}
	_, err = s.ledger.Post(ctx, ex.ID, []ledgermodel.Entry{
		{LedgerAccountID: source, Side: ledgermodel.SideDebit, AmountMinor: ex.SourceAmountMinor},
		{LedgerAccountID: clearingFrom, Side: ledgermodel.SideCredit, AmountMinor: ex.SourceAmountMinor},
		{LedgerAccountID: clearingTo, Side: ledgermodel.SideDebit, AmountMinor: ex.DestinationAmountMinor},
		{LedgerAccountID: destination, Side: ledgermodel.SideCredit, AmountMinor: ex.DestinationAmountMinor},
	})
	if errors.Is(err, ledgermodel.ErrInsufficientFunds) {
		return model.ErrInsufficientFunds
	}
	return err
}
