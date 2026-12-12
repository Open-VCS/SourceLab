package authapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
)

// Error is the HTTP-facing error type returned by this package. Status is the
// HTTP status code and Message is the value written to the flat JSON error
// envelope used by the existing VersionLab API ({"error": "..."}).
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return e.Message }

func newError(status int, message string) *Error {
	return &Error{Status: status, Message: message}
}

func errInvalidCredentials() *Error {
	return newError(http.StatusUnauthorized, "invalid credentials")
}

func errUserAlreadyExists() *Error {
	return newError(http.StatusConflict, "user already exists")
}

func errAuthenticationRequired() *Error {
	return newError(http.StatusUnauthorized, "authentication required")
}

func errAccountSuspended() *Error {
	return newError(http.StatusForbidden, "account suspended")
}

func errRegistrationDisabled() *Error {
	return newError(http.StatusForbidden, "public registration is disabled")
}

func errCSRF() *Error {
	return newError(http.StatusForbidden, "permission denied: CSRF token validation failed")
}

func errInvalidOperation(message string) *Error {
	return newError(http.StatusUnprocessableEntity, "invalid operation: "+message)
}

func errNotFound(message string) *Error {
	return newError(http.StatusNotFound, "not found: "+message)
}

func errOrigin(message string) *Error {
	return newError(http.StatusForbidden, "permission denied: "+message)
}

func errInternal(err error) *Error {
	return newError(http.StatusInternalServerError, fmt.Sprintf("internal error: %v", err))
}

// WriteError writes err using the API's flat error envelope. Unknown errors are
// reported as a 500 without leaking the underlying value.
func WriteError(w http.ResponseWriter, err error) {
	var apiErr *Error
	if !errors.As(err, &apiErr) {
		apiErr = newError(http.StatusInternalServerError, "internal error")
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(apiErr.Status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": apiErr.Message})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
