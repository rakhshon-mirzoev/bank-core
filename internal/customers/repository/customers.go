package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rakhshon-mirzoev/bank-core/internal/customers/model"
	"github.com/rakhshon-mirzoev/bank-core/internal/infrastructure/postgres"
)

const (
	pgUniqueViolation = "23505"

	constraintINNUnique   = "customers_inn_key"
	constraintPhoneUnique = "customers_phone_number_key"
)

type CustomersRepository struct {
	pool *pgxpool.Pool
}

func NewCustomersRepository(pool *pgxpool.Pool) *CustomersRepository {
	return &CustomersRepository{pool: pool}
}

func (r *CustomersRepository) Create(ctx context.Context, cus model.Customer) (model.Customer, error) {
	err := postgres.Executor(ctx, r.pool).QueryRow(ctx, `
		INSERT INTO customers (first_name, last_name, inn, phone_number)
		VALUES ($1, $2, $3, NULLIF($4, ''))
		RETURNING id, first_name, last_name, inn,
		          COALESCE(phone_number, ''), status, created_at, updated_at
	`,
		cus.FirstName,
		cus.LastName,
		cus.INN,
		cus.PhoneNumber,
	).Scan(
		&cus.ID,
		&cus.FirstName,
		&cus.LastName,
		&cus.INN,
		&cus.PhoneNumber,
		&cus.Status,
		&cus.CreatedAt,
		&cus.UpdatedAt,
	)
	if err != nil {
		return model.Customer{}, mapCreateError(err)
	}

	return cus, nil
}

func mapCreateError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == pgUniqueViolation {
		switch pgErr.ConstraintName {
		case constraintINNUnique:
			return model.ErrINNTaken
		case constraintPhoneUnique:
			return model.ErrPhoneTaken
		}
	}
	return fmt.Errorf("create customer: %w", err)
}
