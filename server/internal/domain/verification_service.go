//go:generate go tool mockgen -source=$GOFILE -destination=mock_$GOFILE -package=$GOPACKAGE

package domain

import (
	"context"
	"time"

	"go.uber.org/zap"
)

type VerificationService interface {
	// Issue saves a new verification token for the user's email, and returns the raw token to Send. It
	// joins the caller's transaction, so the token is only kept if the caller commits.
	Issue(ctx context.Context, user User) (string, error)
	// Send mails the link for a token from Issue. A failure is only logged, since the user can resend.
	Send(ctx context.Context, user User, token string)
	// Request mails the signed in user a new verification link.
	Request(ctx context.Context) error
	// Confirm verifies the email a link was sent to. It doesn't need a session, since the token proves
	// the link was opened from that inbox.
	Confirm(ctx context.Context, token string) error
	// DeleteStale removes tokens that have expired and left every rate limit window.
	DeleteStale(ctx context.Context) error
}

type verificationService struct {
	tokens VerificationTokenRepository
	users  UserRepository
	tx     Transactor
	mailer Mailer
	link   VerificationLink
	log    *zap.Logger
}

var _ VerificationService = (*verificationService)(nil)

func NewVerificationService(tokens VerificationTokenRepository, users UserRepository, tx Transactor, mailer Mailer, link VerificationLink, log *zap.Logger) VerificationService {
	return &verificationService{tokens, users, tx, mailer, link, log}
}

func (s *verificationService) Issue(ctx context.Context, user User) (string, error) {
	now := time.Now()
	burst, err := s.tokens.CountByUserIDAndCreatedAtAfter(ctx, user.ID, now.Add(-verificationBurstWindow))
	if err != nil {
		return "", err
	}
	daily, err := s.tokens.CountByUserIDAndCreatedAtAfter(ctx, user.ID, now.Add(-verificationDailyWindow))
	if err != nil {
		return "", err
	}
	if burst >= verificationBurstLimit || daily >= verificationDailyLimit {
		return "", ErrTooManyVerifications
	}

	verification, token, err := NewVerificationToken(user, now)
	if err != nil {
		return "", err
	}
	if err := s.tokens.Save(ctx, verification); err != nil {
		return "", err
	}
	return token, nil
}

func (s *verificationService) Send(ctx context.Context, user User, token string) {
	if err := s.mailer.SendVerification(ctx, user.Email, user.Username, s.link(token)); err != nil {
		s.log.Error("failed sending verification email", zap.String("user_id", string(user.ID)), zap.Error(err))
	}
}

func (s *verificationService) Request(ctx context.Context) error {
	principal, ok := PrincipalFromContext(ctx)
	if !ok {
		return ErrUnauthorized
	}
	user := principal.User
	if user.EmailVerification == EmailVerificationCompleted {
		return ErrAlreadyVerified
	}

	token, err := s.Issue(ctx, user)
	if err != nil {
		return err
	}
	s.Send(ctx, user, token)
	return nil
}

func (s *verificationService) Confirm(ctx context.Context, token string) error {
	if len(token) == 0 {
		return NewValidationError("token", "Field 'token' is required!")
	}

	return s.tx.InTransaction(ctx, func(ctx context.Context) error {
		verification, err := s.tokens.FindByTokenHash(ctx, HashVerificationToken(token))
		if isNotFound(err) {
			return ErrVerificationInvalid
		}
		if err != nil {
			return err
		}
		user, err := s.users.FindByID(ctx, verification.UserID)
		if err != nil {
			return err
		}

		now := time.Now()
		if !verification.IsUsableFor(user, now) {
			// a second click on a used link for the same address
			if user.EmailVerification == EmailVerificationCompleted && verification.Email.Equal(user.Email) {
				return ErrAlreadyVerified
			}
			return ErrVerificationInvalid
		}

		verification.ConsumedAt = &now
		if err := s.tokens.Save(ctx, verification); err != nil {
			return err
		}
		user.EmailVerification = EmailVerificationCompleted
		user.UpdatedAt = now
		return s.users.Save(ctx, user)
	})
}

func (s *verificationService) DeleteStale(ctx context.Context) error {
	return s.tokens.DeleteByCreatedAtBefore(ctx, time.Now().Add(-verificationRetention))
}
