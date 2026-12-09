package server

import (
	"errors"
	"net/http"

	"go.uber.org/zap"

	"github.com/sdedovic/wgsltoy/internal/domain"
)

// RequestError is a client error found before the request reaches the domain, like an unreadable body.
type RequestError struct {
	Status  int
	Class   string
	Message string
}

func (e RequestError) Error() string {
	return e.Message
}

var ErrUnsupportedMediaType = RequestError{http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE",
	"Content-Type must be application/json, application/x-www-form-urlencoded or multipart/form-data."}

var ErrBodyTooLarge = RequestError{http.StatusRequestEntityTooLarge, "BODY_TOO_LARGE", "Request body is too large."}

var ErrNotAcceptable = RequestError{http.StatusNotAcceptable, "NOT_ACCEPTABLE", "This resource is only available as HTML."}

// ErrorResponse is the body of every error response. Domain errors serialize to it themselves.
type ErrorResponse struct {
	Class   string `json:"errorClass"`
	Message string `json:"causedBy"`
	Field   string `json:"field,omitempty"` // the request field at fault, for validation errors
} // @name Error

var errUnexpected = ErrorResponse{"UNKNOWN", "An unexpected error occurred!", ""}

var statusByKind = map[domain.Kind]int{
	domain.KindInternal:     http.StatusInternalServerError,
	domain.KindInvalid:      http.StatusBadRequest,
	domain.KindUnauthorized: http.StatusUnauthorized,
	domain.KindNotFound:     http.StatusNotFound,
	domain.KindConflict:     http.StatusConflict,
	domain.KindRateLimited:  http.StatusTooManyRequests,
}

// ClientError is the status and message for an error the client caused. ok is false for anything else,
// which is a server error and shouldn't be shown.
func ClientError(err error) (status int, message string, ok bool) {
	status, _, message = classify(err)
	return status, message, status < http.StatusInternalServerError
}

// classify finds the status for err, and the body and message the client is shown in its place.
func classify(err error) (status int, body any, message string) {
	var requestError RequestError
	var validationError domain.ValidationError
	var domainError *domain.Error
	switch {
	case errors.As(err, &requestError):
		return requestError.Status, ErrorResponse{requestError.Class, requestError.Message, ""}, requestError.Message
	case errors.As(err, &validationError):
		return http.StatusUnprocessableEntity, validationError, validationError.Message
	case errors.As(err, &domainError):
		status, ok := statusByKind[domainError.Kind]
		if ok && status < http.StatusInternalServerError {
			return status, domainError, domainError.Message
		}
	}
	return http.StatusInternalServerError, errUnexpected, errUnexpected.Message
}

// WriteError writes err as JSON when the client asks for it, otherwise as a plain page. A browser that
// needs to log in is sent to the login page instead.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	status, body, message := classify(err)
	var domainError *domain.Error
	switch {
	case status >= http.StatusInternalServerError:
		Logger(r.Context()).Error("request failed", zap.Error(err))
	case errors.As(err, &domainError) && domainError.Internal != "":
		// other client errors are noise, unless they carry something for the log
		Logger(r.Context()).Warn("request failed", zap.Error(err))
	}

	if WantsJSON(r) {
		if err := WriteJSON(w, status, body); err != nil {
			Logger(r.Context()).Error("failed writing error response", zap.Error(err))
		}
		return
	}
	if errors.Is(err, domain.ErrUnauthorized) {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	http.Error(w, message, status)
}
