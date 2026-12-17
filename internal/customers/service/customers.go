package service

import (
	"context"

	"github.com/rakhshon-mirzoev/bank-core/internal/customers/model"
)

type CustomerRepository interface {
	Create(context.Context, model.Customer) (model.Customer, error)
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
