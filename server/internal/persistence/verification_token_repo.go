package persistence

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Masterminds/squirrel"
	"github.com/jackc/pgx/v5"

	"github.com/sdedovic/wgsltoy/internal/domain"
)

var verificationTokenColumns = []string{"token_hash", "user_id", "email", "created_at", "expires_at", "consumed_at"}

type verificationTokenRow struct {
	TokenHash  []byte     `db:"token_hash"`
	UserID     string     `db:"user_id"`
	Email      string     `db:"email"`
	CreatedAt  time.Time  `db:"created_at"`
	ExpiresAt  time.Time  `db:"expires_at"`
	ConsumedAt *time.Time `db:"consumed_at"`
}

func (r verificationTokenRow) toDomain() domain.VerificationToken {
	return domain.VerificationToken{
		TokenHash:  r.TokenHash,
		UserID:     domain.UserID(r.UserID),
		Email:      domain.Email(r.Email),
		CreatedAt:  r.CreatedAt,
		ExpiresAt:  r.ExpiresAt,
		ConsumedAt: r.ConsumedAt,
	}
}

type verificationTokenRepository struct {
	db PgClient
}

var _ domain.VerificationTokenRepository = (*verificationTokenRepository)(nil)

func NewVerificationTokenRepository(db PgClient) domain.VerificationTokenRepository {
	return &verificationTokenRepository{db}
}

func (r *verificationTokenRepository) Save(ctx context.Context, v domain.VerificationToken) error {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()

	sql, args, err := psql.
		Insert("email_verifications").
		Columns(verificationTokenColumns...).
		Values(v.TokenHash, string(v.UserID), string(v.Email), v.CreatedAt, v.ExpiresAt, v.ConsumedAt).
		Suffix("ON CONFLICT (token_hash) DO UPDATE SET consumed_at = EXCLUDED.consumed_at").
		ToSql()
	if err != nil {
		return fmt.Errorf("failed building sql caused by: %w", err)
	}

	if _, err := getClient(ctx, r.db).Exec(ctx, sql, args...); err != nil {
		return fmt.Errorf("failed saving email verification caused by: %w", err)
	}
	return nil
}

func (r *verificationTokenRepository) FindByTokenHash(ctx context.Context, tokenHash []byte) (domain.VerificationToken, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()

	sql, args, err := psql.Select(verificationTokenColumns...).From("email_verifications").
		Where(squirrel.Eq{"token_hash": tokenHash}).
		ToSql()
	if err != nil {
		return domain.VerificationToken{}, fmt.Errorf("failed building sql caused by: %w", err)
	}

	rows, err := getClient(ctx, r.db).Query(ctx, sql, args...)
	if err != nil {
		return domain.VerificationToken{}, fmt.Errorf("failed querying email verification caused by: %w", err)
	}

	row, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[verificationTokenRow])
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.VerificationToken{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.VerificationToken{}, fmt.Errorf("failed querying email verification caused by: %w", err)
	}

	return row.toDomain(), nil
}

func (r *verificationTokenRepository) CountByUserIDAndCreatedAtAfter(ctx context.Context, userID domain.UserID, after time.Time) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()

	sql, args, err := psql.Select("count(*)").From("email_verifications").
		Where(squirrel.Eq{"user_id": string(userID)}).
		Where(squirrel.Gt{"created_at": after}).
		ToSql()
	if err != nil {
		return 0, fmt.Errorf("failed building sql caused by: %w", err)
	}

	rows, err := getClient(ctx, r.db).Query(ctx, sql, args...)
	if err != nil {
		return 0, fmt.Errorf("failed counting email verifications caused by: %w", err)
	}
	count, err := pgx.CollectExactlyOneRow(rows, pgx.RowTo[int])
	if err != nil {
		return 0, fmt.Errorf("failed counting email verifications caused by: %w", err)
	}
	return count, nil
}

func (r *verificationTokenRepository) DeleteByCreatedAtBefore(ctx context.Context, before time.Time) error {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()

	sql, args, err := psql.Delete("email_verifications").
		Where(squirrel.Lt{"created_at": before}).
		ToSql()
	if err != nil {
		return fmt.Errorf("failed building sql caused by: %w", err)
	}

	if _, err := getClient(ctx, r.db).Exec(ctx, sql, args...); err != nil {
		return fmt.Errorf("failed deleting email verifications caused by: %w", err)
	}
	return nil
}
