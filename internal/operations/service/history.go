package service

import (
	"context"
	"fmt"

	"github.com/rakhshon-mirzoev/bank-core/internal/operations/model"
)

type HistoryRepository interface {
	AccountBelongsTo(ctx context.Context, accountID, customerID int64) (bool, error)
	ListByAccount(ctx context.Context, accountID int64, cursor *int64, limit int) ([]model.HistoryItem, error)
}

type HistoryService struct {
	r HistoryRepository
}

func NewHistoryService(r HistoryRepository) *HistoryService {
	return &HistoryService{r: r}
}

type HistoryInput struct {
	CustomerID int64
	AccountID  int64
	Cursor     *int64
	Limit      int
}

func (s *HistoryService) History(ctx context.Context, in HistoryInput) (model.HistoryPage, error) {
	owned, err := s.r.AccountBelongsTo(ctx, in.AccountID, in.CustomerID)
	if err != nil {
		return model.HistoryPage{}, fmt.Errorf("history: %w", err)
	}
	if !owned {
		return model.HistoryPage{}, fmt.Errorf("history: %w", model.ErrAccountNotFound)
	}

	items, err := s.r.ListByAccount(ctx, in.AccountID, in.Cursor, in.Limit+1)
	if err != nil {
		return model.HistoryPage{}, fmt.Errorf("history: %w", err)
	}

	page := model.HistoryPage{Items: items}
	if len(items) > in.Limit {
		page.Items = items[:in.Limit]
		page.NextCursor = &page.Items[in.Limit-1].ID
	}
	return page, nil
}
