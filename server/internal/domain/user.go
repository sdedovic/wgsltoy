package domain

import (
	"crypto/subtle"
	"net/mail"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"
)

//==== UserID ====\\

type UserID string

func NewUserID(s string) (UserID, error) {
	id, err := uuid.Parse(s)
	if err != nil {
		return "", NewValidationError("", "Supplied user id is not valid!")
	}
	return UserID(id.String()), nil
}

func GenerateUserID() UserID {
	return UserID(uuid.New().String())
}

//==== Username ====\\

// 5 to 15 chars: a letter, then letters, digits, -, _ or .
var usernameRegex = regexp.MustCompile(`^[[:alpha:]][[:alnum:]-_.]{4,14}$`)

// names that could pass for staff or system accounts
var usernameBlacklist = []string{
	"about", "access", "account", "accounts", "address", "admin", "administration", "advertising", "affiliate", "affiliates",
	"analytics", "anonymous", "archive", "authentication", "backup", "banner", "banners", "billing", "business", "careers",
	"contact", "contest", "dashboard", "delete", "deleteme", "deleted", "download", "downloads", "favorite", "feedback",
	"guest", "information", "mailer", "mailing", "manager", "marketing", "newsletter", "operator", "password", "postmaster",
	"project", "projects", "random", "register", "registration", "settings", "subscribe", "support", "supportsystem", "username",
	"website", "websites", "webmaster", "webmail", "yourname", "yourusername", "yoursite", "yourdomain",
}

// separate from other validation errors, so attempts can be logged
var ErrUsernameBanned = NewValidationError("username", "Supplied username is not permitted!")

var ErrUsernameTaken = NewError(KindConflict, "USERNAME_TAKEN", "Username is already taken!")

var ErrBadInviteCode = NewValidationError("inviteCode", "Supplied invite code is not valid!")

// InviteCode is the code needed to register. Empty means registration is open.
type InviteCode string

func (c InviteCode) Accepts(s string) bool {
	return c == "" || subtle.ConstantTimeCompare([]byte(c), []byte(s)) == 1
}

type Username string

func NewUsername(s string) (Username, error) {
	if len(s) == 0 {
		return "", NewValidationError("username", "Field 'username' is required!")
	}
	if !usernameRegex.MatchString(s) {
		return "", NewValidationError("username", "Supplied username is not valid!")
	}
	for _, element := range usernameBlacklist {
		if strings.EqualFold(s, element) {
			return "", ErrUsernameBanned
		}
	}
	return Username(s), nil
}

//==== Email ====\\

var ErrEmailTaken = NewError(KindConflict, "EMAIL_TAKEN", "Email is already taken!")

type Email string

// the longest address SMTP allows
const MaxEmailBytes = 254

func NewEmail(s string) (Email, error) {
	s = strings.TrimSpace(s)
	if len(s) == 0 {
		return "", NewValidationError("email", "Field 'email' is required!")
	}
	addr, err := mail.ParseAddress(s)
	// a display name, comment or angle brackets parse, but aren't a bare address
	if err != nil || addr.Address != s || len(s) > MaxEmailBytes {
		return "", NewValidationError("email", "Field 'email' is not valid!")
	}
	if domain := s[strings.LastIndex(s, "@")+1:]; !strings.Contains(domain, ".") {
		return "", NewValidationError("email", "Field 'email' is not valid!")
	}
	// ASCII only: Unicode lookalikes would pass as distinct accounts, and Go's case folding
	// would disagree with Postgres lower(). International domains still work as punycode.
	for i := range len(s) {
		if s[i] >= utf8.RuneSelf {
			return "", NewValidationError("email", "Field 'email' is not valid!")
		}
	}
	return Email(s), nil
}

// Equal ignores case, since emails are unique ignoring case. Emails are ASCII, so this
// agrees with the lower(email) unique index.
func (e Email) Equal(other Email) bool {
	return strings.EqualFold(string(e), string(other))
}

type EmailVerification string

const (
	EmailVerificationPending   EmailVerification = "pending"
	EmailVerificationCompleted EmailVerification = "completed"
)

//==== Password ====\\

type Password string

// Bounds the hashing work a request can ask for, since Argon2 reads the whole input.
const MaxPasswordBytes = 1024

// Login doesn't use this, so tightening the policy doesn't lock out existing users.
func NewPassword(s string) (Password, error) {
	if len(s) == 0 {
		return "", NewValidationError("password", "Field 'password' is required!")
	}
	if utf8.RuneCountInString(s) < 10 {
		return "", NewValidationError("password", "Supplied password is too short!")
	}
	if len(s) > MaxPasswordBytes {
		return "", NewValidationError("password", "Supplied password is too long!")
	}
	return Password(s), nil
}

//==== UserVisibility ====\\

// NewUserVisibility validates that the value is one of the two visibility levels supported for user accounts.
func NewUserVisibility(s string) (Visibility, error) {
	switch Visibility(s) {
	case VisibilityPrivate, VisibilityPublic:
		return Visibility(s), nil
	case "":
		return "", NewValidationError("visibility", "Field 'visibility' may not be empty!")
	default:
		return "", NewValidationError("visibility", "Field 'visibility' must be one of 'private' or 'public'!")
	}
}

//==== User ====\\

type User struct {
	ID                UserID
	CreatedAt         time.Time
	UpdatedAt         time.Time
	Username          Username
	Email             Email
	EmailVerification EmailVerification
	PasswordHash      string
	Visibility        Visibility
	IsAdmin           bool
}

type UserChanges struct {
	Username   Username
	Email      Email
	Visibility Visibility
}

func (u *User) Apply(changes UserChanges, updatedAt time.Time) {
	u.Username = changes.Username
	// a casing change is the same address, so it stays verified
	if !changes.Email.Equal(u.Email) {
		u.EmailVerification = EmailVerificationPending
	}
	u.Email = changes.Email
	u.Visibility = changes.Visibility
	u.UpdatedAt = updatedAt
}

func (u User) IsVisibleTo(p Principal) bool {
	return p.User.IsAdmin || u.Visibility != VisibilityPrivate || u.ID == p.User.ID
}

func (u User) IsEditableBy(p Principal) bool {
	return p.User.IsAdmin || u.ID == p.User.ID
}

//==== Profile ====\\

// What others see of a user. A private account shows only its username.
type Profile struct {
	Username  Username
	Private   bool
	CreatedAt *time.Time
}

func (u User) ProfileFor(p Principal) Profile {
	if !u.IsVisibleTo(p) {
		return Profile{Username: u.Username, Private: true}
	}
	createdAt := u.CreatedAt
	return Profile{Username: u.Username, CreatedAt: &createdAt}
}
