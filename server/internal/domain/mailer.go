//go:generate go tool mockgen -source=$GOFILE -destination=mock_$GOFILE -package=$GOPACKAGE

package domain

import "context"

type Mailer interface {
	SendVerification(ctx context.Context, to Email, username Username, link string) error
}
