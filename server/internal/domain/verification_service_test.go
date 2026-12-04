package domain

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"go.uber.org/mock/gomock"
	"go.uber.org/zap"
)

func testLink(token string) string {
	return "https://wgsltoy.com/verify-email#" + token
}

type verificationMocks struct {
	tokens  *MockVerificationTokenRepository
	users   *MockUserRepository
	mailer  *MockMailer
	service VerificationService
}

func newVerificationMocks(t *testing.T) verificationMocks {
	ctrl := gomock.NewController(t)
	m := verificationMocks{
		tokens: NewMockVerificationTokenRepository(ctrl),
		users:  NewMockUserRepository(ctrl),
		mailer: NewMockMailer(ctrl),
	}
	m.service = NewVerificationService(m.tokens, m.users, passthroughTx(ctrl), m.mailer, testLink, zap.NewNop())
	return m
}

func TestVerificationService_IssueThenSend(t *testing.T) {
	m := newVerificationMocks(t)
	user := pendingUser()

	m.tokens.EXPECT().CountByUserIDAndCreatedAtAfter(gomock.Any(), user.ID, gomock.Any()).Return(0, nil).Times(2)
	var saved VerificationToken
	m.tokens.EXPECT().Save(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, v VerificationToken) error {
		saved = v
		return nil
	})
	m.mailer.EXPECT().SendVerification(gomock.Any(), user.Email, user.Username, gomock.Any()).
		DoAndReturn(func(_ context.Context, _ Email, _ Username, link string) error {
			token := strings.TrimPrefix(link, "https://wgsltoy.com/verify-email#")
			assert.Equal(t, saved.TokenHash, HashVerificationToken(token), "the mailed token is the saved one")
			return nil
		})

	token, err := m.service.Issue(context.Background(), user)
	assert.NoError(t, err)
	assert.Equal(t, user.Email, saved.Email)
	m.service.Send(context.Background(), user, token)
}

func TestVerificationService_Issue_RateLimited(t *testing.T) {
	user := pendingUser()
	for name, counts := range map[string][2]int{"burst": {3, 3}, "daily": {0, 10}} {
		t.Run(name, func(t *testing.T) {
			// no Save expected
			m := newVerificationMocks(t)
			gomock.InOrder(
				m.tokens.EXPECT().CountByUserIDAndCreatedAtAfter(gomock.Any(), user.ID, gomock.Any()).Return(counts[0], nil),
				m.tokens.EXPECT().CountByUserIDAndCreatedAtAfter(gomock.Any(), user.ID, gomock.Any()).Return(counts[1], nil),
			)

			_, err := m.service.Issue(context.Background(), user)
			assert.ErrorIs(t, err, ErrTooManyVerifications)
		})
	}
}

func TestVerificationService_Send_FailureIsOnlyLogged(t *testing.T) {
	m := newVerificationMocks(t)
	m.mailer.EXPECT().SendVerification(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(errors.New("ses down"))

	m.service.Send(context.Background(), pendingUser(), "token")
}

func TestVerificationService_Request(t *testing.T) {
	m := newVerificationMocks(t)
	user := pendingUser()

	m.tokens.EXPECT().CountByUserIDAndCreatedAtAfter(gomock.Any(), user.ID, gomock.Any()).Return(2, nil).Times(2)
	m.tokens.EXPECT().Save(gomock.Any(), gomock.Any()).Return(nil)
	m.mailer.EXPECT().SendVerification(gomock.Any(), user.Email, user.Username, gomock.Any()).Return(nil)

	assert.NoError(t, m.service.Request(signedIn(user)))
}

func TestVerificationService_Request_AlreadyVerified(t *testing.T) {
	m := newVerificationMocks(t)
	user := pendingUser()
	user.EmailVerification = EmailVerificationCompleted

	assert.ErrorIs(t, m.service.Request(signedIn(user)), ErrAlreadyVerified)
}

func TestVerificationService_Confirm(t *testing.T) {
	m := newVerificationMocks(t)
	user := pendingUser()
	v, token, _ := NewVerificationToken(user, time.Now())

	m.tokens.EXPECT().FindByTokenHash(gomock.Any(), HashVerificationToken(token)).Return(v, nil)
	m.users.EXPECT().FindByID(gomock.Any(), user.ID).Return(user, nil)
	m.tokens.EXPECT().Save(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, saved VerificationToken) error {
		assert.NotNil(t, saved.ConsumedAt)
		return nil
	})
	m.users.EXPECT().Save(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, saved User) error {
		assert.Equal(t, EmailVerificationCompleted, saved.EmailVerification)
		return nil
	})

	assert.NoError(t, m.service.Confirm(context.Background(), token))
}

func TestVerificationService_Confirm_Rejected(t *testing.T) {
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
			m.tokens.EXPECT().FindByTokenHash(gomock.Any(), gomock.Any()).Return(tt.token, nil)
			m.users.EXPECT().FindByID(gomock.Any(), user.ID).Return(tt.user, nil)

			assert.ErrorIs(t, m.service.Confirm(context.Background(), "token"), tt.want)
		})
	}

	t.Run("unknown", func(t *testing.T) {
		m := newVerificationMocks(t)
		m.tokens.EXPECT().FindByTokenHash(gomock.Any(), gomock.Any()).Return(VerificationToken{}, ErrNotFound)

		assert.ErrorIs(t, m.service.Confirm(context.Background(), "token"), ErrVerificationInvalid)
	})

	t.Run("missing", func(t *testing.T) {
		m := newVerificationMocks(t)
		assert.IsType(t, ValidationError{}, m.service.Confirm(context.Background(), ""))
	})
}
