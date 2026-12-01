package repository

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rakhshon-mirzoev/bank-core/internal/customers/model"
)

type CustomersRepository struct {
	pool *pgxpool.Pool
}

func NewCustomersRepository(pool *pgxpool.Pool) *CustomersRepository {
	return &CustomersRepository{pool: pool}
}

func (r *CustomersRepository) Create(ctx context.Context, cus model.Customer) (model.Customer, error) {
	err := r.pool.QueryRow(ctx, `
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
		return model.Customer{}, fmt.Errorf("create customer: %w", err)
	}

	return cus, nil
}
