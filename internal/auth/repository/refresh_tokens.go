package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rakhshon-mirzoev/bank-core/internal/auth/model"
	"github.com/rakhshon-mirzoev/bank-core/internal/infrastructure/postgres"
)

type RefreshTokenRepository struct {
	pool *pgxpool.Pool
}

func NewRefreshTokenRepository(pool *pgxpool.Pool) *RefreshTokenRepository {
	return &RefreshTokenRepository{pool: pool}
}

func (r *RefreshTokenRepository) Create(ctx context.Context, userID int64, hash []byte, familyID string, expiresAt time.Time) (model.RefreshToken, error) {
	t := model.RefreshToken{UserID: userID, ExpiresAt: expiresAt}
	err := postgres.Executor(ctx, r.pool).QueryRow(ctx, `
		INSERT INTO refresh_tokens (user_id, token_hash, family_id, expires_at)
		VALUES ($1, $2, COALESCE(NULLIF($3, '')::uuid, gen_random_uuid()), $4)
		RETURNING id, family_id::text`,
		userID, hash, familyID, expiresAt,
	).Scan(&t.ID, &t.FamilyID)
	if err != nil {
		return model.RefreshToken{}, fmt.Errorf("insert refresh token: %w", err)
	}
	return t, nil
}

func (r *RefreshTokenRepository) GetByHashForUpdate(ctx context.Context, hash []byte) (model.RefreshToken, error) {
	var t model.RefreshToken
	err := postgres.Executor(ctx, r.pool).QueryRow(ctx, `
		SELECT id, user_id, family_id::text, expires_at, revoked_at
		FROM refresh_tokens
		WHERE token_hash = $1
		FOR UPDATE`,
		hash,
	).Scan(&t.ID, &t.UserID, &t.FamilyID, &t.ExpiresAt, &t.RevokedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.RefreshToken{}, model.ErrRefreshTokenNotFound
	}
	if err != nil {
		return model.RefreshToken{}, fmt.Errorf("get refresh token: %w", err)
	}
	return t, nil
}

func (r *RefreshTokenRepository) MarkReplaced(ctx context.Context, id, replacedBy int64) error {
	_, err := postgres.Executor(ctx, r.pool).Exec(ctx, `
		UPDATE refresh_tokens SET revoked_at = now(), replaced_by = $2
		WHERE id = $1 AND revoked_at IS NULL`,
		id, replacedBy,
	)
	if err != nil {
		return fmt.Errorf("mark refresh token replaced: %w", err)
	}
	return nil
}

func (r *RefreshTokenRepository) RevokeFamily(ctx context.Context, familyID string) error {
	_, err := postgres.Executor(ctx, r.pool).Exec(ctx, `
		UPDATE refresh_tokens SET revoked_at = now()
		WHERE family_id = $1::uuid AND revoked_at IS NULL`,
		familyID,
	)
	if err != nil {
		return fmt.Errorf("revoke refresh token family: %w", err)
	}
	return nil
}
