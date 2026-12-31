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
