package service

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/rakhshon-mirzoev/bank-core/internal/notifications/model"
	operationmodel "github.com/rakhshon-mirzoev/bank-core/internal/operations/model"
)

type Repository interface {
	Create(ctx context.Context, n model.Notification) error
	List(ctx context.Context, customerID int64, cursor *int64, limit int) ([]model.Notification, error)
	MarkRead(ctx context.Context, id, customerID int64) error
}

type NotificationService struct {
	r Repository
}

func NewNotificationService(r Repository) *NotificationService {
	return &NotificationService{r: r}
}

func (s *NotificationService) Handle(ctx context.Context, e model.Event) error {
	if e.Type != operationmodel.EventTransferReceived {
		return nil
	}

	var transfer operationmodel.TransferReceived
	if err := json.Unmarshal(e.Payload, &transfer); err != nil {
		return fmt.Errorf("%w: message %d: %w", model.ErrBadEvent, e.MessageID, err)
	}
	if e.MessageID <= 0 || transfer.CustomerID <= 0 {
		return fmt.Errorf("%w: message %d: no message or customer id", model.ErrBadEvent, e.MessageID)
	}

	return s.r.Create(ctx, model.Notification{
		CustomerID: transfer.CustomerID,
		MessageID:  e.MessageID,
		Type:       e.Type,
		Data:       e.Payload,
	})
}

func (s *NotificationService) List(ctx context.Context, customerID int64, cursor *int64, limit int) (model.Page, error) {
	notifications, err := s.r.List(ctx, customerID, cursor, limit+1)
	if err != nil {
		return model.Page{}, err
	}

	page := model.Page{Items: notifications}
	if len(notifications) > limit {
		page.Items = notifications[:limit]
		page.NextCursor = &page.Items[limit-1].ID
	}
	return page, nil
}

func (s *NotificationService) MarkRead(ctx context.Context, id, customerID int64) error {
	return s.r.MarkRead(ctx, id, customerID)
}
