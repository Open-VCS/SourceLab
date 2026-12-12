package projectapi

import (
	"encoding/json"
	"net/http"

	"github.com/Open-VCS/SourceLab/internal/httpjson"
)

// apiError carries the HTTP status and error message used by the Rust
// AppError/DomainError boundary. The rendered body is {"error": message}.
type apiError struct {
	status  int
	message string
}

func (e *apiError) Error() string { return e.message }

func errAuthenticationRequired() *apiError {
	return &apiError{status: http.StatusUnauthorized, message: "authentication required"}
}

func errNotFound(message string) *apiError {
	return &apiError{status: http.StatusNotFound, message: "not found: " + message}
}

func errConflict(message string) *apiError {
	return &apiError{status: http.StatusConflict, message: "conflict: " + message}
}

func errInvalidOperation(message string) *apiError {
	return &apiError{status: http.StatusUnprocessableEntity, message: "invalid operation: " + message}
}

func errPermissionDenied(message string) *apiError {
	return &apiError{status: http.StatusForbidden, message: "permission denied: " + message}
}

func errBadRequest(message string) *apiError {
	return &apiError{status: http.StatusBadRequest, message: message}
}

func errInternal(message string) *apiError {
	return &apiError{status: http.StatusInternalServerError, message: "internal error: " + message}
}

// writeJSON writes body as the API's JSON envelope. A nil body is written as an
// intentional empty-body response (status and content type only), matching the
// Rust baseline's empty 204 replies; httpjson.WriteJSON would encode "null".
func writeJSON(w http.ResponseWriter, status int, body any) {
	if body == nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		return
	}
	httpjson.WriteJSON(w, status, body)
}

func writeError(w http.ResponseWriter, err *apiError) {
	httpjson.WriteError(w, err.status, err.message)
}

func writeInternal(w http.ResponseWriter, err error) {
	writeError(w, errInternal(err.Error()))
}

// decodeJSON decodes a request body, mapping malformed or invalid bodies to the
// 400 Bad Request response Actix's Json extractor produces.
func decodeJSON(r *http.Request, dst any) *apiError {
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		return errBadRequest("invalid request body")
	}
	return nil
}
