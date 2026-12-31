package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	ledgermodel "github.com/rakhshon-mirzoev/bank-core/internal/ledger/model"
	"github.com/rakhshon-mirzoev/bank-core/internal/operations/model"
)

type TransferRepository interface {
	AccountIDByNumber(ctx context.Context, number string) (int64, error)
	LockAccounts(ctx context.Context, ids ...int64) (map[int64]model.Account, error)
	CreateTransfer(ctx context.Context, sourceID, destinationID, amountMinor int64) (model.Operation, error)
	ClaimKey(ctx context.Context, userID int64, key string) (bool, error)
	LinkKey(ctx context.Context, userID int64, key string, operationID int64) error
	OperationByKey(ctx context.Context, userID int64, key string) (model.Operation, error)
}

type TransferService struct {
	r      TransferRepository
	ledger Ledger
	outbox Outbox
	tx     TxManager
}

func NewTransferService(r TransferRepository, ledger Ledger, outbox Outbox, tx TxManager) *TransferService {
	return &TransferService{r: r, ledger: ledger, outbox: outbox, tx: tx}
}

type TransferInput struct {
	UserID            int64
	IdempotencyKey    string
	CustomerID        int64
	SourceAccountID   int64
	DestinationNumber string
	AmountMinor       int64
}

type Outbox interface {
	Add(ctx context.Context, eventType, key string, body any) error
}

func (s *TransferService) Transfer(ctx context.Context, in TransferInput) (model.Operation, error) {
	if in.AmountMinor <= 0 || in.AmountMinor > ledgermodel.MaxAmountMinor {
		return model.Operation{}, fmt.Errorf("transfer: %w", model.ErrInvalidAmount)
	}

	var op model.Operation
	err := s.tx.WithinTx(ctx, func(ctx context.Context) error {
		destinationID, err := s.r.AccountIDByNumber(ctx, in.DestinationNumber)
		if err != nil {
			return err
		}

		if destinationID == in.SourceAccountID {
			return model.ErrSameAccount
		}

		claimed, err := s.r.ClaimKey(ctx, in.UserID, in.IdempotencyKey)
		if err != nil {
			return err
		}
		if !claimed {
			op, err = s.replay(ctx, in, destinationID)
			return err
		}

		accounts, err := s.r.LockAccounts(ctx, in.SourceAccountID, destinationID)
		if err != nil {
			return err
		}

		source, destination := accounts[in.SourceAccountID], accounts[destinationID]
		if err := checkTransfer(in.CustomerID, source, destination); err != nil {
			return err
		}

		op, err = s.r.CreateTransfer(ctx, source.ID, destination.ID, in.AmountMinor)
		if err != nil {
			return err
		}
		op.CurrencyCode = source.CurrencyCode

		if err := s.r.LinkKey(ctx, in.UserID, in.IdempotencyKey, op.ID); err != nil {
			return err
		}

		if err := s.post(ctx, op.ID, source.ID, destination.ID, in.AmountMinor); err != nil {
			return err
		}

		return s.outbox.Add(ctx, model.EventTransferReceived, strconv.FormatInt(destination.CustomerID, 10), model.TransferReceived{
			OperationID:  op.ID,
			CustomerID:   destination.CustomerID,
			AmountMinor:  in.AmountMinor,
			CurrencyCode: op.CurrencyCode,
		})
	})
	if err != nil {
		return model.Operation{}, fmt.Errorf("transfer: %w", err)
	}
	return op, nil
}

func checkTransfer(customerID int64, source, destination model.Account) error {
	switch {
	case source.ID == 0 || source.CustomerID != customerID:
		return model.ErrAccountNotFound
	case destination.ID == 0:
		return model.ErrRecipientNotFound
	case source.Status != model.AccountStatusActive:
		return model.ErrAccountInactive
	case destination.Status != model.AccountStatusActive || destination.CustomerStatus != model.CustomerStatusActive:
		return model.ErrRecipientInactive
	case source.CurrencyCode != destination.CurrencyCode:
		return model.ErrCurrencyMismatch
	case source.CustomerStatus != model.CustomerStatusActive:
		return model.ErrCustomerInactive
	}
	return nil
}

func (s *TransferService) post(ctx context.Context, operationID, sourceID, destinationID, amountMinor int64) error {
	from, err := s.ledger.CustomerAccountID(ctx, sourceID)
	if err != nil {
		return err
	}

	to, err := s.ledger.CustomerAccountID(ctx, destinationID)
	if err != nil {
		return err
	}

	_, err = s.ledger.Post(ctx, operationID, []ledgermodel.Entry{
		{LedgerAccountID: from, Side: ledgermodel.SideDebit, AmountMinor: amountMinor},
		{LedgerAccountID: to, Side: ledgermodel.SideCredit, AmountMinor: amountMinor},
	})
	if errors.Is(err, ledgermodel.ErrInsufficientFunds) {
		return model.ErrInsufficientFunds
	}
	return err
}

func (s *TransferService) replay(ctx context.Context, in TransferInput, destinationID int64) (model.Operation, error) {
	op, err := s.r.OperationByKey(ctx, in.UserID, in.IdempotencyKey)
	if err != nil {
		return model.Operation{}, err
	}
	same := op.Type == model.TypeInternalTransfer &&
		op.SourceAccountID != nil && *op.SourceAccountID == in.SourceAccountID &&
		op.DestinationAccountID == destinationID &&
		op.AmountMinor == in.AmountMinor
	if !same {
		return model.Operation{}, model.ErrIdempotencyKeyReused
	}
	return op, nil
}
