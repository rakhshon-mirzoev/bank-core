package service

import (
	"context"
	"fmt"

	ledgermodel "github.com/rakhshon-mirzoev/bank-core/internal/ledger/model"
	"github.com/rakhshon-mirzoev/bank-core/internal/operations/model"
)

type OperationRepository interface {
	LockAccount(ctx context.Context, accountID int64) (status, currency string, err error)
	CreateDeposit(ctx context.Context, accountID, amountMinor int64) (model.Operation, error)
}

type Ledger interface {
	SystemAccountID(ctx context.Context, t ledgermodel.AccountType, currency string) (int64, error)
	CustomerAccountID(ctx context.Context, accountID int64) (int64, error)
	Post(ctx context.Context, operationID int64, entries []ledgermodel.Entry) (int64, error)
}

type TxManager interface {
	WithinTx(ctx context.Context, fn func(ctx context.Context) error) error
}

type DepositService struct {
	r      OperationRepository
	ledger Ledger
	tx     TxManager
}

func NewDepositService(r OperationRepository, ledger Ledger, tx TxManager) *DepositService {
	return &DepositService{r: r, ledger: ledger, tx: tx}
}

func (s *DepositService) Deposit(ctx context.Context, accountID, amountMinor int64) (model.Operation, error) {
	if amountMinor <= 0 || amountMinor > ledgermodel.MaxAmountMinor {
		return model.Operation{}, fmt.Errorf("deposit: %w", model.ErrInvalidAmount)
	}

	var op model.Operation
	err := s.tx.WithinTx(ctx, func(ctx context.Context) error {
		status, currency, err := s.r.LockAccount(ctx, accountID)
		if err != nil {
			return err
		}
		if status != model.AccountStatusActive {
			return model.ErrAccountInactive
		}

		op, err = s.r.CreateDeposit(ctx, accountID, amountMinor)
		if err != nil {
			return err
		}
		op.CurrencyCode = currency

		cashID, err := s.ledger.SystemAccountID(ctx, ledgermodel.AccountTypeCash, currency)
		if err != nil {
			return err
		}
		customerID, err := s.ledger.CustomerAccountID(ctx, accountID)
		if err != nil {
			return err
		}

		_, err = s.ledger.Post(ctx, op.ID, []ledgermodel.Entry{
			{LedgerAccountID: cashID, Side: ledgermodel.SideDebit, AmountMinor: amountMinor},
			{LedgerAccountID: customerID, Side: ledgermodel.SideCredit, AmountMinor: amountMinor},
		})
		return err
	})
	if err != nil {
		return model.Operation{}, fmt.Errorf("deposit: %w", err)
	}
	return op, nil
}
