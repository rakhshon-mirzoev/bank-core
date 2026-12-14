package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rakhshon-mirzoev/bank-core/internal/infrastructure/postgres"
	"github.com/rakhshon-mirzoev/bank-core/internal/users/model"
)

const (
	pgUniqueViolation = "23505"

	constraintEmailUnique    = "users_email_lower_unique"
	constraintCustomerUnique = "users_customer_id_key"
)

type UserRepository struct {
	pool *pgxpool.Pool
}

func NewUserRepository(pool *pgxpool.Pool) *UserRepository {
	return &UserRepository{pool: pool}
}

func (r *UserRepository) Create(ctx context.Context, u model.User) (model.User, error) {
	err := postgres.Executor(ctx, r.pool).QueryRow(ctx, `
		INSERT INTO users (email, password_hash, role, customer_id)
		VALUES ($1, $2, $3, $4)
		RETURNING id, status, created_at, updated_at`,
		u.Email, u.PasswordHash, u.Role, u.CustomerID,
	).Scan(&u.ID, &u.Status, &u.CreatedAt, &u.UpdatedAt)
	if err != nil {
		return model.User{}, mapCreateError(err)
	}
	return u, nil
}

const selectUser = `
	SELECT id, email, password_hash, role, status, customer_id, created_at, updated_at
	FROM users`

// GetByEmail ищет без учёта регистра — по тому же выражению, что и уникальный индекс users_email_lower_unique.
func (r *UserRepository) GetByEmail(ctx context.Context, email string) (model.User, error) {
	return r.getOne(ctx, selectUser+` WHERE lower(email) = lower($1)`, email)
}

func (r *UserRepository) GetByID(ctx context.Context, id int64) (model.User, error) {
	return r.getOne(ctx, selectUser+` WHERE id = $1`, id)
}

func (r *UserRepository) getOne(ctx context.Context, query string, arg any) (model.User, error) {
	var u model.User
	err := postgres.Executor(ctx, r.pool).QueryRow(ctx, query, arg).Scan(
		&u.ID, &u.Email, &u.PasswordHash, &u.Role, &u.Status, &u.CustomerID, &u.CreatedAt, &u.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.User{}, model.ErrUserNotFound
	}
	if err != nil {
		return model.User{}, fmt.Errorf("get user: %w", err)
	}
	return u, nil
}

func mapCreateError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == pgUniqueViolation {
		switch pgErr.ConstraintName {
		case constraintEmailUnique:
			return model.ErrEmailTaken
		case constraintCustomerUnique:
			return model.ErrCustomerHasUser
		}
	}
	return fmt.Errorf("create user: %w", err)
}
