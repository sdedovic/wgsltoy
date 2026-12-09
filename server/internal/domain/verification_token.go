package domain

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"time"
)

const (
	verificationDuration = 24 * time.Hour

	// A user gets at most this many links in each window, counted from every link minted.
	verificationBurstLimit  = 3
	verificationBurstWindow = 5 * time.Minute
	verificationDailyLimit  = 10
	verificationDailyWindow = 24 * time.Hour

	// Kept until they've expired and left every rate limit window.
	verificationRetention = 24 * time.Hour
)

var ErrVerificationInvalid = NewError(KindInvalid, "INVALID_TOKEN", "This link is invalid or has expired.")

var ErrAlreadyVerified = NewError(KindConflict, "ALREADY_VERIFIED", "This email is already verified.")

var ErrTooManyVerifications = NewError(KindRateLimited, "TOO_MANY_REQUESTS", "Too many verification emails, try again later.")

// VerificationLink is the URL a verification email links to, carrying the raw token.
type VerificationLink func(token string) string

// VerificationToken is a link mailed to an address. Only the token's hash is kept; the raw token is in
// the mail alone.
type VerificationToken struct {
	TokenHash  []byte
	UserID     UserID
	Email      Email
	CreatedAt  time.Time
	ExpiresAt  time.Time
	ConsumedAt *time.Time
}

// NewVerificationToken makes a verification for the user's current email, and the raw token to mail.
func NewVerificationToken(user User, now time.Time) (VerificationToken, string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return VerificationToken{}, "", err
	}
	token := base64.RawURLEncoding.EncodeToString(b)
	return VerificationToken{
		TokenHash: HashVerificationToken(token),
		UserID:    user.ID,
		Email:     user.Email,
		CreatedAt: now,
		ExpiresAt: now.Add(verificationDuration),
	}, token, nil
}

// A token has 256 random bits, so a fast hash is enough.
func HashVerificationToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// IsUsableFor is whether the verification can still verify the user's current email. A link sent to an
// address the user has since changed can't.
func (v VerificationToken) IsUsableFor(user User, now time.Time) bool {
	return v.ConsumedAt == nil && now.Before(v.ExpiresAt) && v.UserID == user.ID && v.Email.Equal(user.Email)
}
