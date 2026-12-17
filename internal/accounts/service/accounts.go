package service

import (
	"context"
	"crypto/rand"
	"fmt"

	"github.com/rakhshon-mirzoev/bank-core/internal/accounts/model"
)

type AccountRepository interface {
	LockCustomerStatus(ctx context.Context, customerID int64) (string, error)
	LockCurrencyActive(ctx context.Context, code string) (bool, error)
	Create(ctx context.Context, acc model.Account) (model.Account, error)
	CreateLedgerAccount(ctx context.Context, acc model.Account) error
	ListByCustomer(ctx context.Context, customerID int64) ([]model.Account, error)
}

type TxManager interface {
	WithinTx(ctx context.Context, fn func(ctx context.Context) error) error
}

type AccountService struct {
	r  AccountRepository
	tx TxManager
}

func NewAccountService(repo AccountRepository, tx TxManager) *AccountService {
	return &AccountService{r: repo, tx: tx}
}

func (s *AccountService) OpenAccount(ctx context.Context, customerID int64, currencyCode string) (model.Account, error) {
	var acc model.Account
	err := s.tx.WithinTx(ctx, func(ctx context.Context) error {
		status, err := s.r.LockCustomerStatus(ctx, customerID)
		if err != nil {
			return err
		}
		if status != model.CustomerStatusActive {
			return model.ErrCustomerInactive
		}

		active, err := s.r.LockCurrencyActive(ctx, currencyCode)
		if err != nil {
			return err
		}
		if !active {
			return model.ErrCurrencyInactive
		}

		acc, err = s.r.Create(ctx, model.Account{
			CustomerID:    customerID,
			AccountNumber: rand.Text(),
			CurrencyCode:  currencyCode,
		})
		if err != nil {
			return err
		}

		return s.r.CreateLedgerAccount(ctx, acc)
	})
	if err != nil {
		return model.Account{}, fmt.Errorf("open account: %w", err)
	}
	return acc, nil
}

func (s *AccountService) ListCustomerAccounts(ctx context.Context, customerID int64) ([]model.Account, error) {
	accounts, err := s.r.ListByCustomer(ctx, customerID)
	if err != nil {
		return nil, fmt.Errorf("list customer accounts: %w", err)
	}
	return accounts, nil
}
