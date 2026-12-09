package domain

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"go.uber.org/mock/gomock"
)

// passthroughTx runs transactions inline, without a database.
func passthroughTx(ctrl *gomock.Controller) *MockTransactor {
	tx := NewMockTransactor(ctrl)
	tx.EXPECT().InTransaction(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx context.Context, fn func(context.Context) error) error {
		return fn(ctx)
	}).AnyTimes()
	return tx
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

	recased := user
	recased.Email = "SomeOne@wgsltoy.com"
	assert.True(t, v.IsUsableFor(recased, now), "same email, other casing")

	consumed := v
	consumed.ConsumedAt = &now
	assert.False(t, consumed.IsUsableFor(user, now), "used")
}
