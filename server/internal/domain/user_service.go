//go:generate go tool mockgen -source=$GOFILE -destination=mock_$GOFILE -package=$GOPACKAGE

package domain

import (
	"context"
	"errors"
	"fmt"
	"time"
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
		return "", NewValidationError("shaderDisposition", "Field 'shaderDisposition' must be one of 'default', 'remove_all', or 'donate_all'!")
	}
}

type UserService interface {
	Register(ctx context.Context, username string, email string, password string, inviteCode string) error
	GetCurrent(ctx context.Context) (User, error)
	GetProfile(ctx context.Context, username string) (Profile, error)
	Update(ctx context.Context, cmd UpdateUserCommand) (User, error)
	Delete(ctx context.Context, disposition ShaderDisposition) error
}

type userService struct {
	repo          UserRepository
	shaders       ShaderRepository
	tx            Transactor
	hasher        PasswordHasher
	invite        InviteCode
	verifications VerificationService
}

var _ UserService = (*userService)(nil)

func NewUserService(repo UserRepository, shaders ShaderRepository, tx Transactor, hasher PasswordHasher, invite InviteCode, verifications VerificationService) UserService {
	return &userService{repo, shaders, tx, hasher, invite, verifications}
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
		token, err = s.verifications.Issue(ctx, user)
		return err
	})
	if err != nil {
		return err
	}
	s.verifications.Send(ctx, user, token)
	return nil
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
	emailChanged := !user.Email.Equal(email)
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
		token, err = s.verifications.Issue(ctx, user)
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
		s.verifications.Send(ctx, user, token)
	}
	return user, nil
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
