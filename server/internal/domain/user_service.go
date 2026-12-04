//go:generate go tool mockgen -source=$GOFILE -destination=mock_$GOFILE -package=$GOPACKAGE

package domain

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"go.uber.org/zap"
)

type ShaderDisposition string

const (
	ShaderDispositionDefault   ShaderDisposition = "default"
	ShaderDispositionRemoveAll ShaderDisposition = "remove_all"
	ShaderDispositionDonateAll ShaderDisposition = "donate_all"
)

func NewShaderDisposition(s string) (ShaderDisposition, error) {
	switch ShaderDisposition(s) {
	case ShaderDispositionDefault, ShaderDispositionRemoveAll, ShaderDispositionDonateAll:
		return ShaderDisposition(s), nil
	case "":
		return ShaderDispositionDefault, nil
	default:
		return "", NewValidationError("Field 'shaderDisposition' must be one of 'default', 'remove_all', or 'donate_all'!")
	}
}

type UserService interface {
	Register(ctx context.Context, username string, email string, password string, inviteCode string) error
	Login(ctx context.Context, username string, password string) (Session, error)
	Logout(ctx context.Context, sessionID SessionID) error
	GetCurrent(ctx context.Context) (User, error)
	GetProfile(ctx context.Context, username string) (Profile, error)
	Update(ctx context.Context, cmd UpdateUserCommand) (User, error)
	Delete(ctx context.Context, disposition ShaderDisposition) error
	// RequestVerification mails the signed in user a new verification link.
	RequestVerification(ctx context.Context) error
	// ConfirmVerification verifies the email a link was sent to. It doesn't need a session, since the
	// token proves the link was opened from that inbox.
	ConfirmVerification(ctx context.Context, token string) error
	// DeleteStaleVerifications removes verifications that have expired and left every rate limit window.
	DeleteStaleVerifications(ctx context.Context) error
}

type userService struct {
	repo          UserRepository
	shaders       ShaderRepository
	tx            Transactor
	hasher        PasswordHasher
	sessions      SessionRepository
	invite        InviteCode
	verifications VerificationTokenRepository
	mailer        Mailer
	link          VerificationLink
	log           *zap.Logger

	// Login verifies against this when the username doesn't exist, so the response time doesn't reveal which usernames do.
	dummyHash func() (string, error)
}

var _ UserService = (*userService)(nil)

func NewUserService(repo UserRepository, shaders ShaderRepository, tx Transactor, hasher PasswordHasher, sessions SessionRepository, invite InviteCode,
	verifications VerificationTokenRepository, mailer Mailer, link VerificationLink, log *zap.Logger) UserService {
	dummyHash := sync.OnceValues(func() (string, error) {
		return hasher.Hash("dummy-password-for-unknown-users")
	})
	return &userService{repo, shaders, tx, hasher, sessions, invite, verifications, mailer, link, log, dummyHash}
}

type UpdateUserCommand struct {
	Username   string
	Email      string
	Visibility string
}

func (s *userService) Register(ctx context.Context, username string, email string, password string, inviteCode string) error {
	// checked first, so without a code nothing else about registering can be learned
	if !s.invite.Accepts(inviteCode) {
		return ErrBadInviteCode
	}
	validUsername, err := NewUsername(username)
	if err != nil {
		return err
	}
	validEmail, err := NewEmail(email)
	if err != nil {
		return err
	}
	validPassword, err := NewPassword(password)
	if err != nil {
		return err
	}

	hashedPassword, err := s.hasher.Hash(validPassword)
	if err != nil {
		return fmt.Errorf("failed password hashing caused by: %w", err)
	}

	createdAt := time.Now()
	user := User{
		ID:                GenerateUserID(),
		CreatedAt:         createdAt,
		UpdatedAt:         createdAt,
		Username:          validUsername,
		Email:             validEmail,
		EmailVerification: EmailVerificationPending,
		PasswordHash:      hashedPassword,
		Visibility:        VisibilityPublic,
	}

	var token string
	err = s.tx.InTransaction(ctx, func(ctx context.Context) error {
		if err := s.repo.Save(ctx, user); err != nil {
			return err
		}
		token, err = s.mintVerification(ctx, user, createdAt)
		return err
	})
	if err != nil {
		return err
	}
	s.sendVerification(ctx, user, token)
	return nil
}

func (s *userService) Login(ctx context.Context, username string, password string) (Session, error) {
	if len(username) == 0 {
		return Session{}, NewValidationError("Field 'username' is required!")
	}
	if len(password) == 0 {
		return Session{}, NewValidationError("Field 'password' is required!")
	}
	if len(password) > MaxPasswordBytes {
		return Session{}, ErrBadLogin
	}

	user, err := s.repo.FindByUsername(ctx, Username(username))
	if err != nil {
		if isNotFound(err) {
			return Session{}, s.verifyDummy(password)
		}
		return Session{}, err
	}

	isMatch, err := s.hasher.Verify(Password(password), user.PasswordHash)
	if err != nil {
		return Session{}, fmt.Errorf("failed verifying user password: %w", err)
	}
	if !isMatch {
		return Session{}, ErrBadLogin
	}

	session, err := NewSession(user.ID)
	if err != nil {
		return Session{}, err
	}
	if err := s.sessions.Save(ctx, session); err != nil {
		return Session{}, err
	}
	return session, nil
}

// verifyDummy spends the same time as checking a real password, then fails the login.
func (s *userService) verifyDummy(password string) error {
	hash, err := s.dummyHash()
	if err != nil {
		return fmt.Errorf("failed hashing dummy password: %w", err)
	}
	if _, err := s.hasher.Verify(Password(password), hash); err != nil {
		return fmt.Errorf("failed verifying dummy password: %w", err)
	}
	return ErrBadLogin
}

func (s *userService) Logout(ctx context.Context, sessionID SessionID) error {
	return s.sessions.DeleteByID(ctx, sessionID)
}

func (s *userService) GetCurrent(ctx context.Context) (User, error) {
	principal, ok := PrincipalFromContext(ctx)
	if !ok {
		return User{}, ErrUnauthorized
	}
	return principal.User, nil
}

func (s *userService) GetProfile(ctx context.Context, username string) (Profile, error) {
	if len(username) == 0 {
		return Profile{}, ErrNotFound
	}

	user, err := s.repo.FindByUsername(ctx, Username(username))
	if err != nil {
		return Profile{}, err
	}

	principal, _ := PrincipalFromContext(ctx)
	return user.ProfileFor(principal), nil
}

func (s *userService) Update(ctx context.Context, cmd UpdateUserCommand) (User, error) {
	principal, ok := PrincipalFromContext(ctx)
	if !ok {
		return User{}, ErrUnauthorized
	}

	username, err := NewUsername(cmd.Username)
	if err != nil {
		return User{}, err
	}
	email, err := NewEmail(cmd.Email)
	if err != nil {
		return User{}, err
	}
	visibility, err := NewUserVisibility(cmd.Visibility)
	if err != nil {
		return User{}, err
	}

	now := time.Now()
	user := principal.User
	emailChanged := user.Email != email
	user.Apply(UserChanges{
		Username:   username,
		Email:      email,
		Visibility: visibility,
	}, now)

	var token string
	err = s.tx.InTransaction(ctx, func(ctx context.Context) error {
		if err := s.repo.Save(ctx, user); err != nil {
			return err
		}
		if !emailChanged {
			return nil
		}
		token, err = s.mintVerification(ctx, user, now)
		// the change still saves, and the user can resend once the limit has passed
		if errors.Is(err, ErrTooManyVerifications) {
			return nil
		}
		return err
	})
	if err != nil {
		return User{}, err
	}
	if token != "" {
		s.sendVerification(ctx, user, token)
	}
	return user, nil
}

func (s *userService) RequestVerification(ctx context.Context) error {
	principal, ok := PrincipalFromContext(ctx)
	if !ok {
		return ErrUnauthorized
	}
	user := principal.User
	if user.EmailVerification == EmailVerificationCompleted {
		return ErrAlreadyVerified
	}

	token, err := s.mintVerification(ctx, user, time.Now())
	if err != nil {
		return err
	}
	s.sendVerification(ctx, user, token)
	return nil
}

func (s *userService) ConfirmVerification(ctx context.Context, token string) error {
	if len(token) == 0 {
		return NewValidationError("Field 'token' is required!")
	}

	return s.tx.InTransaction(ctx, func(ctx context.Context) error {
		verification, err := s.verifications.FindByTokenHash(ctx, HashVerificationToken(token))
		if isNotFound(err) {
			return ErrVerificationInvalid
		}
		if err != nil {
			return err
		}
		user, err := s.repo.FindByID(ctx, verification.UserID)
		if err != nil {
			return err
		}

		now := time.Now()
		if !verification.IsUsableFor(user, now) {
			// a second click on a used link for the same address
			if user.EmailVerification == EmailVerificationCompleted && verification.Email == user.Email {
				return ErrAlreadyVerified
			}
			return ErrVerificationInvalid
		}

		verification.ConsumedAt = &now
		if err := s.verifications.Save(ctx, verification); err != nil {
			return err
		}
		user.EmailVerification = EmailVerificationCompleted
		user.UpdatedAt = now
		return s.repo.Save(ctx, user)
	})
}

func (s *userService) DeleteStaleVerifications(ctx context.Context) error {
	return s.verifications.DeleteByCreatedAtBefore(ctx, time.Now().Add(-verificationRetention))
}

// mintVerification saves a new verification for the user's email, and returns its raw token.
func (s *userService) mintVerification(ctx context.Context, user User, now time.Time) (string, error) {
	burst, err := s.verifications.CountByUserIDAndCreatedAtAfter(ctx, user.ID, now.Add(-verificationBurstWindow))
	if err != nil {
		return "", err
	}
	daily, err := s.verifications.CountByUserIDAndCreatedAtAfter(ctx, user.ID, now.Add(-verificationDailyWindow))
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
	if err := s.verifications.Save(ctx, verification); err != nil {
		return "", err
	}
	return token, nil
}

// sendVerification mails the link. A failure is only logged, since the user can resend from their account.
func (s *userService) sendVerification(ctx context.Context, user User, token string) {
	if err := s.mailer.SendVerification(ctx, user.Email, user.Username, s.link(token)); err != nil {
		s.log.Error("failed sending verification email", zap.String("user_id", string(user.ID)), zap.Error(err))
	}
}

func (s *userService) Delete(ctx context.Context, disposition ShaderDisposition) error {
	principal, ok := PrincipalFromContext(ctx)
	if !ok {
		return ErrUnauthorized
	}

	return s.tx.InTransaction(ctx, func(ctx context.Context) error {
		switch disposition {
		case ShaderDispositionRemoveAll:
			if err := s.shaders.DeleteByOwner(ctx, principal.User.ID); err != nil {
				return err
			}
		case ShaderDispositionDefault:
			if err := s.shaders.DeletePrivateByOwner(ctx, principal.User.ID); err != nil {
				return err
			}
		case ShaderDispositionDonateAll:
			// ON DELETE SET NULL handles orphaning when user row is deleted
		}
		return s.repo.DeleteByID(ctx, principal.User.ID)
	})
}

func isNotFound(err error) bool {
	return errors.Is(err, ErrNotFound)
}
