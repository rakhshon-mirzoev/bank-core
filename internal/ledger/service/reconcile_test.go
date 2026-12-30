package service_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/rakhshon-mirzoev/bank-core/internal/infrastructure/postgres"
	"github.com/rakhshon-mirzoev/bank-core/internal/ledger/model"
	"github.com/rakhshon-mirzoev/bank-core/internal/ledger/repository"
	"github.com/rakhshon-mirzoev/bank-core/internal/ledger/service"
)

func mismatchesOf(t *testing.T, f fixture) []model.Mismatch {
	t.Helper()
	all, err := repository.NewLedgerRepository(f.pool).BalanceMismatches(context.Background())
	if err != nil {
		t.Fatalf("BalanceMismatches() error = %v", err)
	}
	var own []model.Mismatch
	for _, m := range all {
		if m.AccountID == f.accountID {
			own = append(own, m)
		}
	}
	return own
}

func setBalance(t *testing.T, f fixture, balance int64) {
	t.Helper()
	if _, err := f.pool.Exec(context.Background(),
		`UPDATE accounts SET balance_minor_units = $1 WHERE id = $2`, balance, f.accountID); err != nil {
		t.Fatalf("set balance: %v", err)
	}
}

func TestBalanceMismatches(t *testing.T) {
	f := setup(t)

	if got := mismatchesOf(t, f); len(got) != 0 {
		t.Fatalf("empty account: mismatches = %+v, want none", got)
	}

	setBalance(t, f, 700) // деньги появились без единой проводки
	want := model.Mismatch{AccountID: f.accountID, BalanceMinor: 700, PostedMinor: 0}
	if got := mismatchesOf(t, f); len(got) != 1 || got[0] != want {
		t.Fatalf("no entries: mismatches = %+v, want %+v", got, want)
	}
	setBalance(t, f, 0)

	if _, err := f.svc.Post(context.Background(), f.newDeposit(t, 48000), f.deposit(48000)); err != nil {
		t.Fatalf("Post() error = %v", err)
	}
	if got := mismatchesOf(t, f); len(got) != 0 {
		t.Fatalf("after deposit: mismatches = %+v, want none", got)
	}

	setBalance(t, f, 50000)
	want = model.Mismatch{AccountID: f.accountID, BalanceMinor: 50000, PostedMinor: 48000}
	if got := mismatchesOf(t, f); len(got) != 1 || got[0] != want {
		t.Fatalf("changed balance: mismatches = %+v, want %+v", got, want)
	}
}

// Сверка во время работы банка не должна поднимать ложную тревогу.
func TestBalanceMismatchesDuringPostings(t *testing.T) {
	f := setup(t)
	operations := make([]int64, 100)
	for i := range operations {
		operations[i] = f.newDeposit(t, 100)
	}

	var wg sync.WaitGroup
	for _, id := range operations {
		wg.Go(func() {
			if _, err := f.svc.Post(context.Background(), id, f.deposit(100)); err != nil {
				t.Errorf("Post() error = %v", err)
			}
		})
	}
	for range 30 {
		if got := mismatchesOf(t, f); len(got) != 0 {
			t.Errorf("mismatches = %+v, want none", got)
		}
	}
	wg.Wait()
}

func (f fixture) complete(t *testing.T, operationID int64) {
	t.Helper()
	if _, err := f.pool.Exec(context.Background(),
		`UPDATE financial_operations SET status = 'completed', completed_at = now() WHERE id = $1`, operationID); err != nil {
		t.Fatalf("complete operation: %v", err)
	}
}

func TestReconcileFindsBrokenOperations(t *testing.T) {
	f := setup(t)
	good, unposted, wrongAmount, pending := f.newDeposit(t, 100), f.newDeposit(t, 100), f.newDeposit(t, 100), f.newDeposit(t, 100)
	if _, err := f.svc.Post(context.Background(), good, f.deposit(100)); err != nil {
		t.Fatalf("Post() error = %v", err)
	}
	if _, err := f.svc.Post(context.Background(), wrongAmount, f.deposit(90)); err != nil {
		t.Fatalf("Post() error = %v", err)
	}
	for _, id := range []int64{good, unposted, wrongAmount} {
		f.complete(t, id)
	}

	report, err := service.NewReconcileService(repository.NewLedgerRepository(f.pool)).Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if report.OK() {
		t.Error("report must not be ok")
	}
	for id, want := range map[int64]bool{good: false, unposted: true, wrongAmount: true, pending: false} {
		if got := slices.Contains(report.BrokenOperations, id); got != want {
			t.Errorf("operation %d broken = %v, want %v", id, got, want)
		}
	}
	// Балансы при этом сходятся: первая проверка такие ошибки не видит.
	if got := mismatchesOf(t, f); len(got) != 0 {
		t.Errorf("mismatches = %+v, want none", got)
	}
}

func TestReconcileFindsUnbalancedCurrency(t *testing.T) {
	f := setup(t)
	repo := repository.NewLedgerRepository(f.pool)
	operationID := f.newDeposit(t, 100)

	// Триггер базы проверяет баланс только при COMMIT, поэтому внутри транзакции
	// можно создать перекос, найти его и всё откатить.
	rollback := errors.New("rollback")
	err := postgres.NewTxManager(f.pool).WithinTx(context.Background(), func(ctx context.Context) error {
		before, err := repo.UnbalancedCurrencies(ctx)
		if err != nil {
			return err
		}
		if len(before) != 0 {
			t.Errorf("before: unbalanced = %v, want none", before)
		}

		txID, err := repo.CreateTransaction(ctx, operationID)
		if err != nil {
			return err
		}
		if err := repo.InsertEntry(ctx, txID, model.Entry{LedgerAccountID: f.cash, Side: model.SideDebit, AmountMinor: 100}); err != nil {
			return err
		}
		report, err := service.NewReconcileService(repo).Reconcile(ctx)
		if err != nil {
			return err
		}
		if report.OK() || !slices.Equal(report.UnbalancedCurrencies, []string{"TJS"}) {
			t.Errorf("unbalanced = %v, want [TJS]", report.UnbalancedCurrencies)
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatalf("WithinTx() error = %v", err)
	}
}
