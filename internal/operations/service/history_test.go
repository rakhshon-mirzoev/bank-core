package service_test

import (
	"context"
	"errors"
	"testing"

	"github.com/rakhshon-mirzoev/bank-core/internal/operations/model"
	"github.com/rakhshon-mirzoev/bank-core/internal/operations/repository"
	"github.com/rakhshon-mirzoev/bank-core/internal/operations/service"
	"github.com/rakhshon-mirzoev/bank-core/internal/testutil/pgtest"
)

func TestHistory(t *testing.T) {
	pool := pgtest.NewPool(t, env.AppDSN)
	ali, vali := fundedAccount(t, pool, 10000), fundedAccount(t, pool, 0)
	for _, in := range []service.TransferInput{transfer(ali, vali, 3000), transfer(vali, ali, 500)} {
		if _, err := transferService(pool).Transfer(context.Background(), in); err != nil {
			t.Fatalf("Transfer() error = %v", err)
		}
	}
	svc := service.NewHistoryService(repository.NewOperationRepository(pool))
	in := service.HistoryInput{CustomerID: ali.customerID, AccountID: ali.id, Limit: 2}

	first, err := svc.History(context.Background(), in)
	if err != nil {
		t.Fatalf("History() error = %v", err)
	}
	if len(first.Items) != 2 || first.NextCursor == nil {
		t.Fatalf("first page = %+v, want 2 items and a cursor", first)
	}
	assertItem(t, first.Items[0], model.TypeInternalTransfer, model.DirectionIn, 500)
	assertItem(t, first.Items[1], model.TypeInternalTransfer, model.DirectionOut, 3000)
	want := "****" + vali.number[len(vali.number)-4:]
	if got := first.Items[1].Counterparty; got == nil || *got != want {
		t.Errorf("counterparty = %v, want %s", got, want)
	}

	in.Cursor = first.NextCursor
	second, err := svc.History(context.Background(), in)
	if err != nil {
		t.Fatalf("History() error = %v", err)
	}
	if len(second.Items) != 1 || second.NextCursor != nil {
		t.Fatalf("second page = %+v, want 1 item and no cursor", second)
	}
	assertItem(t, second.Items[0], model.TypeDeposit, model.DirectionIn, 10000)
	if second.Items[0].Counterparty != nil {
		t.Errorf("deposit counterparty = %s, want nil", *second.Items[0].Counterparty)
	}
}

func assertItem(t *testing.T, got model.HistoryItem, typ model.OperationType, dir model.Direction, amount int64) {
	t.Helper()
	if got.Type != typ || got.Direction != dir || got.AmountMinor != amount || got.CurrencyCode != "TJS" {
		t.Errorf("item = %+v, want %s %s %d TJS", got, typ, dir, amount)
	}
}

func TestHistoryOfForeignAccount(t *testing.T) {
	pool := pgtest.NewPool(t, env.AppDSN)
	ali, vali := fundedAccount(t, pool, 100), fundedAccount(t, pool, 0)

	_, err := service.NewHistoryService(repository.NewOperationRepository(pool)).History(context.Background(),
		service.HistoryInput{CustomerID: vali.customerID, AccountID: ali.id, Limit: 20})
	if !errors.Is(err, model.ErrAccountNotFound) {
		t.Fatalf("History() error = %v, want ErrAccountNotFound", err)
	}
}

func TestHistoryEmpty(t *testing.T) {
	pool := pgtest.NewPool(t, env.AppDSN)
	ali := fundedAccount(t, pool, 0)

	page, err := service.NewHistoryService(repository.NewOperationRepository(pool)).History(context.Background(),
		service.HistoryInput{CustomerID: ali.customerID, AccountID: ali.id, Limit: 20})
	if err != nil {
		t.Fatalf("History() error = %v", err)
	}
	if page.Items == nil || len(page.Items) != 0 || page.NextCursor != nil {
		t.Errorf("page = %+v, want empty non-nil items", page)
	}
}
