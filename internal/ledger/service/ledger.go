package service

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/rakhshon-mirzoev/bank-core/internal/ledger/model"
)

type LedgerRepository interface {
	GetAccounts(ctx context.Context, ids []int64) (map[int64]model.Account, error)
	SystemAccountID(ctx context.Context, t model.AccountType, currency string) (int64, error)
	CustomerAccountID(ctx context.Context, accountID int64) (int64, error)
	CreateTransaction(ctx context.Context, operationID int64) (int64, error)
	InsertEntry(ctx context.Context, txID int64, e model.Entry) error
	ApplyBalance(ctx context.Context, accountID, delta int64) error
}

type TxManager interface {
	WithinTx(ctx context.Context, fn func(context.Context) error) error
}

type LedgerService struct {
	r  LedgerRepository
	tx TxManager
}

func NewLedgerService(r LedgerRepository, tx TxManager) *LedgerService {
	return &LedgerService{r: r, tx: tx}
}

func (s *LedgerService) Post(ctx context.Context, operationID int64, entries []model.Entry) (int64, error) {
	if err := validateEntries(entries); err != nil {
		return 0, fmt.Errorf("post ledger transaction: %w", err)
	}

	var txID int64
	err := s.tx.WithinTx(ctx, func(ctx context.Context) error {
		accounts, err := s.r.GetAccounts(ctx, accountIDs(entries))
		if err != nil {
			return err
		}
		if err := checkAccountsExist(entries, accounts); err != nil {
			return err
		}
		if err := checkBalanced(entries, accounts); err != nil {
			return err
		}

		txID, err = s.r.CreateTransaction(ctx, operationID)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if err := s.r.InsertEntry(ctx, txID, e); err != nil {
				return err
			}
		}

		deltas := balanceDeltas(entries, accounts)
		for _, id := range slices.Sorted(maps.Keys(deltas)) {
			if deltas[id] == 0 {
				continue
			}
			if err := s.r.ApplyBalance(ctx, id, deltas[id]); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("post ledger transaction: %w", err)
	}
	return txID, nil
}

func (s *LedgerService) SystemAccountID(ctx context.Context, t model.AccountType, currency string) (int64, error) {
	if !t.Valid() {
		return 0, fmt.Errorf("system account %q: %w", t, model.ErrAccountNotFound)
	}
	id, err := s.r.SystemAccountID(ctx, t, currency)
	if err != nil {
		return 0, fmt.Errorf("system account %s/%s: %w", t, currency, err)
	}
	return id, nil
}

func (s *LedgerService) CustomerAccountID(ctx context.Context, accountID int64) (int64, error) {
	id, err := s.r.CustomerAccountID(ctx, accountID)
	if err != nil {
		return 0, fmt.Errorf("customer ledger account %d: %w", accountID, err)
	}
	return id, nil
}

func validateEntries(entries []model.Entry) error {
	if len(entries) < 2 {
		return model.ErrNoEntries
	}
	for _, e := range entries {
		if !e.Side.Valid() {
			return model.ErrInvalidSide
		}
		if e.AmountMinor <= 0 || e.AmountMinor > model.MaxAmountMinor {
			return model.ErrInvalidAmount
		}
	}
	return nil
}

func accountIDs(entries []model.Entry) []int64 {
	ids := make([]int64, 0, len(entries))
	for _, e := range entries {
		ids = append(ids, e.LedgerAccountID)
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

func checkAccountsExist(entries []model.Entry, accounts map[int64]model.Account) error {
	for _, e := range entries {
		if _, ok := accounts[e.LedgerAccountID]; !ok {
			return fmt.Errorf("ledger account %d: %w", e.LedgerAccountID, model.ErrAccountNotFound)
		}
	}
	return nil
}

func checkBalanced(entries []model.Entry, accounts map[int64]model.Account) error {
	sums := make(map[string]int64)
	for _, e := range entries {
		currency := accounts[e.LedgerAccountID].CurrencyCode
		if e.Side == model.SideDebit {
			sums[currency] += e.AmountMinor
		} else {
			sums[currency] -= e.AmountMinor
		}
	}
	for currency, sum := range sums {
		if sum != 0 {
			return fmt.Errorf("currency %s off by %d: %w", currency, sum, model.ErrUnbalanced)
		}
	}
	return nil
}

func balanceDeltas(entries []model.Entry, accounts map[int64]model.Account) map[int64]int64 {
	deltas := make(map[int64]int64)
	for _, e := range entries {
		account := accounts[e.LedgerAccountID]
		if account.CustomerAccountID == nil {
			continue
		}
		delta := e.AmountMinor
		if account.NormalSide != e.Side {
			delta = -delta
		}
		deltas[*account.CustomerAccountID] += delta
	}
	return deltas
}
