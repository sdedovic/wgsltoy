package domain

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestNewEmail(t *testing.T) {
	email, err := NewEmail(" Someone@WGSLToy.com ")
	assert.NoError(t, err)
	assert.Equal(t, Email("Someone@WGSLToy.com"), email, "trimmed, casing kept")

	invalid := []string{
		"   ",
		"foo",
		"Foo <foo@wgsltoy.com>",
		"<foo@wgsltoy.com>",
		"foo@wgsltoy.com (note)",
		"foo@localhost",
		"josé@wgsltoy.com",
		"ſam@wgsltoy.com",
		"foo@münchen.de",
		strings.Repeat("a", MaxEmailBytes) + "@wgsltoy.com",
	}
	for _, s := range invalid {
		_, err := NewEmail(s)
		assert.IsType(t, ValidationError{}, err, s)
	}
}

func TestUser_Apply_EmailCasingKeepsVerification(t *testing.T) {
	user := pendingUser()
	user.EmailVerification = EmailVerificationCompleted

	user.Apply(UserChanges{Username: user.Username, Email: "SomeOne@wgsltoy.com", Visibility: VisibilityPublic}, time.Now())
	assert.Equal(t, Email("SomeOne@wgsltoy.com"), user.Email)
	assert.Equal(t, EmailVerificationCompleted, user.EmailVerification)

	user.Apply(UserChanges{Username: user.Username, Email: "elsewhere@wgsltoy.com", Visibility: VisibilityPublic}, time.Now())
	assert.Equal(t, EmailVerificationPending, user.EmailVerification)
}
