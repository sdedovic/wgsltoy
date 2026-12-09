package domain

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"go.uber.org/mock/gomock"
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
	verifications := NewMockVerificationService(ctrl)
	verifications.EXPECT().Issue(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, user User) (string, error) {
		assert.Equal(t, Email("testuser@wgsltoy.com"), user.Email)
		return "token", nil
	})
	verifications.EXPECT().Send(gomock.Any(), gomock.Any(), "token")

	s := NewUserService(repo, NewMockShaderRepository(ctrl), passthroughTx(ctrl), hasher, "invite", verifications)
	err := s.Register(context.Background(), "TestUser3", "testuser@wgsltoy.com", "valid-password123", "invite")
	assert.NoError(t, err)
}

func TestUserService_Register_BadInviteCode(t *testing.T) {
	for name, code := range map[string]string{"wrong": "nope", "missing": ""} {
		t.Run(name, func(t *testing.T) {
			// no expectations, so any dependency call fails the test
			ctrl := gomock.NewController(t)
			s := NewUserService(NewMockUserRepository(ctrl), NewMockShaderRepository(ctrl), NewMockTransactor(ctrl), NewMockPasswordHasher(ctrl), "invite", NewMockVerificationService(ctrl))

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
			s := NewUserService(NewMockUserRepository(ctrl), NewMockShaderRepository(ctrl), NewMockTransactor(ctrl), NewMockPasswordHasher(ctrl), "", NewMockVerificationService(ctrl))

			err := s.Register(context.Background(), tt.username, tt.email, tt.password, "")
			assert.IsType(t, ValidationError{}, err)
		})
	}
}

func TestUserService_Update_EmailChangeSendsVerification(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := NewMockUserRepository(ctrl)
	verifications := NewMockVerificationService(ctrl)
	user := pendingUser()
	user.EmailVerification = EmailVerificationCompleted

	repo.EXPECT().Save(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, saved User) error {
		assert.Equal(t, EmailVerificationPending, saved.EmailVerification)
		return nil
	})
	verifications.EXPECT().Issue(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, u User) (string, error) {
		assert.Equal(t, Email("new@wgsltoy.com"), u.Email)
		return "token", nil
	})
	verifications.EXPECT().Send(gomock.Any(), gomock.Any(), "token")

	s := NewUserService(repo, NewMockShaderRepository(ctrl), passthroughTx(ctrl), NewMockPasswordHasher(ctrl), "", verifications)
	_, err := s.Update(signedIn(user), UpdateUserCommand{Username: "someone", Email: "new@wgsltoy.com", Visibility: "public"})
	assert.NoError(t, err)
}

func TestUserService_Update_RateLimitedEmailChangeStillSaves(t *testing.T) {
	// no Send expected
	ctrl := gomock.NewController(t)
	repo := NewMockUserRepository(ctrl)
	verifications := NewMockVerificationService(ctrl)

	repo.EXPECT().Save(gomock.Any(), gomock.Any()).Return(nil)
	verifications.EXPECT().Issue(gomock.Any(), gomock.Any()).Return("", ErrTooManyVerifications)

	s := NewUserService(repo, NewMockShaderRepository(ctrl), passthroughTx(ctrl), NewMockPasswordHasher(ctrl), "", verifications)
	updated, err := s.Update(signedIn(pendingUser()), UpdateUserCommand{Username: "someone", Email: "new@wgsltoy.com", Visibility: "public"})
	assert.NoError(t, err)
	assert.Equal(t, Email("new@wgsltoy.com"), updated.Email)
}

func TestUserService_Update_SameEmailSendsNothing(t *testing.T) {
	// no Issue or Send expected
	ctrl := gomock.NewController(t)
	repo := NewMockUserRepository(ctrl)
	repo.EXPECT().Save(gomock.Any(), gomock.Any()).Return(nil)

	s := NewUserService(repo, NewMockShaderRepository(ctrl), passthroughTx(ctrl), NewMockPasswordHasher(ctrl), "", NewMockVerificationService(ctrl))
	user := pendingUser()
	_, err := s.Update(signedIn(user), UpdateUserCommand{Username: "renamed", Email: string(user.Email), Visibility: "public"})
	assert.NoError(t, err)
}

func TestUserService_Update_EmailCasingSendsNothing(t *testing.T) {
	// no Issue or Send expected
	ctrl := gomock.NewController(t)
	repo := NewMockUserRepository(ctrl)
	repo.EXPECT().Save(gomock.Any(), gomock.Any()).Return(nil)

	s := NewUserService(repo, NewMockShaderRepository(ctrl), passthroughTx(ctrl), NewMockPasswordHasher(ctrl), "", NewMockVerificationService(ctrl))
	updated, err := s.Update(signedIn(pendingUser()), UpdateUserCommand{Username: "someone", Email: "SomeOne@wgsltoy.com", Visibility: "public"})
	assert.NoError(t, err)
	assert.Equal(t, Email("SomeOne@wgsltoy.com"), updated.Email)
}
