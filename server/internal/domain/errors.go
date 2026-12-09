package domain

import (
	"encoding/json"
	"fmt"
)

// Kind is what sort of failure an Error is. The HTTP layer maps it to a status.
type Kind int

const (
	// KindInternal is the zero value, so an Error without a kind is treated as the server's fault.
	KindInternal Kind = iota
	KindInvalid
	KindUnauthorized
	KindNotFound
	KindConflict
	KindRateLimited
)

// errorJSON is the body of an error response. It matches server.ErrorResponse.
type errorJSON struct {
	Class   string `json:"errorClass"`
	Message string `json:"causedBy"`
	Field   string `json:"field,omitempty"`
}

// Error is a failure the domain expects. Class and Message are sent to the client; Internal is only
// logged. Error() includes Internal, so it's for logs, never for responses.
type Error struct {
	Kind     Kind
	Class    string // stable, for clients to switch on
	Message  string
	Internal string
}

func NewError(kind Kind, class, message string) *Error {
	return &Error{Kind: kind, Class: class, Message: message}
}

func (e *Error) Error() string {
	if e.Internal == "" {
		return e.Message
	}
	return e.Message + ": " + e.Internal
}

// Is matches on Class, so a copy made by WithInternal still matches its sentinel.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Class == e.Class
}

// WithInternal returns a copy of e carrying detail for the log.
func (e *Error) WithInternal(format string, args ...any) *Error {
	c := *e
	c.Internal = fmt.Sprintf(format, args...)
	return &c
}

func (e *Error) MarshalJSON() ([]byte, error) {
	return json.Marshal(errorJSON{Class: e.Class, Message: e.Message})
}

// ValidationError is input that breaks a rule, naming the request field at fault. Field is empty when
// the input isn't a field, like an id in the path.
type ValidationError struct {
	Field   string
	Message string
}

func NewValidationError(field, message string) error {
	return ValidationError{Field: field, Message: message}
}

func (e ValidationError) Error() string {
	return e.Message
}

func (e ValidationError) MarshalJSON() ([]byte, error) {
	return json.Marshal(errorJSON{Class: "VALIDATION_FAILURE", Message: e.Message, Field: e.Field})
}

var ErrBadLogin = NewError(KindUnauthorized, "BAD_LOGIN", "Either 'username' or 'password' are incorrect.")

var ErrUnauthorized = NewError(KindUnauthorized, "UNAUTHORIZED", "This resource requires authorization.")

var ErrNotFound = NewError(KindNotFound, "NOT_FOUND", "The requested resource was not found.")
