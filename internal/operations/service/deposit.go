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
	ClaimKey(ctx context.Context, userID int64, key string) (bool, error)
	LinkKey(ctx context.Context, userID int64, key string, operationID int64) error
	OperationByKey(ctx context.Context, userID int64, key string) (model.Operation, error)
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

type DepositInput struct {
	UserID         int64
	IdempotencyKey string
	AccountID      int64
	AmountMinor    int64
}

func (s *DepositService) Deposit(ctx context.Context, in DepositInput) (model.Operation, error) {
	if in.AmountMinor <= 0 || in.AmountMinor > ledgermodel.MaxAmountMinor {
		return model.Operation{}, fmt.Errorf("deposit: %w", model.ErrInvalidAmount)
	}

	var op model.Operation
	err := s.tx.WithinTx(ctx, func(ctx context.Context) error {
		claimed, err := s.r.ClaimKey(ctx, in.UserID, in.IdempotencyKey)
		if err != nil {
			return err
		}
		if !claimed {
			op, err = s.replay(ctx, in)
			return err
		}

		status, currency, err := s.r.LockAccount(ctx, in.AccountID)
		if err != nil {
			return err
		}
		if status != model.AccountStatusActive {
			return model.ErrAccountInactive
		}

		op, err = s.r.CreateDeposit(ctx, in.AccountID, in.AmountMinor)
		if err != nil {
			return err
		}
		op.CurrencyCode = currency

		if err := s.r.LinkKey(ctx, in.UserID, in.IdempotencyKey, op.ID); err != nil {
			return err
		}

		cashID, err := s.ledger.SystemAccountID(ctx, ledgermodel.AccountTypeCash, currency)
		if err != nil {
			return err
		}
		customerID, err := s.ledger.CustomerAccountID(ctx, in.AccountID)
		if err != nil {
			return err
		}

		_, err = s.ledger.Post(ctx, op.ID, []ledgermodel.Entry{
			{LedgerAccountID: cashID, Side: ledgermodel.SideDebit, AmountMinor: in.AmountMinor},
			{LedgerAccountID: customerID, Side: ledgermodel.SideCredit, AmountMinor: in.AmountMinor},
		})
		return err
	})
	if err != nil {
		return model.Operation{}, fmt.Errorf("deposit: %w", err)
	}
	return op, nil
}

func (s *DepositService) replay(ctx context.Context, in DepositInput) (model.Operation, error) {
	op, err := s.r.OperationByKey(ctx, in.UserID, in.IdempotencyKey)
	if err != nil {
		return model.Operation{}, err
	}
	same := op.Type == model.TypeDeposit &&
		op.DestinationAccountID == in.AccountID &&
		op.AmountMinor == in.AmountMinor
	if !same {
		return model.Operation{}, model.ErrIdempotencyKeyReused
	}
	return op, nil
}
