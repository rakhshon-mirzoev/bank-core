package service

import (
	"context"
	"fmt"

	"golang.org/x/crypto/bcrypt"

	customermodel "github.com/rakhshon-mirzoev/bank-core/internal/customers/model"
	"github.com/rakhshon-mirzoev/bank-core/internal/users/model"
)

type UserRepository interface {
	Create(ctx context.Context, u model.User) (model.User, error)
}

type CustomerRepository interface {
	Create(ctx context.Context, c customermodel.Customer) (customermodel.Customer, error)
}

type TxManager interface {
	WithinTx(ctx context.Context, fn func(ctx context.Context) error) error
}

type RegisterInput struct {
	Email       string
	Password    string
	FirstName   string
	LastName    string
	INN         string
	PhoneNumber string
}

type UserService struct {
	users     UserRepository
	customers CustomerRepository
	tx        TxManager
}

func NewUserService(users UserRepository, customers CustomerRepository, tx TxManager) *UserService {
	return &UserService{users: users, customers: customers, tx: tx}
}

func (s *UserService) Register(ctx context.Context, in RegisterInput) (model.User, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
	if err != nil {
		return model.User{}, fmt.Errorf("hash password: %w", err)
	}

	var user model.User
	err = s.tx.WithinTx(ctx, func(ctx context.Context) error {
		customer, err := s.customers.Create(ctx, customermodel.Customer{
			FirstName:   in.FirstName,
			LastName:    in.LastName,
			INN:         in.INN,
			PhoneNumber: in.PhoneNumber,
		})
		if err != nil {
			return err
		}

		user, err = s.users.Create(ctx, model.User{
			Email:        in.Email,
			PasswordHash: string(hash),
			Role:         model.RoleCustomer,
			CustomerID:   &customer.ID,
		})
		return err
	})
	if err != nil {
		return model.User{}, fmt.Errorf("register user: %w", err)
	}
	return user, nil
}

// CreateAdmin — только для CLI bankctl. Через HTTP админа создать нельзя.
func (s *UserService) CreateAdmin(ctx context.Context, email, password string) (model.User, error) {
	if err := model.ValidateEmail(email); err != nil {
		return model.User{}, err
	}
	if err := model.ValidatePassword(password); err != nil {
		return model.User{}, err
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return model.User{}, fmt.Errorf("hash password: %w", err)
	}

	user, err := s.users.Create(ctx, model.User{
		Email:        email,
		PasswordHash: string(hash),
		Role:         model.RoleAdmin,
	})
	if err != nil {
		return model.User{}, fmt.Errorf("create admin: %w", err)
	}
	return user, nil
}
