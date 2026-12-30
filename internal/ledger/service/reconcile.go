package service

import (
	"context"
	"fmt"

	"github.com/rakhshon-mirzoev/bank-core/internal/ledger/model"
)

type ReconcileRepository interface {
	BalanceMismatches(ctx context.Context) ([]model.Mismatch, error)
	BrokenOperations(ctx context.Context) ([]int64, error)
	UnbalancedCurrencies(ctx context.Context) ([]string, error)
}

type ReconcileService struct {
	r ReconcileRepository
}

func NewReconcileService(r ReconcileRepository) *ReconcileService {
	return &ReconcileService{r: r}
}

func (s *ReconcileService) Reconcile(ctx context.Context) (model.Report, error) {
	mismatches, err := s.r.BalanceMismatches(ctx)
	if err != nil {
		return model.Report{}, fmt.Errorf("reconcile: %w", err)
	}
	broken, err := s.r.BrokenOperations(ctx)
	if err != nil {
		return model.Report{}, fmt.Errorf("reconcile: %w", err)
	}
	unbalanced, err := s.r.UnbalancedCurrencies(ctx)
	if err != nil {
		return model.Report{}, fmt.Errorf("reconcile: %w", err)
	}
	return model.Report{
		Mismatches:           mismatches,
		BrokenOperations:     broken,
		UnbalancedCurrencies: unbalanced,
	}, nil
}
