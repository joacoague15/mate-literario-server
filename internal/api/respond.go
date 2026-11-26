// Package api holds the JSON request and response helpers shared by every
// HTTP handler, so the whole API speaks one format.
package api

import (
	"encoding/json"
	"net/http"
)

// RequestIDHeader carries the server-generated id of each request.
const RequestIDHeader = "X-Request-Id"

type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// WriteJSON writes v as a JSON response with the given status.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	// The status line is already sent, so an encode error (usually a client
	// that hung up) cannot be reported to anyone.
	_ = json.NewEncoder(w).Encode(v)
}

// WriteError writes the API's single error shape: {"error":{"code","message"}}.
func WriteError(w http.ResponseWriter, status int, code, message string) {
	WriteJSON(w, status, errorBody{Error: errorDetail{Code: code, Message: message}})
}

// WriteInvalidJSON answers a body that DecodeJSON rejected.
func WriteInvalidJSON(w http.ResponseWriter) {
	WriteError(w, http.StatusBadRequest, "invalid_json", "request body must be a single JSON object with only the documented fields")
}
