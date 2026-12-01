package service

import (
	"context"
	"crypto/rand"

	"github.com/rakhshon-mirzoev/bank-core/internal/accounts/model"
)

type Repository interface {
	Create(ctx context.Context, acc model.Account) (model.Account, error)
}

type AccountService struct {
	r Repository
}

func NewAccountService(repo Repository) *AccountService {
	return &AccountService{r: repo}
}

func (s *AccountService) OpenAccount(ctx context.Context, customerID int64, currencyCode string) (model.Account, error) {

	return s.r.Create(ctx, model.Account{
		AccountNumber: generateAccount(),
		CustomerID:    customerID,
		CurrencyCode:  currencyCode,
	})
}

func generateAccount() string {
	return rand.Text()
}
