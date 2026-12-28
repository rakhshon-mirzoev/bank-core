package service

import (
	"context"

	"github.com/rakhshon-mirzoev/bank-core/internal/customers/model"
)

type CustomerRepository interface {
	Create(context.Context, model.Customer) (model.Customer, error)
	UpdateStatus(ctx context.Context, customerID int64, status string) error
}

type CustomerService struct {
	r CustomerRepository
}

func NewCustomerService(r CustomerRepository) *CustomerService {
	return &CustomerService{r: r}
}

func (s *CustomerService) CreateCustomer(ctx context.Context, cus model.Customer) (model.Customer, error) {
	return s.r.Create(ctx, cus)
}

func (s *CustomerService) Block(ctx context.Context, customerID int64) error {
	return s.r.UpdateStatus(ctx, customerID, model.StatusBlocked)
}

func (s *CustomerService) Unblock(ctx context.Context, customerID int64) error {
	return s.r.UpdateStatus(ctx, customerID, model.StatusActive)
}
