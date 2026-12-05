package projectapi

import (
	"encoding/json"
	"net/http"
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

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if body == nil {
		return
	}
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, err *apiError) {
	writeJSON(w, err.status, map[string]string{"error": err.message})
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
