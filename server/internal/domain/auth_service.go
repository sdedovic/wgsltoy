//go:generate go tool mockgen -source=$GOFILE -destination=mock_$GOFILE -package=$GOPACKAGE

package domain

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

type AuthRepository interface {
	FindPrincipal(ctx context.Context, id UserID) (Principal, error)
}

type AuthService interface {
	Authenticate(ctx context.Context, sessionID string) (Principal, error)
	Login(ctx context.Context, username string, password string) (Session, error)
	Logout(ctx context.Context, sessionID SessionID) error
}

type authService struct {
	sessions SessionRepository
	repo     AuthRepository
	users    UserRepository
	hasher   PasswordHasher

	// Login verifies against this when the username doesn't exist, so the response time doesn't reveal which usernames do.
	dummyHash func() (string, error)
}

var _ AuthService = (*authService)(nil)

func NewAuthService(sessions SessionRepository, repo AuthRepository, users UserRepository, hasher PasswordHasher) AuthService {
	dummyHash := sync.OnceValues(func() (string, error) {
		return hasher.Hash("dummy-password-for-unknown-users")
	})
	return &authService{sessions, repo, users, hasher, dummyHash}
}

func (s *authService) Authenticate(ctx context.Context, sessionID string) (Principal, error) {
	session, err := s.sessions.FindByID(ctx, SessionID(sessionID))
	if errors.Is(err, ErrNotFound) {
		return Principal{}, ErrUnauthorized
	}
	if err != nil {
		return Principal{}, err
	}
	return s.repo.FindPrincipal(ctx, session.UserID)
}

func (s *authService) Login(ctx context.Context, username string, password string) (Session, error) {
	if len(username) == 0 {
		return Session{}, NewValidationError("username", "Field 'username' is required!")
	}
	if len(password) == 0 {
		return Session{}, NewValidationError("password", "Field 'password' is required!")
	}
	if len(password) > MaxPasswordBytes {
		return Session{}, ErrBadLogin
	}

	user, err := s.users.FindByUsername(ctx, Username(username))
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
func (s *authService) verifyDummy(password string) error {
	hash, err := s.dummyHash()
	if err != nil {
		return fmt.Errorf("failed hashing dummy password: %w", err)
	}
	if _, err := s.hasher.Verify(Password(password), hash); err != nil {
		return fmt.Errorf("failed verifying dummy password: %w", err)
	}
	return ErrBadLogin
}

func (s *authService) Logout(ctx context.Context, sessionID SessionID) error {
	return s.sessions.DeleteByID(ctx, sessionID)
}
