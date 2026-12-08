package server

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/autoflow/autoflow-go/internal/core"
	"github.com/autoflow/autoflow-go/internal/storage"
)

// Error code constants matching API-SPEC.md.
const (
	errCodeBadRequest      = "BAD_REQUEST"
	errCodeNotFound        = "NOT_FOUND"
	errCodeConflict        = "CONFLICT"
	errCodeValidationError = "VALIDATION_ERROR"
	errCodeInternalError   = "INTERNAL_ERROR"
)

type errorEnvelope struct {
	Error errorBody `json:"error"`
}

type errorBody struct {
	Code    string                 `json:"code"`
	Message string                 `json:"message"`
	Details []core.ValidationIssue `json:"details,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	encoded, err := json.Marshal(payload)
	if err != nil {
		slog.Error("failed to marshal JSON response", "error", err)
		writeError(w, http.StatusInternalServerError, errCodeInternalError, "failed to encode response")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if _, err := w.Write(encoded); err != nil {
		slog.Debug("failed writing HTTP response body", "error", err)
	}
}

func writeError(w http.ResponseWriter, status int, code, message string, details ...core.ValidationIssue) {
	body := errorEnvelope{
		Error: errorBody{
			Code:    code,
			Message: message,
			Details: details,
		},
	}

	encoded, err := json.Marshal(body)
	if err != nil {
		slog.Error("failed to marshal error response", "error", err)
		http.Error(w, `{"error":{"code":"INTERNAL_ERROR","message":"internal server error"}}`, http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if _, err := w.Write(encoded); err != nil {
		slog.Debug("failed writing HTTP error body", "error", err)
	}
}

func writeDomainError(w http.ResponseWriter, err error) {
	if err == nil {
		return
	}

	var valErr *core.ValidationError
	if errors.As(err, &valErr) {
		writeError(w, http.StatusUnprocessableEntity, errCodeValidationError, valErr.Error(), valErr.Issues...)
		return
	}

	switch {
	case errors.Is(err, core.ErrEmptyWorkflowName):
		writeError(w, http.StatusBadRequest, errCodeBadRequest, err.Error())
	case errors.Is(err, storage.ErrNotFound):
		writeError(w, http.StatusNotFound, errCodeNotFound, err.Error())
	case errors.Is(err, storage.ErrConflict):
		writeError(w, http.StatusConflict, errCodeConflict, err.Error())
	default:
		slog.Error("internal server error", "error", err)
		writeError(w, http.StatusInternalServerError, errCodeInternalError, err.Error())
	}
}
