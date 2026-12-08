package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/autoflow/autoflow-go/internal/core"
	"github.com/autoflow/autoflow-go/internal/storage"
	"github.com/google/uuid"
)

const maxRequestBodyBytes = 10 << 20 // 10 MiB

type upsertWorkflowRequest struct {
	Name        string              `json:"name"`
	Description string              `json:"description"`
	Nodes       []core.WorkflowNode `json:"nodes"`
	Edges       []core.WorkflowEdge `json:"edges"`
}

type listWorkflowsResponse struct {
	Workflows []storage.WorkflowSummary `json:"workflows"`
}

type validateWorkflowResponse struct {
	Valid  bool                   `json:"valid"`
	Errors []core.ValidationIssue `json:"errors"`
}

func handleCreateWorkflow(state *AppState) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req upsertWorkflowRequest
		if err := decodeJSONObjectBody(w, r, &req); err != nil {
			writeError(w, http.StatusBadRequest, errCodeBadRequest, err.Error())
			return
		}
		if err := validateUpsertPayload(&req); err != nil {
			writeDomainError(w, err)
			return
		}

		wf := core.NewWorkflow(strings.TrimSpace(req.Name), req.Description, req.Nodes, req.Edges)
		created, err := state.Storage.Workflows().Create(r.Context(), wf)
		if err != nil {
			writeDomainError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, created)
	}
}

func handleListWorkflows(state *AppState) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		workflows, err := state.Storage.Workflows().List(r.Context())
		if err != nil {
			writeDomainError(w, err)
			return
		}
		if workflows == nil {
			workflows = []storage.WorkflowSummary{}
		}
		writeJSON(w, http.StatusOK, listWorkflowsResponse{Workflows: workflows})
	}
}

func handleGetWorkflow(state *AppState) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := parseUUIDParam(r, "id")
		if err != nil {
			writeError(w, http.StatusBadRequest, errCodeBadRequest, err.Error())
			return
		}

		wf, err := state.Storage.Workflows().GetByID(r.Context(), id)
		if err != nil {
			writeDomainError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, wf)
	}
}

func handleUpdateWorkflow(state *AppState) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := parseUUIDParam(r, "id")
		if err != nil {
			writeError(w, http.StatusBadRequest, errCodeBadRequest, err.Error())
			return
		}

		var req upsertWorkflowRequest
		if err := decodeJSONObjectBody(w, r, &req); err != nil {
			writeError(w, http.StatusBadRequest, errCodeBadRequest, err.Error())
			return
		}
		if err := validateUpsertPayload(&req); err != nil {
			writeDomainError(w, err)
			return
		}

		now := time.Now().UTC().Round(0)
		wf := core.Workflow{
			ID:          id,
			Name:        strings.TrimSpace(req.Name),
			Description: req.Description,
			Nodes:       req.Nodes,
			Edges:       req.Edges,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		updated, err := state.Storage.Workflows().Update(r.Context(), wf)
		if err != nil {
			writeDomainError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, updated)
	}
}

func handleDeleteWorkflow(state *AppState) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := parseUUIDParam(r, "id")
		if err != nil {
			writeError(w, http.StatusBadRequest, errCodeBadRequest, err.Error())
			return
		}

		if err := state.Storage.Workflows().Delete(r.Context(), id); err != nil {
			writeDomainError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func handleValidateWorkflow(state *AppState) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := parseUUIDParam(r, "id")
		if err != nil {
			writeError(w, http.StatusBadRequest, errCodeBadRequest, err.Error())
			return
		}

		wf, err := state.Storage.Workflows().GetByID(r.Context(), id)
		if err != nil {
			writeDomainError(w, err)
			return
		}

		if err := core.ValidateWorkflowWithResolver(wf, state.Registry); err != nil {
			var valErr *core.ValidationError
			if errors.As(err, &valErr) {
				issues := valErr.Issues
				if issues == nil {
					issues = []core.ValidationIssue{}
				}
				writeJSON(w, http.StatusOK, validateWorkflowResponse{
					Valid:  false,
					Errors: issues,
				})
				return
			}
			writeDomainError(w, err)
			return
		}

		writeJSON(w, http.StatusOK, validateWorkflowResponse{
			Valid:  true,
			Errors: []core.ValidationIssue{},
		})
	}
}

// validateUpsertPayload checks basic structural integrity on save so drafts can still
// be persisted before adding triggers or configs, while preventing duplicate IDs or broken foreign keys.
func validateUpsertPayload(req *upsertWorkflowRequest) error {
	if strings.TrimSpace(req.Name) == "" {
		return core.ErrEmptyWorkflowName
	}
	if req.Nodes == nil {
		req.Nodes = []core.WorkflowNode{}
	}
	if req.Edges == nil {
		req.Edges = []core.WorkflowEdge{}
	}

	var issues []core.ValidationIssue
	nodeIDs := make(map[string]struct{}, len(req.Nodes))
	for _, node := range req.Nodes {
		if strings.TrimSpace(node.ID) == "" {
			issues = append(issues, core.NewValidationIssue(
				core.ValidationEmptyNodeID,
				nil,
				"node id must not be empty",
			))
			continue
		}
		if _, exists := nodeIDs[node.ID]; exists {
			idCopy := node.ID
			issues = append(issues, core.NewValidationIssue(
				core.ValidationDuplicateNodeID,
				&idCopy,
				fmt.Sprintf("duplicate node id '%s'", node.ID),
			))
			continue
		}
		nodeIDs[node.ID] = struct{}{}
	}

	edgeIDs := make(map[string]struct{}, len(req.Edges))
	for _, edge := range req.Edges {
		if strings.TrimSpace(edge.ID) == "" {
			issues = append(issues, core.NewValidationIssue(
				core.ValidationEmptyEdgeID,
				nil,
				"edge id must not be empty",
			))
		} else if _, exists := edgeIDs[edge.ID]; exists {
			issues = append(issues, core.NewValidationIssue(
				core.ValidationDuplicateEdgeID,
				nil,
				fmt.Sprintf("duplicate edge id '%s'", edge.ID),
			))
		} else {
			edgeIDs[edge.ID] = struct{}{}
		}

		_, srcOK := nodeIDs[edge.SourceNodeID]
		_, dstOK := nodeIDs[edge.TargetNodeID]
		if !srcOK || !dstOK {
			issues = append(issues, core.NewValidationIssue(
				core.ValidationUnknownEdgeNode,
				nil,
				fmt.Sprintf(
					"edge '%s' references unknown node(s): '%s' -> '%s'",
					edge.ID,
					edge.SourceNodeID,
					edge.TargetNodeID,
				),
			))
		} else if edge.SourceNodeID == edge.TargetNodeID {
			srcCopy := edge.SourceNodeID
			issues = append(issues, core.NewValidationIssue(
				core.ValidationSelfLoop,
				&srcCopy,
				fmt.Sprintf("edge '%s' creates a self-loop on node '%s'", edge.ID, edge.SourceNodeID),
			))
		}
	}

	if len(issues) > 0 {
		return core.NewValidationError(issues)
	}
	return nil
}

func readBodyLimited(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	if r.Body == nil {
		return nil, nil
	}
	limited := http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)
	body, err := io.ReadAll(limited)
	if err != nil {
		return nil, fmt.Errorf("failed to read request body: %w", err)
	}
	return body, nil
}

func decodeJSONObjectBody(w http.ResponseWriter, r *http.Request, dst any) error {
	body, err := readBodyLimited(w, r)
	if err != nil {
		return err
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return errors.New("invalid JSON body: expected JSON object")
	}
	if err := json.Unmarshal(trimmed, dst); err != nil {
		return fmt.Errorf("invalid JSON body: %w", err)
	}
	return nil
}

func parseUUIDParam(r *http.Request, name string) (uuid.UUID, error) {
	raw := r.PathValue(name)
	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil, fmt.Errorf("invalid uuid %q: %w", raw, err)
	}
	return id, nil
}
