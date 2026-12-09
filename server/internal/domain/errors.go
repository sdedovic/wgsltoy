package domain

import (
	"encoding/json"
	"fmt"
)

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

// errorJSON must match server.ErrorResponse, which documents it in the OpenAPI spec.
type errorJSON struct {
	Class        string `json:"errorClass"`
	Message      string `json:"causedBy"`
	Field        string `json:"field,omitempty"`
	FieldMessage string `json:"fieldMessage,omitempty"`
}

// Error() includes Internal, which must never be sent, so responses use Message or the JSON instead.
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

func (e *Error) WithInternal(format string, args ...any) *Error {
	c := *e
	c.Internal = fmt.Sprintf(format, args...)
	return &c
}

func (e *Error) MarshalJSON() ([]byte, error) {
	return json.Marshal(errorJSON{Class: e.Class, Message: e.Message})
}

// Message is a fragment without the field, like "is too long", for showing beside the input; Error()
// makes it a sentence. Field is empty when the input isn't a request field, like an id in the path, and
// Message then names what's wrong itself.
type ValidationError struct {
	Field   string
	Message string
}

func NewValidationError(field, message string) error {
	return ValidationError{Field: field, Message: message}
}

func (e ValidationError) Error() string {
	if e.Field == "" {
		return e.Message + "."
	}
	return fmt.Sprintf("Field '%s' %s.", e.Field, e.Message)
}

func (e ValidationError) MarshalJSON() ([]byte, error) {
	body := errorJSON{Class: "VALIDATION_FAILURE", Message: e.Error(), Field: e.Field}
	if e.Field != "" {
		body.FieldMessage = e.Message
	}
	return json.Marshal(body)
}

var ErrBadLogin = NewError(KindUnauthorized, "BAD_LOGIN", "Either 'username' or 'password' are incorrect.")

var ErrUnauthorized = NewError(KindUnauthorized, "UNAUTHORIZED", "This resource requires authorization.")

var ErrNotFound = NewError(KindNotFound, "NOT_FOUND", "The requested resource was not found.")
