package domain

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"go.uber.org/mock/gomock"
	"go.uber.org/zap"
)

func TestUserService_Register(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := NewMockUserRepository(ctrl)
	hasher := NewMockPasswordHasher(ctrl)

	hasher.EXPECT().Hash(Password("valid-password123")).Return("hashed", nil)
	repo.EXPECT().Save(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, user User) error {
		assert.Equal(t, Username("TestUser3"), user.Username)
		assert.Equal(t, Email("testuser@wgsltoy.com"), user.Email)
		assert.Equal(t, EmailVerificationPending, user.EmailVerification)
		assert.Equal(t, "hashed", user.PasswordHash)
		assert.NotEmpty(t, user.ID)
		return nil
	})
	verifications := NewMockVerificationTokenRepository(ctrl)
	verifications.EXPECT().CountByUserIDAndCreatedAtAfter(gomock.Any(), gomock.Any(), gomock.Any()).Return(0, nil).Times(2)
	var saved VerificationToken
	verifications.EXPECT().Save(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, v VerificationToken) error {
		saved = v
		return nil
	})
	mailer := NewMockMailer(ctrl)
	mailer.EXPECT().SendVerification(gomock.Any(), Email("testuser@wgsltoy.com"), Username("TestUser3"), gomock.Any()).
		DoAndReturn(func(_ context.Context, _ Email, _ Username, link string) error {
			token := strings.TrimPrefix(link, "https://wgsltoy.com/verify-email#")
			assert.Equal(t, saved.TokenHash, HashVerificationToken(token), "the mailed token is the saved one")
			return nil
		})

	s := NewUserService(repo, NewMockShaderRepository(ctrl), passthroughTx(ctrl), hasher, NewMockSessionRepository(ctrl), "invite", verifications, mailer, testLink, zap.NewNop())
	err := s.Register(context.Background(), "TestUser3", "testuser@wgsltoy.com", "valid-password123", "invite")
	assert.NoError(t, err)
	assert.Equal(t, Email("testuser@wgsltoy.com"), saved.Email)
}

func TestUserService_Register_BadInviteCode(t *testing.T) {
	for name, code := range map[string]string{"wrong": "nope", "missing": ""} {
		t.Run(name, func(t *testing.T) {
			// no expectations, so any dependency call fails the test
			ctrl := gomock.NewController(t)
			s := NewUserService(NewMockUserRepository(ctrl), NewMockShaderRepository(ctrl), NewMockTransactor(ctrl), NewMockPasswordHasher(ctrl), NewMockSessionRepository(ctrl), "invite", NewMockVerificationTokenRepository(ctrl), NewMockMailer(ctrl), testLink, zap.NewNop())

			err := s.Register(context.Background(), "TestUser3", "testuser@wgsltoy.com", "valid-password123", code)
			assert.ErrorIs(t, err, ErrBadInviteCode)
		})
	}
}

func TestInviteCode_EmptyAcceptsAnything(t *testing.T) {
	assert.True(t, InviteCode("").Accepts(""))
	assert.True(t, InviteCode("").Accepts("anything"))
}

func TestUserService_Register_FailValidation(t *testing.T) {
	tests := []struct {
		name string

		username string
		email    string
		password string
	}{
		{"username required",
			"",
			"admin@wgsltoy.com",
			"valid-password123",
		},
		{"username banned",
			"admin",
			"admin@wgsltoy.com",
			"valid-password123",
		},
		{"username too short",
			"x",
			"admin@wgsltoy.com",
			"valid-password123",
		},
		{"username too long",
			"x111111122222223333333333333333",
			"admin@wgsltoy.com",
			"valid-password123",
		},
		{"username invalid characters",
			"x o 1",
			"admin@wgsltoy.com",
			"valid-password123",
		},
		{"username invalid characters",
			"; DROP TABLE users;",
			"admin@wgsltoy.com",
			"valid-password123",
		},
		{"username invalid characters",
			"one\u200btwo\u200bthree",
			"admin@wgsltoy.com",
			"valid-password123",
		},
		{"email required",
			"TestUser3",
			"",
			"valid-password123",
		},
		{"email invalid",
			"TestUser3",
			"foo",
			"valid-password123",
		},
		{
			"password required",
			"TestUser9",
			"testuser@wgsltoy.com",
			"",
		},
		{
			"password too short",
			"TestUser9",
			"testuser@wgsltoy.com",
			"abc",
		},
		{
			"password too long",
			"TestUser9",
			"testuser@wgsltoy.com",
			strings.Repeat("a", MaxPasswordBytes+1),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// no expectations, so any dependency call fails the test
			ctrl := gomock.NewController(t)
			s := NewUserService(NewMockUserRepository(ctrl), NewMockShaderRepository(ctrl), NewMockTransactor(ctrl), NewMockPasswordHasher(ctrl), NewMockSessionRepository(ctrl), "", NewMockVerificationTokenRepository(ctrl), NewMockMailer(ctrl), testLink, zap.NewNop())

			err := s.Register(context.Background(), tt.username, tt.email, tt.password, "")
			assert.IsType(t, ValidationError{}, err)
		})
	}
}

func TestUserService_Login_UnknownUserStillVerifies(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := NewMockUserRepository(ctrl)
	hasher := NewMockPasswordHasher(ctrl)

	repo.EXPECT().FindByUsername(gomock.Any(), Username("nobody")).Return(User{}, ErrNotFound)
	hasher.EXPECT().Hash(gomock.Any()).Return("dummy", nil)
	hasher.EXPECT().Verify(Password("some-password"), "dummy").Return(true, nil)

	s := NewUserService(repo, NewMockShaderRepository(ctrl), NewMockTransactor(ctrl), hasher, NewMockSessionRepository(ctrl), "", NewMockVerificationTokenRepository(ctrl), NewMockMailer(ctrl), testLink, zap.NewNop())
	_, err := s.Login(context.Background(), "nobody", "some-password")
	assert.ErrorIs(t, err, ErrBadLogin)
}

func TestUserService_Login_PasswordTooLong(t *testing.T) {
	// no expectations, so any lookup or hashing fails the test
	ctrl := gomock.NewController(t)
	s := NewUserService(NewMockUserRepository(ctrl), NewMockShaderRepository(ctrl), NewMockTransactor(ctrl), NewMockPasswordHasher(ctrl), NewMockSessionRepository(ctrl), "", NewMockVerificationTokenRepository(ctrl), NewMockMailer(ctrl), testLink, zap.NewNop())

	_, err := s.Login(context.Background(), "TestUser3", strings.Repeat("a", MaxPasswordBytes+1))
	assert.ErrorIs(t, err, ErrBadLogin)
}
