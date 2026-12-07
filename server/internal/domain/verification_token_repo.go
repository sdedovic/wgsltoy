//go:generate go tool mockgen -source=$GOFILE -destination=mock_$GOFILE -package=$GOPACKAGE

package domain

import (
	"context"
	"time"
)

type VerificationTokenRepository interface {
	Save(ctx context.Context, verification VerificationToken) error
	FindByTokenHash(ctx context.Context, tokenHash []byte) (VerificationToken, error)
	CountByUserIDAndCreatedAtAfter(ctx context.Context, userID UserID, after time.Time) (int, error)
	DeleteByCreatedAtBefore(ctx context.Context, before time.Time) error
}
