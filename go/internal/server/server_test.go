package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/autoflow/autoflow-go/internal/server"
	"github.com/autoflow/autoflow-go/internal/storage"
	"github.com/google/uuid"
)

type testHarness struct {
	server *httptest.Server
	state  *server.AppState
	store  *storage.SqliteStorage
	client *http.Client
}

func newTestHarness(t *testing.T) *testHarness {
	t.Helper()
	store, err := storage.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatalf("open memory sqlite: %v", err)
	}
	state := server.NewAppState(store)
	ts := httptest.NewServer(server.NewRouter(state))
	t.Cleanup(func() {
		state.Shutdown()
		ts.Close()
		if err := store.Close(); err != nil {
			t.Errorf("close storage: %v", err)
		}
	})
	return &testHarness{
		server: ts,
		state:  state,
		store:  store,
		client: ts.Client(),
	}
}

func (h *testHarness) sendJSON(t *testing.T, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var reqBody io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal request body: %v", err)
		}
		reqBody = bytes.NewReader(raw)
	}
	return h.sendRaw(t, method, path, reqBody, "application/json")
}

func (h *testHarness) sendRaw(t *testing.T, method, path string, body io.Reader, contentType string) (int, map[string]any) {
	t.Helper()
	req, err := http.NewRequest(method, h.server.URL+path, body)
	if err != nil {
		t.Fatalf("new request %s %s: %v", method, path, err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}

	resp, err := h.client.Do(req)
	if err != nil {
		t.Fatalf("do request %s %s: %v", method, path, err)
	}
	defer resp.Body.Close()

	rawBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if len(bytes.TrimSpace(rawBytes)) == 0 {
		return resp.StatusCode, nil
	}

	var parsed map[string]any
	if err := json.Unmarshal(rawBytes, &parsed); err != nil {
		t.Fatalf("decode response JSON (%d %s): %v\nbody=%s", resp.StatusCode, path, err, string(rawBytes))
	}
	return resp.StatusCode, parsed
}

func TestHealthAndNodeCatalogEndpointsWork(t *testing.T) {
	h := newTestHarness(t)

	status, health := h.sendJSON(t, http.MethodGet, "/api/health", nil)
	if status != http.StatusOK {
		t.Fatalf("health status = %d, want 200", status)
	}
	if health["status"] != "ok" {
		t.Fatalf("health body = %v, want status=ok", health)
	}

	status, nodesResp := h.sendJSON(t, http.MethodGet, "/api/nodes", nil)
	if status != http.StatusOK {
		t.Fatalf("nodes status = %d, want 200", status)
	}
	nodeList, ok := nodesResp["nodes"].([]any)
	if !ok {
		t.Fatalf("nodes field missing or wrong type: %T", nodesResp["nodes"])
	}
	if len(nodeList) != 5 {
		t.Fatalf("len(nodes) = %d, want 5", len(nodeList))
	}
}

func TestWorkflowCRUDValidateAndErrorCases(t *testing.T) {
	h := newTestHarness(t)

	// 400 Bad Request on empty name
	status, errBody := h.sendJSON(t, http.MethodPost, "/api/workflows", map[string]any{
		"name":  "   ",
		"nodes": []any{},
		"edges": []any{},
	})
	if status != http.StatusBadRequest {
		t.Fatalf("empty name status = %d, want 400", status)
	}
	if errMap := errBody["error"].(map[string]any); errMap["code"] != "BAD_REQUEST" {
		t.Fatalf("error code = %v, want BAD_REQUEST", errMap["code"])
	}

	// 400 Bad Request on malformed JSON and invalid UUID
	status, errBody = h.sendRaw(t, http.MethodPost, "/api/workflows", bytes.NewBufferString("{bad"), "application/json")
	if status != http.StatusBadRequest {
		t.Fatalf("malformed json status = %d, want 400", status)
	}
	if errMap := errBody["error"].(map[string]any); errMap["code"] != "BAD_REQUEST" {
		t.Fatalf("error code = %v, want BAD_REQUEST", errMap["code"])
	}

	status, _ = h.sendJSON(t, http.MethodGet, "/api/workflows/not-a-uuid", nil)
	if status != http.StatusBadRequest {
		t.Fatalf("invalid uuid status = %d, want 400", status)
	}

	// 422 on unknown edge node
	status, errBody = h.sendJSON(t, http.MethodPost, "/api/workflows", map[string]any{
		"name": "Bad Graph",
		"nodes": []map[string]any{
			{"id": "t1", "node_type": "manual_trigger", "label": "Start", "config": map[string]any{}},
		},
		"edges": []map[string]any{
			{"id": "e1", "source_node_id": "t1", "target_node_id": "missing"},
		},
	})
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("unknown edge node status = %d, want 422", status)
	}
	errMap := errBody["error"].(map[string]any)
	if errMap["code"] != "VALIDATION_ERROR" {
		t.Fatalf("error code = %v, want VALIDATION_ERROR", errMap["code"])
	}
	details, ok := errMap["details"].([]any)
	if !ok || len(details) == 0 {
		t.Fatalf("expected validation error details, got %v", errMap["details"])
	}

	// 201 Created (invalid cycle saved as draft to test /validate)
	status, created := h.sendJSON(t, http.MethodPost, "/api/workflows", map[string]any{
		"name":        "Cycle Draft",
		"description": "draft",
		"nodes": []map[string]any{
			{"id": "t1", "node_type": "manual_trigger", "label": "Start", "config": map[string]any{}},
			{"id": "a", "node_type": "delay", "label": "A", "config": map[string]any{"duration_ms": 1}},
			{"id": "b", "node_type": "log", "label": "B", "config": map[string]any{"message": "hi"}},
		},
		"edges": []map[string]any{
			{"id": "e1", "source_node_id": "t1", "target_node_id": "a"},
			{"id": "e2", "source_node_id": "a", "target_node_id": "b"},
			{"id": "e3", "source_node_id": "b", "target_node_id": "a"},
		},
	})
	if status != http.StatusCreated {
		t.Fatalf("create cycle draft status = %d, want 201", status)
	}
	wfID := created["id"].(string)

	// Validate catches cycle
	status, valResp := h.sendJSON(t, http.MethodPost, "/api/workflows/"+wfID+"/validate", nil)
	if status != http.StatusOK {
		t.Fatalf("validate status = %d, want 200", status)
	}
	if valResp["valid"] != false {
		t.Fatalf("valid = %v, want false", valResp["valid"])
	}
	valErrs := valResp["errors"].([]any)
	if len(valErrs) == 0 || valErrs[0].(map[string]any)["code"] != "CYCLE_DETECTED" {
		t.Fatalf("expected CYCLE_DETECTED error, got %v", valErrs)
	}

	// Execute rejects invalid workflow with 422
	status, _ = h.sendJSON(t, http.MethodPost, "/api/workflows/"+wfID+"/execute", nil)
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("execute invalid workflow status = %d, want 422", status)
	}

	// Update fixes cycle
	status, updated := h.sendJSON(t, http.MethodPut, "/api/workflows/"+wfID, map[string]any{
		"name":        "Fixed Flow",
		"description": "fixed",
		"nodes": []map[string]any{
			{"id": "t1", "node_type": "manual_trigger", "label": "Start", "config": map[string]any{}},
			{"id": "b", "node_type": "log", "label": "B", "config": map[string]any{"message": "hi {{input.payload.name}}"}},
		},
		"edges": []map[string]any{
			{"id": "e1", "source_node_id": "t1", "target_node_id": "b"},
		},
	})
	if status != http.StatusOK {
		t.Fatalf("update status = %d, want 200", status)
	}
	if updated["name"] != "Fixed Flow" {
		t.Fatalf("updated name = %v, want Fixed Flow", updated["name"])
	}
	if updated["created_at"] != created["created_at"] {
		t.Fatalf("updated created_at = %v, want preserved %v", updated["created_at"], created["created_at"])
	}

	// Validate now returns valid=true and empty errors array []
	status, valResp = h.sendJSON(t, http.MethodPost, "/api/workflows/"+wfID+"/validate", nil)
	if status != http.StatusOK || valResp["valid"] != true {
		t.Fatalf("validate fixed workflow = (%d, %v), want (200, valid=true)", status, valResp)
	}
	if errsSlice, ok := valResp["errors"].([]any); !ok || len(errsSlice) != 0 {
		t.Fatalf("expected non-nil empty errors slice, got %#v", valResp["errors"])
	}

	status, list := h.sendJSON(t, http.MethodGet, "/api/workflows", nil)
	if status != http.StatusOK {
		t.Fatalf("list status = %d, want 200", status)
	}
	if len(list["workflows"].([]any)) != 1 {
		t.Fatalf("len(workflows) = %d, want 1", len(list["workflows"].([]any)))
	}

	status, fetched := h.sendJSON(t, http.MethodGet, "/api/workflows/"+wfID, nil)
	if status != http.StatusOK {
		t.Fatalf("get workflow status = %d, want 200", status)
	}
	if len(fetched["nodes"].([]any)) != 2 {
		t.Fatalf("len(nodes) = %d, want 2", len(fetched["nodes"].([]any)))
	}

	status, _ = h.sendJSON(t, http.MethodDelete, "/api/workflows/"+wfID, nil)
	if status != http.StatusNoContent {
		t.Fatalf("delete status = %d, want 204", status)
	}

	// 404 after delete
	status, _ = h.sendJSON(t, http.MethodGet, "/api/workflows/"+wfID, nil)
	if status != http.StatusNotFound {
		t.Fatalf("get deleted status = %d, want 404", status)
	}
}

func TestExecuteWorkflowPersistsNodeOutputsAndHistory(t *testing.T) {
	h := newTestHarness(t)

	status, created := h.sendJSON(t, http.MethodPost, "/api/workflows", map[string]any{
		"name": "Condition Flow",
		"nodes": []map[string]any{
			{"id": "t1", "node_type": "manual_trigger", "label": "Start", "config": map[string]any{}},
			{
				"id":        "c1",
				"node_type": "condition",
				"label":     "Is Admin",
				"config":    map[string]any{"field": "payload.role", "operator": "equals", "value": "admin"},
			},
			{"id": "l_true", "node_type": "log", "label": "Log Admin", "config": map[string]any{"message": "admin!"}},
			{"id": "l_false", "node_type": "log", "label": "Log Guest", "config": map[string]any{"message": "guest!"}},
		},
		"edges": []map[string]any{
			{"id": "e1", "source_node_id": "t1", "target_node_id": "c1"},
			{"id": "e2", "source_node_id": "c1", "source_handle": "true", "target_node_id": "l_true"},
			{"id": "e3", "source_node_id": "c1", "source_handle": "false", "target_node_id": "l_false"},
		},
	})
	if status != http.StatusCreated {
		t.Fatalf("create workflow status = %d, want 201", status)
	}
	wfID := created["id"].(string)

	status, execResp := h.sendJSON(t, http.MethodPost, "/api/workflows/"+wfID+"/execute", map[string]any{
		"payload": map[string]any{"role": "admin"},
	})
	if status != http.StatusAccepted {
		t.Fatalf("execute status = %d, want 202", status)
	}
	execID := execResp["execution_id"].(string)

	detail := pollExecutionStatus(t, h, execID, "completed")
	nodes := detail["node_executions"].([]any)
	if len(nodes) != 4 {
		t.Fatalf("len(node_executions) = %d, want 4", len(nodes))
	}

	trueNode := findNodeExecution(t, nodes, "l_true")
	falseNode := findNodeExecution(t, nodes, "l_false")
	if trueNode["status"] != "completed" {
		t.Fatalf("l_true status = %v, want completed", trueNode["status"])
	}
	trueOut, ok := trueNode["output"].(map[string]any)
	if !ok {
		t.Fatalf("l_true output = %T (%v), want JSON object map[string]any", trueNode["output"], trueNode["output"])
	}
	if trueOut["message"] != "admin!" {
		t.Fatalf("l_true output.message = %v, want admin!", trueOut["message"])
	}
	if falseNode["status"] != "skipped" {
		t.Fatalf("l_false status = %v, want skipped", falseNode["status"])
	}

	// Check workflow execution history
	status, hist := h.sendJSON(t, http.MethodGet, "/api/workflows/"+wfID+"/executions?limit=10&offset=0", nil)
	if status != http.StatusOK {
		t.Fatalf("history status = %d, want 200", status)
	}
	if len(hist["executions"].([]any)) != 1 {
		t.Fatalf("len(executions) = %d, want 1", len(hist["executions"].([]any)))
	}

	// Cancelling an already completed execution returns 409 Conflict
	status, _ = h.sendJSON(t, http.MethodPost, "/api/executions/"+execID+"/cancel", nil)
	if status != http.StatusConflict {
		t.Fatalf("cancel completed status = %d, want 409", status)
	}
}

func TestExecuteAndCancelDelayWorkflow(t *testing.T) {
	h := newTestHarness(t)

	status, created := h.sendJSON(t, http.MethodPost, "/api/workflows", map[string]any{
		"name": "Cancellable Flow",
		"nodes": []map[string]any{
			{"id": "t1", "node_type": "manual_trigger", "label": "Start", "config": map[string]any{}},
			{"id": "d1", "node_type": "delay", "label": "Long Wait", "config": map[string]any{"duration_ms": 5000}},
			{"id": "l1", "node_type": "log", "label": "Done", "config": map[string]any{"message": "done"}},
		},
		"edges": []map[string]any{
			{"id": "e1", "source_node_id": "t1", "target_node_id": "d1"},
			{"id": "e2", "source_node_id": "d1", "target_node_id": "l1"},
		},
	})
	if status != http.StatusCreated {
		t.Fatalf("create workflow status = %d, want 201", status)
	}
	wfID := created["id"].(string)

	// Empty body even with Content-Type: application/json
	status, execResp := h.sendJSON(t, http.MethodPost, "/api/workflows/"+wfID+"/execute", nil)
	if status != http.StatusAccepted {
		t.Fatalf("execute empty body status = %d, want 202", status)
	}
	execID := execResp["execution_id"].(string)

	// Wait briefly so DelayNode starts running
	time.Sleep(25 * time.Millisecond)

	// Deleting workflow while execution is active must return 409 Conflict
	status, errBody := h.sendJSON(t, http.MethodDelete, "/api/workflows/"+wfID, nil)
	if status != http.StatusConflict {
		t.Fatalf("delete active workflow status = %d, want 409", status)
	}
	if errBody["error"].(map[string]any)["code"] != "CONFLICT" {
		t.Fatalf("delete active workflow error = %v, want CONFLICT", errBody)
	}

	status, cancelResp := h.sendJSON(t, http.MethodPost, "/api/executions/"+execID+"/cancel", nil)
	if status != http.StatusAccepted {
		t.Fatalf("cancel status = %d, want 202", status)
	}
	if cancelResp["status"] != "cancelling" {
		t.Fatalf("cancel response status = %v, want cancelling", cancelResp["status"])
	}

	detail := pollExecutionStatus(t, h, execID, "cancelled")
	if detail["status"] != "cancelled" {
		t.Fatalf("final status = %v, want cancelled", detail["status"])
	}

	// Delete succeeds once cancelled
	status, _ = h.sendJSON(t, http.MethodDelete, "/api/workflows/"+wfID, nil)
	if status != http.StatusNoContent {
		t.Fatalf("delete after cancel status = %d, want 204", status)
	}

	// 404 on unknown execution id
	status, _ = h.sendJSON(t, http.MethodGet, "/api/executions/"+uuid.New().String(), nil)
	if status != http.StatusNotFound {
		t.Fatalf("missing execution status = %d, want 404", status)
	}
}

func TestExecuteBodyVariantsPaginationAndCORS(t *testing.T) {
	h := newTestHarness(t)

	// CORS preflight
	req, err := http.NewRequest(http.MethodOptions, h.server.URL+"/api/workflows", nil)
	if err != nil {
		t.Fatalf("new options request: %v", err)
	}
	req.Header.Set("Origin", "http://localhost:5173")
	req.Header.Set("Access-Control-Request-Method", "POST")
	req.Header.Set("Access-Control-Request-Headers", "Content-Type, X-Custom")
	resp, err := h.client.Do(req)
	if err != nil {
		t.Fatalf("options request: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("CORS preflight status = %d, want 204", resp.StatusCode)
	}
	if resp.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("Access-Control-Allow-Origin = %q, want *", resp.Header.Get("Access-Control-Allow-Origin"))
	}
	if resp.Header.Get("Access-Control-Allow-Headers") != "Content-Type, X-Custom" {
		t.Fatalf("Access-Control-Allow-Headers = %q", resp.Header.Get("Access-Control-Allow-Headers"))
	}

	status, created := h.sendJSON(t, http.MethodPost, "/api/workflows", map[string]any{
		"name": "Body Variants",
		"nodes": []map[string]any{
			{"id": "t1", "node_type": "manual_trigger", "label": "Start", "config": map[string]any{}},
		},
		"edges": []any{},
	})
	if status != http.StatusCreated {
		t.Fatalf("create workflow status = %d, want 201", status)
	}
	wfID := created["id"].(string)

	// 1. Empty body with Content-Type: application/json
	status, e1 := h.sendRaw(t, http.MethodPost, "/api/workflows/"+wfID+"/execute", bytes.NewReader(nil), "application/json")
	if status != http.StatusAccepted {
		t.Fatalf("empty body execute status = %d, want 202", status)
	}
	pollExecutionStatus(t, h, e1["execution_id"].(string), "completed")

	// 2. "{}" body
	status, e2 := h.sendRaw(t, http.MethodPost, "/api/workflows/"+wfID+"/execute", bytes.NewBufferString("{}"), "application/json")
	if status != http.StatusAccepted {
		t.Fatalf("{} execute status = %d, want 202", status)
	}
	pollExecutionStatus(t, h, e2["execution_id"].(string), "completed")

	// 3. Invalid non-object JSON body -> 400
	status, _ = h.sendRaw(t, http.MethodPost, "/api/workflows/"+wfID+"/execute", bytes.NewBufferString("[]"), "application/json")
	if status != http.StatusBadRequest {
		t.Fatalf("array body execute status = %d, want 400", status)
	}

	// 4. Pagination clamping & validation
	status, hist := h.sendJSON(t, http.MethodGet, "/api/workflows/"+wfID+"/executions?limit=0&offset=-5", nil)
	if status != http.StatusOK {
		t.Fatalf("clamped pagination status = %d, want 200", status)
	}
	if len(hist["executions"].([]any)) != 1 {
		t.Fatalf("clamped limit=0 should return 1 item, got %d", len(hist["executions"].([]any)))
	}

	status, hist = h.sendJSON(t, http.MethodGet, "/api/workflows/"+wfID+"/executions?limit=500&offset=0", nil)
	if status != http.StatusOK || len(hist["executions"].([]any)) != 2 {
		t.Fatalf("clamped limit=500 expected 2 items, got (%d, %v)", status, hist)
	}

	status, _ = h.sendJSON(t, http.MethodGet, "/api/workflows/"+wfID+"/executions?limit=abc", nil)
	if status != http.StatusBadRequest {
		t.Fatalf("invalid limit status = %d, want 400", status)
	}
}

func pollExecutionStatus(t *testing.T, h *testHarness, execID, targetStatus string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		status, body := h.sendJSON(t, http.MethodGet, "/api/executions/"+execID, nil)
		if status != http.StatusOK {
			t.Fatalf("get execution detail status = %d, want 200", status)
		}
		if body["status"] == targetStatus {
			return body
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for execution %s to reach %s", execID, targetStatus)
	return nil
}

func findNodeExecution(t *testing.T, nodes []any, nodeID string) map[string]any {
	t.Helper()
	for _, raw := range nodes {
		m := raw.(map[string]any)
		if m["node_id"] == nodeID {
			return m
		}
	}
	t.Fatalf("node_execution %q not found", nodeID)
	return nil
}
