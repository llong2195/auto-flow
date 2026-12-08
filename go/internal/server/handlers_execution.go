package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/autoflow/autoflow-go/internal/core"
	"github.com/google/uuid"
)

type executeWorkflowRequest struct {
	Payload json.RawMessage `json:"payload"`
}

type executeWorkflowResponse struct {
	ExecutionID uuid.UUID            `json:"execution_id"`
	WorkflowID  uuid.UUID            `json:"workflow_id"`
	Status      core.ExecutionStatus `json:"status"`
	CreatedAt   time.Time            `json:"created_at"`
}

type listExecutionsResponse struct {
	Executions []core.Execution `json:"executions"`
}

type cancelExecutionResponse struct {
	ExecutionID uuid.UUID `json:"execution_id"`
	Status      string    `json:"status"`
}

func handleExecuteWorkflow(state *AppState) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := parseUUIDParam(r, "id")
		if err != nil {
			writeError(w, http.StatusBadRequest, errCodeBadRequest, err.Error())
			return
		}

		body, err := readBodyLimited(w, r)
		if err != nil {
			writeError(w, http.StatusBadRequest, errCodeBadRequest, err.Error())
			return
		}

		var req executeWorkflowRequest
		trimmed := bytes.TrimSpace(body)
		if len(trimmed) > 0 {
			if trimmed[0] != '{' {
				writeError(w, http.StatusBadRequest, errCodeBadRequest, "invalid JSON body: expected JSON object")
				return
			}
			if err := json.Unmarshal(trimmed, &req); err != nil {
				writeError(w, http.StatusBadRequest, errCodeBadRequest, fmt.Sprintf("invalid JSON body: %v", err))
				return
			}
		}

		wf, err := state.Storage.Workflows().GetByID(r.Context(), id)
		if err != nil {
			writeDomainError(w, err)
			return
		}

		if err := core.ValidateWorkflowWithResolver(wf, state.Registry); err != nil {
			writeDomainError(w, err)
			return
		}

		exec, err := SpawnExecution(r.Context(), state, wf, req.Payload)
		if err != nil {
			writeDomainError(w, err)
			return
		}

		writeJSON(w, http.StatusAccepted, executeWorkflowResponse{
			ExecutionID: exec.ID,
			WorkflowID:  exec.WorkflowID,
			Status:      exec.Status,
			CreatedAt:   exec.CreatedAt,
		})
	}
}

func handleListWorkflowExecutions(state *AppState) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := parseUUIDParam(r, "id")
		if err != nil {
			writeError(w, http.StatusBadRequest, errCodeBadRequest, err.Error())
			return
		}

		if _, err := state.Storage.Workflows().GetByID(r.Context(), id); err != nil {
			writeDomainError(w, err)
			return
		}

		limit, offset, err := parsePaginationParams(r)
		if err != nil {
			writeError(w, http.StatusBadRequest, errCodeBadRequest, err.Error())
			return
		}

		executions, err := state.Storage.Executions().ListByWorkflow(r.Context(), id, limit, offset)
		if err != nil {
			writeDomainError(w, err)
			return
		}
		if executions == nil {
			executions = []core.Execution{}
		}
		writeJSON(w, http.StatusOK, listExecutionsResponse{Executions: executions})
	}
}

func handleGetExecutionDetail(state *AppState) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := parseUUIDParam(r, "id")
		if err != nil {
			writeError(w, http.StatusBadRequest, errCodeBadRequest, err.Error())
			return
		}

		detail, err := state.Storage.Executions().GetDetail(r.Context(), id)
		if err != nil {
			writeDomainError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, detail)
	}
}

func handleCancelExecution(state *AppState) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := parseUUIDParam(r, "id")
		if err != nil {
			writeError(w, http.StatusBadRequest, errCodeBadRequest, err.Error())
			return
		}

		exec, err := state.Storage.Executions().GetExecution(r.Context(), id)
		if err != nil {
			writeDomainError(w, err)
			return
		}

		if exec.Status.IsTerminal() {
			writeError(
				w,
				http.StatusConflict,
				errCodeConflict,
				fmt.Sprintf("execution '%s' already finished with status '%s'", id, exec.Status),
			)
			return
		}

		cancel, ok := state.cancelFunc(id)
		if !ok {
			writeError(
				w,
				http.StatusConflict,
				errCodeConflict,
				fmt.Sprintf("execution '%s' is no longer active", id),
			)
			return
		}

		cancel()

		writeJSON(w, http.StatusAccepted, cancelExecutionResponse{
			ExecutionID: id,
			Status:      "cancelling",
		})
	}
}

func parsePaginationParams(r *http.Request) (limit, offset int, err error) {
	limit = 20
	offset = 0

	q := r.URL.Query()
	if rawLimit := q.Get("limit"); rawLimit != "" {
		parsed, parseErr := strconv.Atoi(rawLimit)
		if parseErr != nil {
			return 0, 0, fmt.Errorf("invalid limit %q: %w", rawLimit, parseErr)
		}
		if parsed < 1 {
			limit = 1
		} else if parsed > 100 {
			limit = 100
		} else {
			limit = parsed
		}
	}

	if rawOffset := q.Get("offset"); rawOffset != "" {
		parsed, parseErr := strconv.Atoi(rawOffset)
		if parseErr != nil {
			return 0, 0, fmt.Errorf("invalid offset %q: %w", rawOffset, parseErr)
		}
		if parsed < 0 {
			offset = 0
		} else {
			offset = parsed
		}
	}

	return limit, offset, nil
}
