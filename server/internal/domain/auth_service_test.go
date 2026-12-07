package domain

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"go.uber.org/mock/gomock"
)

func TestAuthService_Login_UnknownUserStillVerifies(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := NewMockUserRepository(ctrl)
	hasher := NewMockPasswordHasher(ctrl)

	repo.EXPECT().FindByUsername(gomock.Any(), Username("nobody")).Return(User{}, ErrNotFound)
	hasher.EXPECT().Hash(gomock.Any()).Return("dummy", nil)
	hasher.EXPECT().Verify(Password("some-password"), "dummy").Return(true, nil)

	s := NewAuthService(NewMockSessionRepository(ctrl), NewMockAuthRepository(ctrl), repo, hasher)
	_, err := s.Login(context.Background(), "nobody", "some-password")
	assert.ErrorIs(t, err, ErrBadLogin)
}

func TestAuthService_Login_PasswordTooLong(t *testing.T) {
	// no expectations, so any lookup or hashing fails the test
	ctrl := gomock.NewController(t)
	s := NewAuthService(NewMockSessionRepository(ctrl), NewMockAuthRepository(ctrl), NewMockUserRepository(ctrl), NewMockPasswordHasher(ctrl))

	_, err := s.Login(context.Background(), "TestUser3", strings.Repeat("a", MaxPasswordBytes+1))
	assert.ErrorIs(t, err, ErrBadLogin)
}
