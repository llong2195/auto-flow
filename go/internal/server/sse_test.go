package server_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/autoflow/autoflow-go/internal/core"
	"github.com/google/uuid"
)

func parseSSEEvents(t *testing.T, raw string) []core.ExecutionEvent {
	t.Helper()
	var events []core.ExecutionEvent
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimRight(line, "\r")
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		trimmed := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if trimmed == "" {
			continue
		}
		var ev core.ExecutionEvent
		if err := json.Unmarshal([]byte(trimmed), &ev); err != nil {
			t.Fatalf("unmarshal SSE event %q: %v", trimmed, err)
		}
		events = append(events, ev)
	}
	return events
}

func assertContiguousNoDups(t *testing.T, events []core.ExecutionEvent) {
	t.Helper()
	if len(events) == 0 {
		t.Fatal("expected at least 1 SSE event")
	}
	for idx, ev := range events {
		wantSeq := uint64(idx + 1)
		if ev.EventSeq != wantSeq {
			t.Fatalf("event[%d].event_seq = %d, want contiguous %d", idx, ev.EventSeq, wantSeq)
		}
	}
}

func fetchSSEStream(t *testing.T, h *testHarness, execID string, timeout time.Duration) (int, http.Header, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.server.URL+"/api/executions/"+execID+"/events", nil)
	if err != nil {
		t.Fatalf("new sse request: %v", err)
	}
	resp, err := h.client.Do(req)
	if err != nil {
		t.Fatalf("do sse request: %v", err)
	}
	defer resp.Body.Close()

	rawBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read sse body: %v", err)
	}
	return resp.StatusCode, resp.Header, string(rawBytes)
}

func TestSSEReturns404ForMissingExecution(t *testing.T) {
	h := newTestHarness(t)

	status, errBody := h.sendJSON(t, http.MethodGet, "/api/executions/"+uuid.New().String()+"/events", nil)
	if status != http.StatusNotFound {
		t.Fatalf("missing execution sse status = %d, want 404", status)
	}
	if errBody["error"].(map[string]any)["code"] != "NOT_FOUND" {
		t.Fatalf("expected NOT_FOUND code, got %v", errBody)
	}
}

func TestSSEStreamsLiveEventsForRunningDelayWorkflow(t *testing.T) {
	h := newTestHarness(t)

	status, created := h.sendJSON(t, http.MethodPost, "/api/workflows", map[string]any{
		"name": "Live Delay",
		"nodes": []map[string]any{
			{"id": "t1", "node_type": "manual_trigger", "label": "Start", "config": map[string]any{}},
			{"id": "d1", "node_type": "delay", "label": "Wait", "config": map[string]any{"duration_ms": 60}},
			{"id": "l1", "node_type": "log", "label": "Log", "config": map[string]any{"message": "finished"}},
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

	status, execResp := h.sendJSON(t, http.MethodPost, "/api/workflows/"+wfID+"/execute", nil)
	if status != http.StatusAccepted {
		t.Fatalf("execute status = %d, want 202", status)
	}
	execID := execResp["execution_id"].(string)

	sseStatus, headers, raw := fetchSSEStream(t, h, execID, 3*time.Second)
	if sseStatus != http.StatusOK {
		t.Fatalf("sse status = %d, want 200", sseStatus)
	}
	if !strings.Contains(headers.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("Content-Type = %q, want text/event-stream", headers.Get("Content-Type"))
	}
	if headers.Get("Cache-Control") != "no-cache" {
		t.Fatalf("Cache-Control = %q, want no-cache", headers.Get("Cache-Control"))
	}

	events := parseSSEEvents(t, raw)
	assertContiguousNoDups(t, events)
	if events[0].EventType != core.EventExecutionStarted {
		t.Fatalf("first event = %s, want execution_started", events[0].EventType)
	}
	if events[len(events)-1].EventType != core.EventExecutionCompleted {
		t.Fatalf("last event = %s, want execution_completed", events[len(events)-1].EventType)
	}
}

func TestSSEReplaysEventsAfterExecutionAlreadyCompleted(t *testing.T) {
	h := newTestHarness(t)

	status, created := h.sendJSON(t, http.MethodPost, "/api/workflows", map[string]any{
		"name": "Replay Flow",
		"nodes": []map[string]any{
			{"id": "t1", "node_type": "manual_trigger", "label": "Start", "config": map[string]any{}},
			{"id": "l1", "node_type": "log", "label": "Log", "config": map[string]any{"message": "fast"}},
		},
		"edges": []map[string]any{
			{"id": "e1", "source_node_id": "t1", "target_node_id": "l1"},
		},
	})
	if status != http.StatusCreated {
		t.Fatalf("create workflow status = %d, want 201", status)
	}
	wfID := created["id"].(string)

	_, execResp := h.sendJSON(t, http.MethodPost, "/api/workflows/"+wfID+"/execute", nil)
	execID := execResp["execution_id"].(string)

	// Wait until execution finishes completely before opening SSE.
	pollExecutionStatus(t, h, execID, "completed")

	sseStatus, _, raw := fetchSSEStream(t, h, execID, 2*time.Second)
	if sseStatus != http.StatusOK {
		t.Fatalf("replay sse status = %d, want 200", sseStatus)
	}
	events := parseSSEEvents(t, raw)
	assertContiguousNoDups(t, events)
	if events[len(events)-1].EventType != core.EventExecutionCompleted {
		t.Fatalf("last event = %s, want execution_completed", events[len(events)-1].EventType)
	}
}

func TestSSEEndToEndFiveMVPNodesFlow(t *testing.T) {
	h := newTestHarness(t)

	mockTarget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer mockTarget.Close()

	status, created := h.sendJSON(t, http.MethodPost, "/api/workflows", map[string]any{
		"name": "Full 5-Node E2E",
		"nodes": []map[string]any{
			{"id": "t1", "node_type": "manual_trigger", "label": "Start", "config": map[string]any{}},
			{"id": "h1", "node_type": "http_request", "label": "Fetch", "config": map[string]any{"method": "GET", "url": mockTarget.URL + "/check"}},
			{"id": "c1", "node_type": "condition", "label": "Is 200", "config": map[string]any{"field": "status", "operator": "equals", "value": 200}},
			{"id": "d1", "node_type": "delay", "label": "Wait", "config": map[string]any{"duration_ms": 20}},
			{"id": "l_true", "node_type": "log", "label": "Log OK", "config": map[string]any{"message": "HTTP 200 OK"}},
			{"id": "l_false", "node_type": "log", "label": "Log Err", "config": map[string]any{"message": "HTTP failed"}},
		},
		"edges": []map[string]any{
			{"id": "e1", "source_node_id": "t1", "target_node_id": "h1"},
			{"id": "e2", "source_node_id": "h1", "target_node_id": "c1"},
			{"id": "e3", "source_node_id": "c1", "source_handle": "true", "target_node_id": "d1"},
			{"id": "e4", "source_node_id": "d1", "target_node_id": "l_true"},
			{"id": "e5", "source_node_id": "c1", "source_handle": "false", "target_node_id": "l_false"},
		},
	})
	if status != http.StatusCreated {
		t.Fatalf("create 5-node workflow status = %d, want 201", status)
	}
	wfID := created["id"].(string)

	_, execResp := h.sendJSON(t, http.MethodPost, "/api/workflows/"+wfID+"/execute", nil)
	execID := execResp["execution_id"].(string)

	sseStatus, _, raw := fetchSSEStream(t, h, execID, 3*time.Second)
	if sseStatus != http.StatusOK {
		t.Fatalf("sse status = %d, want 200", sseStatus)
	}

	events := parseSSEEvents(t, raw)
	assertContiguousNoDups(t, events)

	hasSkippedFalse := false
	hasCompletedTrue := false
	for _, ev := range events {
		if ev.NodeID != nil && *ev.NodeID == "l_false" && ev.EventType == core.EventNodeSkipped {
			hasSkippedFalse = true
		}
		if ev.NodeID != nil && *ev.NodeID == "l_true" && ev.EventType == core.EventNodeCompleted {
			hasCompletedTrue = true
		}
	}
	if !hasSkippedFalse {
		t.Fatal("expected l_false to emit node_skipped")
	}
	if !hasCompletedTrue {
		t.Fatal("expected l_true to emit node_completed")
	}
	for _, ev := range events {
		if ev.EventType == core.EventNodeCompleted && ev.NodeID != nil && *ev.NodeID == "l_true" {
			var payload struct {
				Output map[string]any `json:"output"`
			}
			if err := json.Unmarshal(ev.Payload, &payload); err != nil {
				t.Fatalf("expected l_true node_completed payload.output to be JSON object, got err=%v raw=%s", err, string(ev.Payload))
			}
			if payload.Output["message"] != "HTTP 200 OK" {
				t.Fatalf("l_true SSE output.message = %v, want HTTP 200 OK", payload.Output["message"])
			}
		}
	}
	if !strings.Contains(raw, "id: 1\nevent: execution_started\ndata: ") {
		t.Fatalf("expected SSE wire format with id/event/data lines, got:\n%s", raw)
	}
	if events[len(events)-1].EventType != core.EventExecutionCompleted {
		t.Fatalf("last event = %s, want execution_completed", events[len(events)-1].EventType)
	}
}

func TestSSEStreamsLiveCancellationAndHTTPFailure(t *testing.T) {
	h := newTestHarness(t)

	// 1. Live cancel during delay
	status, created := h.sendJSON(t, http.MethodPost, "/api/workflows", map[string]any{
		"name": "SSE Cancel",
		"nodes": []map[string]any{
			{"id": "t1", "node_type": "manual_trigger", "label": "Start", "config": map[string]any{}},
			{"id": "d1", "node_type": "delay", "label": "Wait", "config": map[string]any{"duration_ms": 5000}},
		},
		"edges": []map[string]any{
			{"id": "e1", "source_node_id": "t1", "target_node_id": "d1"},
		},
	})
	if status != http.StatusCreated {
		t.Fatalf("create workflow status = %d, want 201", status)
	}
	wfID := created["id"].(string)

	_, execResp := h.sendJSON(t, http.MethodPost, "/api/workflows/"+wfID+"/execute", nil)
	execID := execResp["execution_id"].(string)

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		time.Sleep(30 * time.Millisecond)
		h.sendJSON(t, http.MethodPost, "/api/executions/"+execID+"/cancel", nil)
	}()

	_, _, raw := fetchSSEStream(t, h, execID, 3*time.Second)
	wg.Wait()

	events := parseSSEEvents(t, raw)
	assertContiguousNoDups(t, events)
	if events[len(events)-1].EventType != core.EventExecutionCancelled {
		t.Fatalf("last event = %s, want execution_cancelled", events[len(events)-1].EventType)
	}

	// 2. HTTP failure -> node_failed + execution_failed
	_, badWf := h.sendJSON(t, http.MethodPost, "/api/workflows", map[string]any{
		"name": "SSE Fail",
		"nodes": []map[string]any{
			{"id": "t1", "node_type": "manual_trigger", "label": "Start", "config": map[string]any{}},
			{"id": "h1", "node_type": "http_request", "label": "Bad HTTP", "config": map[string]any{
				"method":     "GET",
				"url":        "http://127.0.0.1:1/unreachable",
				"timeout_ms": 500,
			}},
		},
		"edges": []map[string]any{
			{"id": "e1", "source_node_id": "t1", "target_node_id": "h1"},
		},
	})
	badWfID := badWf["id"].(string)

	_, failExec := h.sendJSON(t, http.MethodPost, "/api/workflows/"+badWfID+"/execute", nil)
	failExecID := failExec["execution_id"].(string)

	_, _, failRaw := fetchSSEStream(t, h, failExecID, 3*time.Second)
	failEvents := parseSSEEvents(t, failRaw)
	assertContiguousNoDups(t, failEvents)

	hasNodeFailed := false
	for _, ev := range failEvents {
		if ev.EventType == core.EventNodeFailed {
			hasNodeFailed = true
			break
		}
	}
	if !hasNodeFailed {
		t.Fatal("expected node_failed event in SSE stream")
	}
	if failEvents[len(failEvents)-1].EventType != core.EventExecutionFailed {
		t.Fatalf("last event = %s, want execution_failed", failEvents[len(failEvents)-1].EventType)
	}
}

func TestSSEKeepAliveAndMultipleSubscribers(t *testing.T) {
	h := newTestHarness(t)
	h.state.KeepAliveInterval = 20 * time.Millisecond

	status, created := h.sendJSON(t, http.MethodPost, "/api/workflows", map[string]any{
		"name": "KeepAlive MultiSub",
		"nodes": []map[string]any{
			{"id": "t1", "node_type": "manual_trigger", "label": "Start", "config": map[string]any{}},
			{"id": "d1", "node_type": "delay", "label": "Wait", "config": map[string]any{"duration_ms": 90}},
		},
		"edges": []map[string]any{
			{"id": "e1", "source_node_id": "t1", "target_node_id": "d1"},
		},
	})
	if status != http.StatusCreated {
		t.Fatalf("create workflow status = %d, want 201", status)
	}
	wfID := created["id"].(string)

	_, execResp := h.sendJSON(t, http.MethodPost, "/api/workflows/"+wfID+"/execute", nil)
	execID := execResp["execution_id"].(string)

	results := make([]string, 2)
	var wg sync.WaitGroup
	for i := range 2 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, _, raw := fetchSSEStream(t, h, execID, 3*time.Second)
			results[idx] = raw
		}(i)
	}
	wg.Wait()

	for i, raw := range results {
		if !strings.Contains(raw, ": keepalive") {
			t.Fatalf("subscriber %d missing keepalive comment in stream:\n%s", i, raw)
		}
		events := parseSSEEvents(t, raw)
		assertContiguousNoDups(t, events)
		if events[len(events)-1].EventType != core.EventExecutionCompleted {
			t.Fatalf("subscriber %d last event = %s, want execution_completed", i, events[len(events)-1].EventType)
		}
	}
}
