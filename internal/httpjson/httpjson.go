// Package httpjson writes the JSON response envelope shared by the HTTP APIs.
package httpjson

import (
	"encoding/json"
	"net/http"
)

// WriteJSON encodes body as JSON with the project's standard content type.
func WriteJSON(w http.ResponseWriter, status int, body any) {
	_ = WriteJSONResult(w, status, body)
}

// WriteJSONResult is WriteJSON for callers that observe completed responses.
func WriteJSONResult(w http.ResponseWriter, status int, body any) error {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	return json.NewEncoder(w).Encode(body)
}

// WriteError writes the flat {"error": "..."} envelope used by the APIs.
func WriteError(w http.ResponseWriter, status int, message string) {
	WriteJSON(w, status, map[string]string{"error": message})
}
