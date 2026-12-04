package domain

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"go.uber.org/mock/gomock"
	"go.uber.org/zap"
)

func testLink(token string) string {
	return "https://wgsltoy.com/verify-email#" + token
}

// passthroughTx runs transactions inline, without a database.
func passthroughTx(ctrl *gomock.Controller) *MockTransactor {
	tx := NewMockTransactor(ctrl)
	tx.EXPECT().InTransaction(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx context.Context, fn func(context.Context) error) error {
		return fn(ctx)
	}).AnyTimes()
	return tx
}

type verificationMocks struct {
	repo          *MockUserRepository
	verifications *MockVerificationTokenRepository
	mailer        *MockMailer
	service       *UserService
}

func newVerificationMocks(t *testing.T) verificationMocks {
	ctrl := gomock.NewController(t)
	m := verificationMocks{
		repo:          NewMockUserRepository(ctrl),
		verifications: NewMockVerificationTokenRepository(ctrl),
		mailer:        NewMockMailer(ctrl),
	}
	m.service = NewUserService(m.repo, NewMockShaderRepository(ctrl), passthroughTx(ctrl), NewMockPasswordHasher(ctrl),
		NewMockSessionRepository(ctrl), "", m.verifications, m.mailer, testLink, zap.NewNop())
	return m
}

func pendingUser() User {
	return User{ID: "11111111-1111-1111-1111-111111111111", Username: "someone", Email: "someone@wgsltoy.com", EmailVerification: EmailVerificationPending}
}

func signedIn(user User) context.Context {
	return WithPrincipal(context.Background(), Principal{User: user})
}

func TestNewVerificationToken(t *testing.T) {
	now := time.Now()
	v, token, err := NewVerificationToken(pendingUser(), now)
	assert.NoError(t, err)
	assert.Len(t, token, 43, "32 bytes, base64url without padding")
	assert.Equal(t, HashVerificationToken(token), v.TokenHash)
	assert.Equal(t, now.Add(24*time.Hour), v.ExpiresAt)

	_, other, _ := NewVerificationToken(pendingUser(), now)
	assert.NotEqual(t, token, other)
}

func TestVerificationToken_IsUsableFor(t *testing.T) {
	now := time.Now()
	user := pendingUser()
	v, _, _ := NewVerificationToken(user, now)

	assert.True(t, v.IsUsableFor(user, now))
	assert.False(t, v.IsUsableFor(user, v.ExpiresAt), "expired")

	changed := user
	changed.Email = "elsewhere@wgsltoy.com"
	assert.False(t, v.IsUsableFor(changed, now), "sent to an old email")

	consumed := v
	consumed.ConsumedAt = &now
	assert.False(t, consumed.IsUsableFor(user, now), "used")
}

func TestUserService_ConfirmVerification(t *testing.T) {
	m := newVerificationMocks(t)
	user := pendingUser()
	v, token, _ := NewVerificationToken(user, time.Now())

	m.verifications.EXPECT().FindByTokenHash(gomock.Any(), HashVerificationToken(token)).Return(v, nil)
	m.repo.EXPECT().FindByID(gomock.Any(), user.ID).Return(user, nil)
	m.verifications.EXPECT().Save(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, saved VerificationToken) error {
		assert.NotNil(t, saved.ConsumedAt)
		return nil
	})
	m.repo.EXPECT().Save(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, saved User) error {
		assert.Equal(t, EmailVerificationCompleted, saved.EmailVerification)
		return nil
	})

	assert.NoError(t, m.service.ConfirmVerification(context.Background(), token))
}

func TestUserService_ConfirmVerification_Rejected(t *testing.T) {
	user := pendingUser()
	verified := user
	verified.EmailVerification = EmailVerificationCompleted
	changed := user
	changed.Email = "elsewhere@wgsltoy.com"

	now := time.Now()
	fresh, _, _ := NewVerificationToken(user, now)
	expired, _, _ := NewVerificationToken(user, now.Add(-25*time.Hour))
	used := fresh
	used.ConsumedAt = &now

	tests := []struct {
		name  string
		token VerificationToken
		user  User
		want  error
	}{
		{"expired", expired, user, ErrVerificationInvalid},
		{"sent to an old email", fresh, changed, ErrVerificationInvalid},
		{"used, then verified", used, verified, ErrAlreadyVerified},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// no Save expected, so a rejected link changes nothing
			m := newVerificationMocks(t)
			m.verifications.EXPECT().FindByTokenHash(gomock.Any(), gomock.Any()).Return(tt.token, nil)
			m.repo.EXPECT().FindByID(gomock.Any(), user.ID).Return(tt.user, nil)

			assert.ErrorIs(t, m.service.ConfirmVerification(context.Background(), "token"), tt.want)
		})
	}

	t.Run("unknown", func(t *testing.T) {
		m := newVerificationMocks(t)
		m.verifications.EXPECT().FindByTokenHash(gomock.Any(), gomock.Any()).Return(VerificationToken{}, ErrNotFound)

		assert.ErrorIs(t, m.service.ConfirmVerification(context.Background(), "token"), ErrVerificationInvalid)
	})

	t.Run("missing", func(t *testing.T) {
		m := newVerificationMocks(t)
		assert.IsType(t, ValidationError{}, m.service.ConfirmVerification(context.Background(), ""))
	})
}

func TestUserService_RequestVerification(t *testing.T) {
	m := newVerificationMocks(t)
	user := pendingUser()

	m.verifications.EXPECT().CountByUserIDAndCreatedAtAfter(gomock.Any(), user.ID, gomock.Any()).Return(2, nil).Times(2)
	m.verifications.EXPECT().Save(gomock.Any(), gomock.Any()).Return(nil)
	m.mailer.EXPECT().SendVerification(gomock.Any(), user.Email, user.Username, gomock.Any()).Return(nil)

	assert.NoError(t, m.service.RequestVerification(signedIn(user)))
}

func TestUserService_RequestVerification_RateLimited(t *testing.T) {
	user := pendingUser()
	for name, counts := range map[string][2]int{"burst": {3, 3}, "daily": {0, 10}} {
		t.Run(name, func(t *testing.T) {
			// no Save or SendVerification expected
			m := newVerificationMocks(t)
			gomock.InOrder(
				m.verifications.EXPECT().CountByUserIDAndCreatedAtAfter(gomock.Any(), user.ID, gomock.Any()).Return(counts[0], nil),
				m.verifications.EXPECT().CountByUserIDAndCreatedAtAfter(gomock.Any(), user.ID, gomock.Any()).Return(counts[1], nil),
			)

			assert.ErrorIs(t, m.service.RequestVerification(signedIn(user)), ErrTooManyVerifications)
		})
	}
}

func TestUserService_RequestVerification_AlreadyVerified(t *testing.T) {
	m := newVerificationMocks(t)
	user := pendingUser()
	user.EmailVerification = EmailVerificationCompleted

	assert.ErrorIs(t, m.service.RequestVerification(signedIn(user)), ErrAlreadyVerified)
}

func TestUserService_RequestVerification_SendFailureIsOnlyLogged(t *testing.T) {
	m := newVerificationMocks(t)
	user := pendingUser()

	m.verifications.EXPECT().CountByUserIDAndCreatedAtAfter(gomock.Any(), gomock.Any(), gomock.Any()).Return(0, nil).Times(2)
	m.verifications.EXPECT().Save(gomock.Any(), gomock.Any()).Return(nil)
	m.mailer.EXPECT().SendVerification(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(errors.New("ses down"))

	assert.NoError(t, m.service.RequestVerification(signedIn(user)))
}

func TestUserService_Update_EmailChangeSendsVerification(t *testing.T) {
	m := newVerificationMocks(t)
	user := pendingUser()
	user.EmailVerification = EmailVerificationCompleted

	m.repo.EXPECT().Save(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, saved User) error {
		assert.Equal(t, EmailVerificationPending, saved.EmailVerification)
		return nil
	})
	m.verifications.EXPECT().CountByUserIDAndCreatedAtAfter(gomock.Any(), gomock.Any(), gomock.Any()).Return(0, nil).Times(2)
	m.verifications.EXPECT().Save(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, v VerificationToken) error {
		assert.Equal(t, Email("new@wgsltoy.com"), v.Email)
		return nil
	})
	m.mailer.EXPECT().SendVerification(gomock.Any(), Email("new@wgsltoy.com"), user.Username, gomock.Any()).Return(nil)

	_, err := m.service.Update(signedIn(user), UpdateUserCommand{Username: "someone", Email: "new@wgsltoy.com", Visibility: "public"})
	assert.NoError(t, err)
}

func TestUserService_Update_RateLimitedEmailChangeStillSaves(t *testing.T) {
	m := newVerificationMocks(t)
	user := pendingUser()

	m.repo.EXPECT().Save(gomock.Any(), gomock.Any()).Return(nil)
	m.verifications.EXPECT().CountByUserIDAndCreatedAtAfter(gomock.Any(), gomock.Any(), gomock.Any()).Return(3, nil).Times(2)

	updated, err := m.service.Update(signedIn(user), UpdateUserCommand{Username: "someone", Email: "new@wgsltoy.com", Visibility: "public"})
	assert.NoError(t, err)
	assert.Equal(t, Email("new@wgsltoy.com"), updated.Email)
}

func TestUserService_Update_SameEmailSendsNothing(t *testing.T) {
	m := newVerificationMocks(t)
	user := pendingUser()

	m.repo.EXPECT().Save(gomock.Any(), gomock.Any()).Return(nil)

	_, err := m.service.Update(signedIn(user), UpdateUserCommand{Username: "renamed", Email: string(user.Email), Visibility: "public"})
	assert.NoError(t, err)
}
